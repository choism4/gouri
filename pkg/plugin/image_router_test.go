package plugin_test

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

// The built-in plugins serve @tauri-apps/api/image and Resource.close, with
// each webview's images in its own table.
func TestBuiltinPluginsServeImageAndResources(t *testing.T) {
	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r); err != nil {
		t.Fatal(err)
	}
	call := func(label, cmd, args string) core.InvokeResponse {
		return r.HandleWithOrigin(context.Background(), label, "", core.InvokeRequest{ID: "1", Cmd: cmd, Args: json.RawMessage(args)})
	}
	resp := call("main", "plugin:image|new", `{"rgba":[1,2,3,4],"width":1,"height":1}`)
	if !resp.OK {
		t.Fatalf("plugin:image|new: %+v", resp)
	}
	raw, _ := json.Marshal(resp.Data)
	rid, err := strconv.ParseUint(string(raw), 10, 32)
	if err != nil {
		t.Fatalf("rid %s: %v", raw, err)
	}
	ridArgs := `{"rid":` + strconv.FormatUint(rid, 10) + `}`
	if resp := call("main", "plugin:image|size", ridArgs); !resp.OK {
		t.Fatalf("plugin:image|size: %+v", resp)
	}
	if resp := call("other", "plugin:image|size", ridArgs); resp.OK || !strings.Contains(resp.Error, "is invalid") {
		t.Fatalf("another webview read the image: %+v", resp)
	}
	if resp := call("main", "plugin:resources|close", ridArgs); !resp.OK {
		t.Fatalf("plugin:resources|close: %+v", resp)
	}
	if resp := call("main", "plugin:image|size", ridArgs); resp.OK {
		t.Fatal("closed image still readable")
	}
}

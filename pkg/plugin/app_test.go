package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type appRuntimeMock struct {
	calls       []string
	unsupported bool
}

func (m *appRuntimeMock) record(call string) error {
	if m.unsupported {
		return fmt.Errorf("macOS only: %w", errors.ErrUnsupported)
	}
	m.calls = append(m.calls, call)
	return nil
}

func (m *appRuntimeMock) ShowApp() error { return m.record("show") }
func (m *appRuntimeMock) HideApp() error { return m.record("hide") }
func (m *appRuntimeMock) SetDockVisibility(v bool) error {
	return m.record(fmt.Sprintf("dock %v", v))
}

// TestAppCommandsMatchTauri sends the @tauri-apps/api/app commands with the
// arguments it uses: identifier, app_show, app_hide,
// set_dock_visibility {visible}, supports_multiple_windows and exit {code}.
func TestAppCommandsMatchTauri(t *testing.T) {
	rt := &appRuntimeMock{}
	proc := &mockProcessBackend{}
	r := ipc.NewRouter()
	p := plugin.NewAppPlugin(
		plugin.WithAppPluginConfig(core.Config{Identifier: "com.example.app", ProductName: "x", Version: "1.2.3"}),
		plugin.WithAppPluginController(rt),
		plugin.WithAppPluginProcessBackend(proc),
	)
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	call := func(cmd, args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: cmd, Args: json.RawMessage(args)})
	}
	if resp := call(plugin.CmdAppIdentifier, `{}`); !resp.OK || resp.Data != "com.example.app" {
		t.Fatalf("identifier = %+v", resp)
	}
	if resp := call(plugin.CmdAppSupportsMultipleWindows, `{}`); !resp.OK || resp.Data != true {
		t.Fatalf("supports_multiple_windows = %+v", resp)
	}
	for _, c := range []struct{ cmd, args string }{
		{plugin.CmdAppHide, `{}`},
		{plugin.CmdAppShow, `{}`},
		{plugin.CmdAppSetDockVisibility, `{"visible":false}`},
		{plugin.CmdAppSetDockVisibility, `{"visible":true}`},
	} {
		if resp := call(c.cmd, c.args); !resp.OK {
			t.Fatalf("%s(%s) = %+v", c.cmd, c.args, resp)
		}
	}
	if got, want := strings.Join(rt.calls, "|"), "hide|show|dock false|dock true"; got != want {
		t.Fatalf("calls = %s, want %s", got, want)
	}
	if resp := call(plugin.CmdAppSetDockVisibility, `{}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("set_dock_visibility without visible = %+v", resp)
	}
	rt.unsupported = true
	if resp := call(plugin.CmdAppHide, `{}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeUnsupported) {
		t.Fatalf("hide on a platform without it = %+v, want ERR_UNSUPPORTED", resp)
	}
	if resp := call(plugin.CmdAppExit, `{"code":3}`); !resp.OK || proc.exitCalls != 1 || proc.lastExitCode != 3 {
		t.Fatalf("exit {code: 3} = %+v, calls %d code %d", resp, proc.exitCalls, proc.lastExitCode)
	}

	noID := ipc.NewRouter()
	if err := plugin.NewAppPlugin().RegisterOnRouter(noID); err != nil {
		t.Fatal(err)
	}
	if resp := noID.Handle(context.Background(), core.InvokeRequest{ID: "r", Cmd: plugin.CmdAppIdentifier}); resp.OK {
		t.Fatalf("identifier without a configured one = %+v, want an error", resp)
	}
}

package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type secretClipboardBackend struct {
	mockClipboardBackend
	secret  string
	cleared int
}

func (m *secretClipboardBackend) WriteSecret(_ context.Context, text string) error {
	m.secret = text
	return nil
}

func (m *secretClipboardBackend) Clear(context.Context) error {
	m.cleared++
	m.text, m.secret = "", ""
	return nil
}

func clipboardRouter(t *testing.T, backend plugin.ClipboardBackend, capability string) *ipc.Router {
	t.Helper()
	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	if capability != "" {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "default.json"), []byte(capability), 0o644); err != nil {
			t.Fatal(err)
		}
		pol, err := ipc.ParseTauriCapabilitiesDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		r.SetPolicy(pol)
	}
	if err := plugin.NewClipboardPlugin(plugin.WithClipboardPluginBackend(backend)).RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func clipboardCall(r *ipc.Router, cmd, args string) core.InvokeResponse {
	ctx := ipc.WithOrigin(ipc.WithNativeWindowLabel(context.Background(), "main"), "gouri://localhost")
	return r.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: cmd, Args: json.RawMessage(args)})
}

// clear and writeSecret reach the backend, and a backend that cannot mark a
// secret refuses instead of writing it as plain text.
func TestClipboardClearAndWriteSecret(t *testing.T) {
	b := &secretClipboardBackend{}
	r := clipboardRouter(t, b, "")
	if resp := clipboardCall(r, plugin.CmdClipboardWriteSecret, `{"text":"hunter2"}`); !resp.OK || b.secret != "hunter2" || b.text != "" {
		t.Fatalf("writeSecret: %+v backend %+v", resp, b)
	}
	if resp := clipboardCall(r, plugin.CmdClipboardWriteSecret, `{}`); resp.OK {
		t.Fatal("writeSecret without text succeeded")
	}
	if resp := clipboardCall(r, plugin.CmdClipboardClear, `{}`); !resp.OK || b.cleared != 1 {
		t.Fatalf("clear: %+v cleared %d", resp, b.cleared)
	}

	plain := &mockClipboardBackend{}
	r = clipboardRouter(t, plain, "")
	if resp := clipboardCall(r, plugin.CmdClipboardWriteSecret, `{"text":"hunter2"}`); resp.OK || plain.text != "" || !strings.HasPrefix(resp.Error, plugin.ErrCodeUnsupported) {
		t.Fatalf("writeSecret on a plain backend: %+v, text %q", resp, plain.text)
	}
	if resp := clipboardCall(r, plugin.CmdClipboardClear, `{}`); resp.OK {
		t.Fatal("clear on a backend without Clear succeeded")
	}
}

// Upstream clipboard-manager permissions gate the new commands.
func TestClipboardClearAndWriteSecretFollowCapabilities(t *testing.T) {
	b := &secretClipboardBackend{}
	r := clipboardRouter(t, b, `{"identifier":"default","windows":["main"],"permissions":["clipboard-manager:allow-clear"]}`)
	if resp := clipboardCall(r, plugin.CmdClipboardClear, `{}`); !resp.OK {
		t.Fatalf("clear denied: %s", resp.Error)
	}
	if resp := clipboardCall(r, plugin.CmdClipboardWriteSecret, `{"text":"x"}`); resp.OK {
		t.Fatal("writeSecret allowed without clipboard-manager:allow-write-secret")
	}
	r = clipboardRouter(t, b, `{"identifier":"default","windows":["main"],"permissions":["clipboard-manager:allow-write-secret","clipboard-manager:deny-clear"]}`)
	if resp := clipboardCall(r, plugin.CmdClipboardWriteSecret, `{"text":"x"}`); !resp.OK {
		t.Fatalf("writeSecret denied: %s", resp.Error)
	}
	if resp := clipboardCall(r, plugin.CmdClipboardClear, `{}`); resp.OK {
		t.Fatal("clipboard-manager:deny-clear did not deny clear")
	}
}

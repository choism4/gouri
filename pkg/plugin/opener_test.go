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

type openerCall struct {
	op       string
	target   string
	openWith string
}

type mockOpenerBackend struct {
	calls []openerCall
}

func (m *mockOpenerBackend) OpenURL(_ context.Context, targetURL, openWith string) error {
	m.calls = append(m.calls, openerCall{op: "open_url", target: targetURL, openWith: openWith})
	return nil
}

func (m *mockOpenerBackend) OpenPath(_ context.Context, path, openWith string) error {
	m.calls = append(m.calls, openerCall{op: "open_path", target: path, openWith: openWith})
	return nil
}

func (m *mockOpenerBackend) RevealItemInDir(_ context.Context, path string) error {
	m.calls = append(m.calls, openerCall{op: "reveal_item_in_dir", target: path})
	return nil
}

func TestOpenerPluginAndShellFileSchemeGuard(t *testing.T) {
	allowedRoot := t.TempDir()
	sampleFile := filepath.Join(allowedRoot, "report.pdf")
	if err := os.WriteFile(sampleFile, []byte("ok"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	backend := &mockOpenerBackend{}
	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(
		r,
		plugin.WithOpenerBackend(backend),
		plugin.WithAllowedDirs(allowedRoot),
	); err != nil {
		t.Fatalf("RegisterAllOnRouter error: %v", err)
	}

	// Valid open_url (https, mailto)
	for _, raw := range []string{
		`{"url":"https://example.com/docs"}`,
		`{"url":"mailto:hello@example.com","with":"Mail"}`,
	} {
		resp := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "op_ok",
			Cmd:  plugin.CmdOpenerOpenURL,
			Args: json.RawMessage(raw),
		})
		if !resp.OK {
			t.Fatalf("open_url(%s) failed: %+v", raw, resp)
		}
	}

	// Rejected schemes by default (including file://, javascript:, custom)
	for _, raw := range []string{
		`{"url":"file:///etc/passwd"}`,
		`{"url":"javascript:alert(1)"}`,
		`{"url":"custom://action"}`,
		`{"url":"https://"}`,
	} {
		resp := r.Handle(context.Background(), core.InvokeRequest{
			ID:   "op_bad",
			Cmd:  plugin.CmdOpenerOpenURL,
			Args: json.RawMessage(raw),
		})
		if resp.OK || !strings.HasPrefix(resp.Error, plugin.ErrCodeInvalidArgs) {
			t.Fatalf("expected ERR_INVALID_ARGS for open_url(%s), got %+v", raw, resp)
		}
	}

	// Valid open_path and reveal_item_in_dir within allowedRoot
	respPath := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "op_path",
		Cmd:  plugin.CmdOpenerOpenPath,
		Args: json.RawMessage(`{"path":` + string(mustJSON(t, sampleFile)) + `,"with":"Preview"}`),
	})
	if !respPath.OK {
		t.Fatalf("open_path failed: %+v", respPath)
	}

	respReveal := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "op_reveal",
		Cmd:  plugin.CmdOpenerRevealItemInDir,
		Args: json.RawMessage(`{"paths":[` + string(mustJSON(t, sampleFile)) + `]}`),
	})
	if !respReveal.OK {
		t.Fatalf("reveal_item_in_dir failed: %+v", respReveal)
	}

	// Outside allowedDirs must return ERR_PERMISSION_DENIED
	respForbidden := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "op_forb",
		Cmd:  plugin.CmdOpenerRevealItemInDir,
		Args: json.RawMessage(`{"path":"/etc/hosts"}`),
	})
	if respForbidden.OK || !strings.HasPrefix(respForbidden.Error, plugin.ErrCodePermissionDenied) {
		t.Fatalf("expected ERR_PERMISSION_DENIED outside allowedDirs, got %+v", respForbidden)
	}

	if len(backend.calls) != 4 {
		t.Fatalf("expected 4 backend calls, got %d (%+v)", len(backend.calls), backend.calls)
	}

	// Verify explicit WithOpenerAllowFileScheme / WithShellAllowFileScheme opt-in
	shBackend := &mockShellBackend{}
	rPerm := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(
		rPerm,
		plugin.WithOpenerBackend(backend),
		plugin.WithOpenerAllowFileScheme(true),
		plugin.WithOpenerAllowedSchemes("myapp"),
		plugin.WithShellBackend(shBackend),
		plugin.WithShellAllowFileScheme(true),
	); err != nil {
		t.Fatalf("RegisterAllOnRouter(allowFile) error: %v", err)
	}
	if resp := rPerm.Handle(context.Background(), core.InvokeRequest{
		ID:   "op_file_ok",
		Cmd:  plugin.CmdOpenerOpenURL,
		Args: json.RawMessage(`{"url":"file:///tmp/demo.txt"}`),
	}); !resp.OK {
		t.Fatalf("open_url(file://) with opt-in failed: %+v", resp)
	}
	if resp := rPerm.Handle(context.Background(), core.InvokeRequest{
		ID:   "op_custom_ok",
		Cmd:  plugin.CmdOpenerOpenURL,
		Args: json.RawMessage(`{"url":"myapp://item/1"}`),
	}); !resp.OK {
		t.Fatalf("open_url(myapp://) with opt-in failed: %+v", resp)
	}
	if resp := rPerm.Handle(context.Background(), core.InvokeRequest{
		ID:   "sh_file_ok",
		Cmd:  plugin.CmdShellOpen,
		Args: json.RawMessage(`"file:///tmp/demo.txt"`),
	}); !resp.OK {
		t.Fatalf("shell open(file://) with opt-in failed: %+v", resp)
	}
}

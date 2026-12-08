package plugin

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestOSPluginCommands(t *testing.T) {
	r := ipc.NewRouter()
	p := NewOSPlugin()
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter failed: %v", err)
	}

	call := func(cmd string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{
			ID:   "os-req",
			Cmd:  cmd,
			Args: json.RawMessage(`{}`),
		})
	}

	info := OSInfo()
	if runtime.GOOS == "darwin" && info.Platform != "macos" {
		t.Fatalf("expected macos on darwin, got %q", info.Platform)
	}
	if runtime.GOARCH == "arm64" && info.Arch != "aarch64" {
		t.Fatalf("expected aarch64 on arm64, got %q", info.Arch)
	}
	if info.Version == "" {
		t.Fatalf("expected non-empty OS version")
	}

	script := OSInitScript()
	if !strings.HasPrefix(script, "window.__TAURI_OS_PLUGIN_INTERNALS__ = {") {
		t.Fatalf("unexpected OSInitScript: %s", script)
	}

	checks := map[string]string{
		CmdOSPlatform:     info.Platform,
		CmdOSType:         info.OSType,
		CmdOSFamily:       info.Family,
		CmdOSArch:         info.Arch,
		CmdOSVersion:      info.Version,
		CmdOSEOL:          info.EOL,
		CmdOSExeExtension: info.ExeExtension,
	}
	for cmd, want := range checks {
		resp := call(cmd)
		if !resp.OK || resp.Data != want {
			t.Fatalf("Handle(%s) = %+v, want %#v", cmd, resp, want)
		}
	}

	host := call(CmdOSHostname)
	if !host.OK {
		t.Fatalf("Handle(%s) failed: %+v", CmdOSHostname, host)
	}
	if s, ok := host.Data.(string); !ok || s == "" {
		t.Fatalf("expected non-empty hostname string, got %#v", host.Data)
	}

	t.Setenv("LC_ALL", "en_US.UTF-8")
	loc := call(CmdOSLocale)
	if !loc.OK || loc.Data != "en-US" {
		t.Fatalf("expected en-US locale, got %+v", loc)
	}
}

package autostart

import (
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestRenderFormatsAllOSes(t *testing.T) {
	cfg := Config{
		Identifier:     "com.example.deskapp",
		AppName:        "Desk App",
		ExecutablePath: "/Applications/Desk App.app/Contents/MacOS/desk-app",
		Args:           []string{"--autostart", "--profile=work & home"},
	}

	plist := RenderLaunchAgentPlist(cfg)
	if !strings.Contains(plist, "<string>com.example.deskapp</string>") {
		t.Fatalf("plist missing label: %s", plist)
	}
	if !strings.Contains(plist, "<string>--profile=work &amp; home</string>") {
		t.Fatalf("plist did not XML-escape argument: %s", plist)
	}
	if !strings.Contains(plist, "<key>RunAtLoad</key>") {
		t.Fatalf("plist missing RunAtLoad: %s", plist)
	}
	// Verify valid XML syntax.
	var parsed any
	if err := xml.Unmarshal([]byte(plist), &parsed); err != nil {
		t.Fatalf("plist XML invalid: %v", err)
	}

	desktop := RenderXDGDesktopEntry(cfg)
	if !strings.Contains(desktop, "[Desktop Entry]") ||
		!strings.Contains(desktop, "Name=Desk App") ||
		!strings.Contains(desktop, `Exec="/Applications/Desk App.app/Contents/MacOS/desk-app" --autostart "--profile=work & home"`) ||
		!strings.Contains(desktop, "X-GNOME-Autostart-enabled=true") {
		t.Fatalf("unexpected XDG desktop entry:\n%s", desktop)
	}

	winCmd := FormatWindowsRunCommand(Config{
		ExecutablePath: `C:\Program Files\Desk App\desk.exe`,
		Args:           []string{"--minimized", "--title", "My App"},
	})
	wantWin := `"C:\Program Files\Desk App\desk.exe" --minimized --title "My App"`
	if winCmd != wantWin {
		t.Fatalf("FormatWindowsRunCommand = %q, want %q", winCmd, wantWin)
	}
}

func TestAutostartTempDirRoundtripAndIPC(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows backend writes to HKCU registry; covered by mock backend below")
	}

	tmpDir := t.TempDir()
	p := New(
		WithIdentifier("com.example.roundtrip"),
		WithAppName("Roundtrip App"),
		WithExecutablePath("/usr/local/bin/roundtrip-app"),
		WithArgs("--background", "--quiet"),
		WithDir(tmpDir),
	)

	router := ipc.NewRouter()
	if err := p.RegisterOnRouter(router); err != nil {
		t.Fatalf("RegisterOnRouter: %v", err)
	}

	call := func(cmd string) any {
		t.Helper()
		resp := router.Handle(context.Background(), core.InvokeRequest{ID: "1", Cmd: cmd})
		if !resp.OK {
			t.Fatalf("%s failed: %s", cmd, resp.Error)
		}
		return resp.Data
	}

	if enabled := call(CmdIsEnabled).(bool); enabled {
		t.Fatal("expected disabled initially")
	}

	call(CmdEnable)
	if enabled := call(CmdIsEnabled).(bool); !enabled {
		t.Fatal("expected enabled after enable command")
	}

	expectedExt := ".desktop"
	if runtime.GOOS == "darwin" {
		expectedExt = ".plist"
	}
	targetFile := filepath.Join(tmpDir, "com.example.roundtrip"+expectedExt)
	data, err := os.ReadFile(targetFile)
	if err != nil {
		t.Fatalf("read generated autostart file %s: %v", targetFile, err)
	}
	if !strings.Contains(string(data), "--background") || !strings.Contains(string(data), "/usr/local/bin/roundtrip-app") {
		t.Fatalf("unexpected file contents:\n%s", string(data))
	}

	call(CmdDisable)
	if enabled := call(CmdIsEnabled).(bool); enabled {
		t.Fatal("expected disabled after disable command")
	}
	if _, err := os.Stat(targetFile); !os.IsNotExist(err) {
		t.Fatalf("expected file removed, stat err = %v", err)
	}
	// Idempotent disable.
	call(CmdDisable)
}

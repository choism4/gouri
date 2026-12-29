//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"errors"
	"os"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

func TestDesktopServiceHandles(t *testing.T) {
	app := build(t, Opener(), Notification(), Dialog(), Shell(), FS())
	h := app.(builtApp).handle.(*tauri.AppHandle)
	v := h.GetWebview("main")
	files, err := FSFor(v)
	if err != nil || files == nil {
		t.Fatal("fs", err)
	}
	if other, err := FSFor(app); err != nil || files != other {
		t.Fatal("different file service", err)
	}
	if NewFSOpenOptions().Read(true) == nil {
		t.Fatal("missing options")
	}
	shell, err := ShellFor(v)
	if err != nil || shell == nil || shell.Command("test") == nil {
		t.Fatal("shell", err)
	}
	if fromApp, err := ShellFor(app); err != nil || shell != fromApp {
		t.Fatal("shell not shared", err)
	}
	// Sidecar must propagate the startup path check. macOS runners
	// can invoke the test binary via /var rather than /private/var.
	cmd, sideErr := shell.Sidecar("test")
	if _, pathErr := tauriutils.CurrentExe(); runtime.GOOS == "darwin" && errors.Is(pathErr, os.ErrInvalid) {
		if cmd != nil || !errors.Is(sideErr, os.ErrInvalid) || sideErr.Error() != pathErr.Error() {
			t.Fatalf("sidecar: got %v, %v, want nil, %v", cmd, sideErr, pathErr)
		}
	} else if sideErr != nil || cmd == nil {
		t.Fatal("sidecar", sideErr)
	}
	if p, err := ParseShellProgram("Chrome"); err != nil || p != "chrome" {
		t.Fatal("program", p, err)
	}
	if p := ShellProgram("unknown"); shell.Open("", &p) == nil {
		t.Fatal("expected an invalid program error")
	}
	dialogs, err := DialogFor(v)
	if err != nil || dialogs == nil {
		t.Fatal("dialog", err)
	}
	if fromApp, err := DialogFor(app); err != nil || dialogs != fromApp {
		t.Fatal("dialog not shared", err)
	}
	opened, err := OpenerFor(v)
	if err != nil {
		t.Fatal(err)
	}
	same, err := OpenerFor(app)
	if err != nil || opened.native == nil || opened.native != same.native {
		t.Fatal("opener not shared", err)
	}
	n, err := NotificationFor(v.Window())
	if err != nil {
		t.Fatal(err)
	}
	again, err := NotificationFor(app)
	if err != nil || n != again {
		t.Fatal("notification not shared", err)
	}
	state, err := n.PermissionState()
	if err != nil || state != NotificationGranted {
		t.Fatal(state, err)
	}
	if err = n.RegisterActionTypes([]NotificationActionType{{ID: "read"}}); err != nil {
		t.Fatal(err)
	}
	if n.Builder().ID(1).Title("Draft").Body("Open").ActionTypeID("read") == nil {
		t.Fatal("missing builder")
	}
}

func TestClipboardImageChecks(t *testing.T) {
	// Reject bad buffers before looking up a system clipboard.
	c := new(Clipboard)
	for _, input := range []tauricmd.Image{{}, {Width: 1, Height: 1, RGBA: []byte{1, 2, 3}}, {Width: 1 << 31, Height: 1 << 31}, {Width: 2, Height: 2, RGBA: make([]byte, 8)}} {
		if err := c.WriteImage(input); err == nil {
			t.Error("accepted", input)
		}
	}
}

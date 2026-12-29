//go:build windows || (linux && !android)

package runtime_test

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

// Keep native event loops and temporary WebView2 profiles out of the process
// used by the constructor tests. The parent owns the desktop lock.
func TestAnyThreadDesktopLoop(t *testing.T) {
	const flag = "GOURI_TEST_WORKER_DESKTOP"
	if os.Getenv(flag) == "" {
		guitest.Require(t)
		if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			t.Skip("requires a desktop display")
		}
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		dir, err := os.MkdirTemp("", "gouri-worker-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestAnyThreadDesktopLoop$", "-test.v")
		cmd.Env = append(os.Environ(), flag+"="+dir)
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "worker window ready") {
			t.Fatalf("worker desktop: %v\n%s", err, out)
		}
		return
	}
	if !guitest.Enabled() {
		t.Fatal("desktop tests disabled")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var app core.App
	var ready bool
	var err error
	app, err = gourirt.NewApp(gourirt.WithAnyThread(), gourirt.WithDataDirectory(os.Getenv(flag)), gourirt.WithRunEvent(func(_ gourirt.AppHandle, event gourirt.RunEvent) {
		if _, ok := event.(gourirt.RunEventReady); ok {
			_, ready = gourirt.GetWebviewWindow(app, "worker")
			app.Quit()
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	visible := false
	cfg := core.Config{ProductName: "Worker", Identifier: "org.example.worker", Version: "1.0.0"}
	cfg.App.TauriWindowDefaults = true
	cfg.App.Windows = []core.WindowOptions{{Label: "worker", URL: "about:blank", Visible: &visible}}
	if err := app.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if code, err := gourirt.RunReturn(app); err != nil || code != 0 || !ready {
		t.Fatalf("RunReturn = %d %v ready %v", code, err, ready)
	}
	t.Log("worker window ready")
}

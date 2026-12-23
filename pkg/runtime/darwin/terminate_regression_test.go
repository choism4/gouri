//go:build darwin && !ios

package darwin

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

// runTerminateChild drives [NSApp terminate:] (what Cmd+Q, the Quit menu item,
// Dock quit and system logout send) twice: the first OnExitRequested call
// prevents the exit, the second allows it. AppKit must then terminate the
// process itself; Run returning means termination was cancelled, which blocks
// system logout.
func runTerminateChild(logger *slog.Logger) int {
	var calls atomic.Int32
	app, err := NewApp(WithLogger(logger), WithSmokeTest(60*time.Second), WithOnExitRequested(func() bool {
		return calls.Add(1) > 1
	}))
	if err != nil {
		logger.Error("native_child_new_app_failed", "error", err.Error())
		return 1
	}
	hidden := false
	if _, err := app.CreateWindow(core.WindowOptions{Label: "main", Width: 200, Height: 120, Visible: &hidden}); err != nil {
		logger.Error("native_child_window_failed", "error", err.Error())
		return 1
	}
	terminate := func() {
		objc.DispatchMainAsync(func() {
			sharedApplication().Send(objc.Sel("terminate:"), pureobjc.ID(0))
		})
	}
	fail := func(msg string) {
		logger.Error("native_child_failed", "name", "terminate", "error", msg)
		os.Exit(1)
	}
	go func() {
		for !app.running.Load() {
			time.Sleep(5 * time.Millisecond)
		}
		terminate()
		if !waitFor(5*time.Second, func() bool { return calls.Load() == 1 }) {
			fail("OnExitRequested not called for terminate:")
		}
		time.Sleep(300 * time.Millisecond)
		if !app.running.Load() || len(app.Windows()) != 1 {
			fail("prevented exit still stopped the app or closed windows")
		}
		logger.Info("terminate_child_prevented_ok")
		terminate()
		time.Sleep(10 * time.Second)
		fail("allowed terminate: did not end the process")
	}()
	err = app.Run()
	logger.Error("native_child_failed", "name", "terminate", "error", "Run returned after an allowed terminate: (termination was cancelled)", "run_err", err)
	return 1
}

// Cmd+Q and logout go through applicationShouldTerminate:. It must cancel only
// when OnExitRequested prevents the exit (Tauri ExitRequested + prevent_exit);
// otherwise AppKit terminates the process after applicationWillTerminate:
// tears down windows, as in tao.
func TestDarwinTerminateHonoursExitRequested(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), nativeChildEnv+"=terminate")
	out, err := cmd.CombinedOutput()
	text := string(out)
	if err != nil {
		t.Fatalf("terminate child failed: %v\noutput:\n%s", err, text)
	}
	for _, marker := range []string{`"terminate_child_prevented_ok"`, `"app_will_terminate","windows":1`} {
		if !strings.Contains(text, marker) {
			t.Fatalf("terminate child output missing %s:\n%s", marker, text)
		}
	}
	if strings.Contains(text, `"native_child_failed"`) {
		t.Fatalf("terminate child reported failure:\n%s", text)
	}
}

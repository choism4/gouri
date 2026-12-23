//go:build darwin && !ios

package darwin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

// nativeChildEnv selects a native regression scenario that runs inside a child
// test process with a real NSApplication run loop on the main OS thread.
const nativeChildEnv = "GOURI_DARWIN_NATIVE_CHILD"

// nativeScenario runs on a background goroutine while [NSApp run] is active on the
// main thread. It must not call app.Quit; the harness quits after it returns.
type nativeScenario func(app *App, logger *slog.Logger) error

var nativeScenarios = map[string]nativeScenario{}

func registerNativeScenario(name string, fn nativeScenario) {
	nativeScenarios[name] = fn
}

// runNativeChild is dispatched from TestMain when nativeChildEnv is set.
func runNativeChild(name string) int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	switch name {
	case "quit_before_run":
		return runQuitBeforeRunChild(logger)
	case "terminate":
		return runTerminateChild(logger)
	}
	fn := nativeScenarios[name]
	if fn == nil {
		logger.Error("native_child_unknown", "name", name)
		return 2
	}
	app, err := NewApp(WithLogger(logger), WithSmokeTest(60*time.Second))
	if err != nil {
		logger.Error("native_child_new_app_failed", "error", err.Error())
		return 1
	}
	// An anchor window keeps the run loop alive while scenarios close their own windows.
	hidden := false
	if _, err := app.CreateWindow(core.WindowOptions{Label: "anchor", Width: 200, Height: 120, Visible: &hidden}); err != nil {
		logger.Error("native_child_anchor_failed", "error", err.Error())
		return 1
	}

	var scenarioErr error
	go func() {
		defer app.Quit()
		for !app.running.Load() {
			time.Sleep(5 * time.Millisecond)
		}
		defer func() {
			if r := recover(); r != nil {
				scenarioErr = fmt.Errorf("scenario panic: %v", r)
			}
		}()
		scenarioErr = fn(app, logger)
	}()
	if err := app.Run(); err != nil {
		logger.Error("native_child_run_failed", "error", err.Error())
		return 1
	}
	if scenarioErr != nil {
		logger.Error("native_child_failed", "name", name, "error", scenarioErr.Error())
		return 1
	}
	logger.Info("native_child_ok", "name", name)
	return 0
}

// runNativeScenario executes scenario name in a child process. Extra env entries
// (for example NSZombieEnabled=YES) make use-after-free deterministic.
func runNativeScenario(t *testing.T, name string, extraEnv ...string) string {
	t.Helper()
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
	cmd.Env = append(append(os.Environ(), nativeChildEnv+"="+name), extraEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("native scenario %q failed: %v\noutput:\n%s", name, err, string(out))
	}
	if !strings.Contains(string(out), `"native_child_ok"`) {
		t.Fatalf("native scenario %q missing success marker:\n%s", name, string(out))
	}
	return string(out)
}

// onMain runs fn on the main thread and returns its result.
func onMain[T any](fn func() T) T {
	var out T
	objc.DispatchMainSync(func() { out = fn() })
	return out
}

func waitFor(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cond()
}

func nativeHandles(w *Window) (nsWin, webView pureobjc.ID) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.nsWindow, w.webView
}

func boolPtr(v bool) *bool { return &v }

var errScenario = errors.New("scenario assertion failed")

func scenarioErrorf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errScenario, fmt.Sprintf(format, args...))
}

// Ensure sync is referenced even if scenarios are trimmed.
var _ sync.Mutex

// runQuitBeforeRunChild quits before entering the run loop; Run must return
// instead of blocking in [NSApp run] forever.
func runQuitBeforeRunChild(logger *slog.Logger) int {
	app, err := NewApp(WithLogger(logger), WithSmokeTest(60*time.Second))
	if err != nil {
		logger.Error("native_child_new_app_failed", "error", err.Error())
		return 1
	}
	hidden := false
	if _, err := app.CreateWindow(core.WindowOptions{Label: "early", Width: 200, Height: 120, Visible: &hidden}); err != nil {
		logger.Error("native_child_anchor_failed", "error", err.Error())
		return 1
	}
	app.Quit()
	done := make(chan error, 1)
	go func() {
		time.Sleep(20 * time.Second)
		done <- errors.New("Run did not return after Quit")
	}()
	go func() {
		err := <-done
		logger.Error("native_child_failed", "name", "quit_before_run", "error", err.Error())
		os.Exit(1)
	}()
	if err := app.Run(); err != nil {
		logger.Error("native_child_run_failed", "error", err.Error())
		return 1
	}
	logger.Info("native_child_ok", "name", "quit_before_run")
	return 0
}

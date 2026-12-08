//go:build darwin

package darwin

import (
	"log/slog"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func init() {
	registerNativeScenario("fullscreen", scenarioFullscreen)
}

// Fullscreen needs a regular, active application (AppKit refuses it for
// accessory apps), so this scenario activates the test process.
func activateForFullscreen(app *App) {
	app.SetActivationPolicy(ActivationPolicyRegular)
	objc.DispatchMainSync(func() {
		sharedApplication().Send(objc.Sel("activateIgnoringOtherApps:"), true)
	})
	time.Sleep(500 * time.Millisecond)
}

func fullscreenSettled(w *Window, want bool) func() bool {
	return func() bool {
		w.mu.Lock()
		transition := w.fsTransition
		w.mu.Unlock()
		return !transition && w.IsFullscreen() == want
	}
}

// tao parity: toggleFullScreen: is ignored without Titled|Resizable and while a
// transition animation runs. Undecorated windows must still enter fullscreen and
// get their style back afterwards, and a request made mid-transition must win.
func scenarioFullscreen(app *App, _ *slog.Logger) error {
	activateForFullscreen(app)
	cases := []struct {
		label string
		opts  core.WindowOptions
	}{
		{"fs-decorated", core.WindowOptions{Label: "fs-decorated", Width: 360, Height: 240, Resizable: true}},
		{"fs-undecorated", core.WindowOptions{Label: "fs-undecorated", Width: 360, Height: 240, Resizable: true, Decorations: boolPtr(false)}},
		{"fs-on-top", core.WindowOptions{Label: "fs-on-top", Width: 360, Height: 240, Resizable: true, AlwaysOnTop: true}},
	}
	for _, tc := range cases {
		wc, err := app.CreateWindow(tc.opts)
		if err != nil {
			return err
		}
		w := wc.(*Window)
		nsWin, _ := nativeHandles(w)
		objc.DispatchMainSync(func() { nsWin.Send(objc.Sel("makeKeyAndOrderFront:"), pureobjc.ID(0)) })
		time.Sleep(500 * time.Millisecond)
		origMask := onMain(func() uintptr { return objc.SendUintptr(nsWin, objc.Sel("styleMask")) })
		origLevel := onMain(func() uintptr { return objc.SendUintptr(nsWin, objc.Sel("level")) })

		if err := w.SetFullscreen(true); err != nil {
			return err
		}
		if !waitFor(15*time.Second, fullscreenSettled(w, true)) {
			return scenarioErrorf("%s: never entered fullscreen", tc.label)
		}
		if err := w.SetFullscreen(false); err != nil {
			return err
		}
		if !waitFor(15*time.Second, fullscreenSettled(w, false)) {
			return scenarioErrorf("%s: never left fullscreen", tc.label)
		}
		if got := onMain(func() uintptr { return objc.SendUintptr(nsWin, objc.Sel("styleMask")) }); got != origMask {
			return scenarioErrorf("%s: style mask %#x after fullscreen, want %#x", tc.label, got, origMask)
		}
		if got := onMain(func() uintptr { return objc.SendUintptr(nsWin, objc.Sel("level")) }); got != origLevel {
			return scenarioErrorf("%s: window level %d after fullscreen, want %d", tc.label, got, origLevel)
		}

		// Enter, then immediately ask to leave while the animation is running.
		if err := w.SetFullscreen(true); err != nil {
			return err
		}
		if !waitFor(5*time.Second, func() bool {
			w.mu.Lock()
			defer w.mu.Unlock()
			return w.fsTransition
		}) {
			return scenarioErrorf("%s: fullscreen transition never started", tc.label)
		}
		if err := w.SetFullscreen(false); err != nil {
			return err
		}
		if !waitFor(20*time.Second, fullscreenSettled(w, false)) {
			return scenarioErrorf("%s: exit requested during the enter animation was lost (fullscreen=%v)", tc.label, w.IsFullscreen())
		}
		if err := w.Close(); err != nil {
			return err
		}
		time.Sleep(300 * time.Millisecond)
	}
	return nil
}

func TestDarwinFullscreenUndecoratedAndMidTransition(t *testing.T) {
	runNativeScenario(t, "fullscreen")
}

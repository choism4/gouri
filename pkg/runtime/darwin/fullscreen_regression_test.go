//go:build darwin && !ios

package darwin

import (
	"log/slog"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/internal/port/sys/objc"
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
	// Activation is asynchronous; CI runners may never report isActive, so this
	// waits for it without failing (fullscreen failures are reported below).
	waitFor(5*time.Second, func() bool {
		return onMain(func() bool { return objc.SendBool(sharedApplication(), objc.Sel("isActive")) })
	})
}

// fullscreenStep requests fullscreen=want and waits until AppKit reports a
// finished transition (did-enter, did-exit or did-fail callbacks) that leaves
// the window in the wanted state. Waiting on the callbacks instead of polling
// the style mask keeps the next request from racing the animation.
func fullscreenStep(w *Window, label string, want bool) error {
	start := w.fsSettled.Load()
	if err := w.SetFullscreen(want); err != nil {
		return err
	}
	ok := waitFor(30*time.Second, func() bool {
		if w.fsSettled.Load() == start {
			return false
		}
		w.mu.Lock()
		busy := w.fsTransition || w.fsTarget != nil
		w.mu.Unlock()
		return !busy && w.IsFullscreen() == want
	})
	if !ok {
		return scenarioErrorf("%s: fullscreen=%v never settled (fullscreen=%v, transitions=%d)", label, want, w.IsFullscreen(), w.fsSettled.Load()-start)
	}
	return nil
}

func styleMaskOf(nsWin pureobjc.ID) uintptr {
	return onMain(func() uintptr { return objc.SendUintptr(nsWin, objc.Sel("styleMask")) })
}

func levelOf(nsWin pureobjc.ID) uintptr {
	return onMain(func() uintptr { return objc.SendUintptr(nsWin, objc.Sel("level")) })
}

func openFullscreenWindow(app *App, opts core.WindowOptions) (*Window, pureobjc.ID, error) {
	wc, err := app.CreateWindow(opts)
	if err != nil {
		return nil, 0, err
	}
	w := wc.(*Window)
	nsWin, _ := nativeHandles(w)
	objc.DispatchMainSync(func() { nsWin.Send(objc.Sel("makeKeyAndOrderFront:"), pureobjc.ID(0)) })
	if !waitFor(5*time.Second, func() bool { return onMain(func() bool { return objc.SendBool(nsWin, objc.Sel("isVisible")) }) }) {
		return nil, 0, scenarioErrorf("%s: window never became visible", opts.Label)
	}
	return w, nsWin, nil
}

func closeAndWait(app *App, w *Window, label string) error {
	if err := w.Close(); err != nil {
		return err
	}
	if !waitFor(5*time.Second, func() bool { _, ok := app.WindowByLabel(label); return !ok }) {
		return scenarioErrorf("%s: window never closed", label)
	}
	return nil
}

// tao parity: toggleFullScreen: is ignored without Titled|Resizable and while a
// transition animation runs. Undecorated windows must still enter fullscreen and
// get their style back afterwards, a request made mid-transition must win, and
// resizable/always-on-top changes made while fullscreen must survive the exit.
func scenarioFullscreen(app *App, _ *slog.Logger) error {
	activateForFullscreen(app)
	cases := []core.WindowOptions{
		{Label: "fs-decorated", Width: 360, Height: 240, Resizable: true},
		{Label: "fs-undecorated", Width: 360, Height: 240, Resizable: true, Decorations: boolPtr(false)},
		{Label: "fs-on-top", Width: 360, Height: 240, Resizable: true, AlwaysOnTop: true},
	}
	for _, opts := range cases {
		label := opts.Label
		w, nsWin, err := openFullscreenWindow(app, opts)
		if err != nil {
			return err
		}
		origMask, origLevel := styleMaskOf(nsWin), levelOf(nsWin)

		if err := fullscreenStep(w, label, true); err != nil {
			return err
		}
		if err := fullscreenStep(w, label, false); err != nil {
			return err
		}
		if got := styleMaskOf(nsWin); got != origMask {
			return scenarioErrorf("%s: style mask %#x after fullscreen, want %#x", label, got, origMask)
		}
		if got := levelOf(nsWin); got != origLevel {
			return scenarioErrorf("%s: window level %d after fullscreen, want %d", label, got, origLevel)
		}

		// Ask to leave while the enter animation runs. Requests made on the main
		// thread right after toggleFullScreen: cannot race the will-enter callback.
		start := w.fsSettled.Load()
		objc.DispatchMainSync(func() {
			w.setFullscreenOnMain(nsWin, true)
			w.setFullscreenOnMain(nsWin, false)
		})
		if !waitFor(30*time.Second, func() bool {
			w.mu.Lock()
			busy := w.fsTransition || w.fsTarget != nil
			w.mu.Unlock()
			return w.fsSettled.Load() >= start+2 && !busy && !w.IsFullscreen()
		}) {
			return scenarioErrorf("%s: exit requested during the enter animation was lost (fullscreen=%v, transitions=%d)", label, w.IsFullscreen(), w.fsSettled.Load()-start)
		}
		if got := styleMaskOf(nsWin); got != origMask {
			return scenarioErrorf("%s: style mask %#x after mid-transition exit, want %#x", label, got, origMask)
		}
		if err := closeAndWait(app, w, label); err != nil {
			return err
		}
	}

	// Changes made while fullscreen are the desired state on exit (tao keeps
	// resizable/decorations as desired state instead of restoring a snapshot).
	w, nsWin, err := openFullscreenWindow(app, core.WindowOptions{Label: "fs-desired", Width: 360, Height: 240, Resizable: true})
	if err != nil {
		return err
	}
	if err := fullscreenStep(w, "fs-desired", true); err != nil {
		return err
	}
	if err := w.SetResizable(false); err != nil {
		return err
	}
	if err := w.SetAlwaysOnTop(true); err != nil {
		return err
	}
	if err := fullscreenStep(w, "fs-desired", false); err != nil {
		return err
	}
	if mask := styleMaskOf(nsWin); mask&nsWindowStyleMaskResizable != 0 {
		return scenarioErrorf("fs-desired: SetResizable(false) made while fullscreen was reverted (mask %#x)", mask)
	}
	if level := levelOf(nsWin); level != nsFloatingWindowLevel {
		return scenarioErrorf("fs-desired: SetAlwaysOnTop(true) made while fullscreen was reverted (level %d)", level)
	}
	if err := closeAndWait(app, w, "fs-desired"); err != nil {
		return err
	}

	// An always-on-top window turned normal while fullscreen stays normal.
	w, nsWin, err = openFullscreenWindow(app, core.WindowOptions{Label: "fs-desired-top", Width: 360, Height: 240, Resizable: true, AlwaysOnTop: true})
	if err != nil {
		return err
	}
	if err := fullscreenStep(w, "fs-desired-top", true); err != nil {
		return err
	}
	if err := w.SetAlwaysOnTop(false); err != nil {
		return err
	}
	if err := fullscreenStep(w, "fs-desired-top", false); err != nil {
		return err
	}
	if level := levelOf(nsWin); level != nsNormalWindowLevel {
		return scenarioErrorf("fs-desired-top: SetAlwaysOnTop(false) made while fullscreen was reverted (level %d)", level)
	}
	return closeAndWait(app, w, "fs-desired-top")
}

func TestDarwinFullscreenUndecoratedAndMidTransition(t *testing.T) {
	runNativeScenario(t, "fullscreen")
}

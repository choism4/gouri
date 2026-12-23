//go:build darwin && !ios

package darwin

import (
	"log/slog"
	"sync"
	"sync/atomic"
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

const (
	nsWindowStyleMaskMiniaturizable      = uintptr(1 << 2)
	nsWindowStyleMaskResizable           = uintptr(1 << 3)
	nsWindowStyleMaskFullScreen          = uintptr(1 << 14)
	nsWindowStyleMaskFullSizeContentView = uintptr(1 << 15)

	nsWindowTitleHidden = uintptr(1)

	// The levels of tao's ffi.rs.
	nsNormalWindowLevel   = uintptr(0)
	nsFloatingWindowLevel = uintptr(5)
)

// fullscreenWatch counts the fullscreen transitions that AppKit reports.
type fullscreenWatch struct{ started, ended atomic.Int64 }

var (
	fullscreenWatches sync.Map // observer -> *fullscreenWatch

	fullscreenWatchClass = sync.OnceValues(func() (pureobjc.Class, error) {
		count := func(field func(*fullscreenWatch) *atomic.Int64) func(pureobjc.ID, pureobjc.SEL, pureobjc.ID) {
			return func(self pureobjc.ID, _ pureobjc.SEL, _ pureobjc.ID) {
				if w, ok := fullscreenWatches.Load(self); ok {
					field(w.(*fullscreenWatch)).Add(1)
				}
			}
		}
		return pureobjc.RegisterClass("GouriTestFullscreenWatch", pureobjc.GetClass("NSObject"), nil, nil, []pureobjc.MethodDef{
			{Cmd: objc.Sel("started:"), Fn: count(func(w *fullscreenWatch) *atomic.Int64 { return &w.started })},
			{Cmd: objc.Sel("ended:"), Fn: count(func(w *fullscreenWatch) *atomic.Int64 { return &w.ended })},
		})
	})
)

// watchFullscreen counts the transitions of nsWin, for the rest of the process.
func watchFullscreen(nsWin pureobjc.ID) (*fullscreenWatch, error) {
	cls, err := fullscreenWatchClass()
	if err != nil {
		return nil, err
	}
	watch := &fullscreenWatch{}
	objc.DispatchMainSync(func() {
		observer := pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		fullscreenWatches.Store(observer, watch)
		for name, sel := range map[string]string{
			"NSWindowWillEnterFullScreenNotification": "started:", "NSWindowWillExitFullScreenNotification": "started:",
			"NSWindowDidEnterFullScreenNotification": "ended:", "NSWindowDidExitFullScreenNotification": "ended:",
		} {
			notificationCenter().Send(objc.Sel("addObserver:selector:name:object:"), observer, objc.Sel(sel), objc.NSString(name), nsWin)
		}
	})
	return watch, nil
}

// fullscreenStep requests fullscreen=want and waits until AppKit reports a finished
// transition that leaves the window in the wanted state. Waiting on the notifications
// instead of polling the style mask keeps the next request from racing the animation.
func fullscreenStep(w *Window, watch *fullscreenWatch, label string, want bool) error {
	nsWin, _ := nativeHandles(w)
	start := watch.ended.Load()
	if err := w.SetFullscreen(want); err != nil {
		return err
	}
	if !waitFor(30*time.Second, func() bool {
		return watch.ended.Load() > start && nativeFullscreen(nsWin) == want && w.IsFullscreen() == want
	}) {
		return scenarioErrorf("%s: fullscreen=%v never settled (fullscreen=%v, transitions=%d)", label, want, w.IsFullscreen(), watch.ended.Load()-start)
	}
	return nil
}

func nativeFullscreen(nsWin pureobjc.ID) bool {
	return styleMaskOf(nsWin)&nsWindowStyleMaskFullScreen != 0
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

// Undecorated windows must enter fullscreen and get their style back afterwards, a request
// made in the middle of a transition must win, and resizable changes made in fullscreen
// must survive the exit. A window on top loses that in fullscreen, as in tao.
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
		watch, err := watchFullscreen(nsWin)
		if err != nil {
			return err
		}
		origMask := styleMaskOf(nsWin)
		if want := map[bool]uintptr{false: nsNormalWindowLevel, true: nsFloatingWindowLevel}[opts.AlwaysOnTop]; levelOf(nsWin) != want {
			return scenarioErrorf("%s: window level %d, want %d", label, levelOf(nsWin), want)
		}

		if err := fullscreenStep(w, watch, label, true); err != nil {
			return err
		}
		if err := fullscreenStep(w, watch, label, false); err != nil {
			return err
		}
		if got := styleMaskOf(nsWin); got != origMask {
			return scenarioErrorf("%s: style mask %#x after fullscreen, want %#x", label, got, origMask)
		}
		if got := levelOf(nsWin); got != nsNormalWindowLevel {
			return scenarioErrorf("%s: window level %d after fullscreen, want %d", label, got, nsNormalWindowLevel)
		}

		// Ask to leave while the enter animation runs.
		started, ended := watch.started.Load(), watch.ended.Load()
		if err := w.SetFullscreen(true); err != nil {
			return err
		}
		if !waitFor(10*time.Second, func() bool { return watch.started.Load() > started }) {
			return scenarioErrorf("%s: the transition never started", label)
		}
		if err := w.SetFullscreen(false); err != nil {
			return err
		}
		if !waitFor(30*time.Second, func() bool {
			return watch.ended.Load() >= ended+2 && !w.IsFullscreen() && !nativeFullscreen(nsWin)
		}) {
			return scenarioErrorf("%s: exit requested during the enter animation was lost (fullscreen=%v, transitions=%d)", label, w.IsFullscreen(), watch.ended.Load()-ended)
		}
		if got := styleMaskOf(nsWin); got != origMask {
			return scenarioErrorf("%s: style mask %#x after mid-transition exit, want %#x", label, got, origMask)
		}
		if err := closeAndWait(app, w, label); err != nil {
			return err
		}
	}

	w, nsWin, err := openFullscreenWindow(app, core.WindowOptions{Label: "fs-desired", Width: 360, Height: 240, Resizable: true})
	if err != nil {
		return err
	}
	watch, err := watchFullscreen(nsWin)
	if err != nil {
		return err
	}
	if err := fullscreenStep(w, watch, "fs-desired", true); err != nil {
		return err
	}
	if err := w.SetResizable(false); err != nil {
		return err
	}
	if err := fullscreenStep(w, watch, "fs-desired", false); err != nil {
		return err
	}
	if mask := styleMaskOf(nsWin); mask&nsWindowStyleMaskResizable != 0 {
		return scenarioErrorf("fs-desired: SetResizable(false) made while fullscreen was reverted (mask %#x)", mask)
	}
	return closeAndWait(app, w, "fs-desired")
}

func TestDarwinFullscreenUndecoratedAndMidTransition(t *testing.T) {
	runNativeScenario(t, "fullscreen")
}

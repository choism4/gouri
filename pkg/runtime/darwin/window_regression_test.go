//go:build darwin && !ios

package darwin

import (
	"errors"
	"log/slog"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func init() {
	registerNativeScenario("borderless_key", scenarioBorderlessKey)
	registerNativeScenario("first_responder", scenarioFirstResponder)
	registerNativeScenario("user_close", scenarioUserClose)
	registerNativeScenario("close_race", scenarioCloseRace)
	registerNativeScenario("top_left_position", scenarioTopLeftPosition)
	registerNativeScenario("hook_closes", scenarioHookCloses)
	registerNativeScenario("hook_closes_new", scenarioHookClosesNewWindow)
	registerNativeScenario("hook_closes_queued", scenarioHookClosesInQueuedFullscreen)
	registerNativeScenario("show_focus_split", scenarioShowFocusSplit)
}

// A window created with decorations disabled must still accept keyboard focus.
// Plain NSWindow returns NO from canBecomeKeyWindow for borderless windows, so
// text inputs in custom-titlebar apps never receive key events.
func scenarioBorderlessKey(app *App, _ *slog.Logger) error {
	wc, err := app.CreateWindow(core.WindowOptions{Label: "borderless", Width: 320, Height: 240, Resizable: true, Decorations: boolPtr(false)})
	if err != nil {
		return err
	}
	w := wc.(*Window)
	nsWin, _ := nativeHandles(w)
	if !onMain(func() bool { return objc.SendBool(nsWin, objc.Sel("canBecomeKeyWindow")) }) {
		return scenarioErrorf("borderless window canBecomeKeyWindow = NO")
	}
	if !onMain(func() bool { return objc.SendBool(nsWin, objc.Sel("canBecomeMainWindow")) }) {
		return scenarioErrorf("borderless window canBecomeMainWindow = NO")
	}
	mask := onMain(func() uintptr { return objc.SendUintptr(nsWin, objc.Sel("styleMask")) })
	if mask&nsWindowStyleMaskMiniaturizable == 0 {
		return scenarioErrorf("borderless window style mask %#x lacks Miniaturizable; minimize() is a no-op", mask)
	}
	if err := w.Minimize(); err != nil {
		return err
	}
	if !waitFor(5*time.Second, w.IsMinimized) {
		return scenarioErrorf("borderless window did not minimize")
	}
	if err := w.Unminimize(); err != nil {
		return err
	}
	if !waitFor(5*time.Second, func() bool { return !w.IsMinimized() }) {
		return scenarioErrorf("borderless window did not restore from minimize")
	}
	// Toggling decorations at runtime must keep the window focusable as well.
	if err := w.SetDecorations(true); err != nil {
		return err
	}
	if err := w.SetDecorations(false); err != nil {
		return err
	}
	if !onMain(func() bool { return objc.SendBool(nsWin, objc.Sel("canBecomeKeyWindow")) }) {
		return scenarioErrorf("window lost key focus ability after SetDecorations(false)")
	}
	return w.Close()
}

// The web view must be the window's first responder so typing works without a
// click first (upstream wry issue 739).
func scenarioFirstResponder(app *App, _ *slog.Logger) error {
	wc, err := app.CreateWindow(core.WindowOptions{Label: "responder", Width: 320, Height: 240})
	if err != nil {
		return err
	}
	w := wc.(*Window)
	nsWin, wv := nativeHandles(w)
	ok := onMain(func() bool {
		fr := nsWin.Send(objc.Sel("firstResponder"))
		if fr == 0 {
			return false
		}
		if fr == wv {
			return true
		}
		return objc.IsKindOfClass(fr, objc.Class("NSView")) && objc.SendBoolWithID(fr, objc.Sel("isDescendantOf:"), wv)
	})
	if !ok {
		return scenarioErrorf("web view is not the first responder of a newly shown window")
	}
	return w.Close()
}

// Closing through AppKit (red close button / Cmd+W both call performClose:) runs
// the windowWillClose: delegate path. Run with NSZombieEnabled so any message to
// a released window, web view or delegate aborts the process.
func scenarioUserClose(app *App, _ *slog.Logger) error {
	for i := 0; i < 5; i++ {
		wc, err := app.CreateWindow(core.WindowOptions{Label: "user-close", Width: 320, Height: 240})
		if err != nil {
			return err
		}
		w := wc.(*Window)
		if err := w.LoadHTML("<!doctype html><title>x</title><body>close me</body>", ""); err != nil {
			return err
		}
		time.Sleep(150 * time.Millisecond)
		nsWin, _ := nativeHandles(w)
		objc.DispatchMainSync(func() {
			nsWin.Send(objc.Sel("performClose:"), pureobjc.ID(0))
		})
		if !waitFor(3*time.Second, func() bool { return !app.WindowExists("user-close") }) {
			return scenarioErrorf("window still registered after performClose:")
		}
		// Let AppKit finish the close transaction and drain autorelease pools.
		time.Sleep(300 * time.Millisecond)
		objc.DispatchMainSync(func() {})
	}
	return nil
}

// Window methods dispatch to the main thread after reading native handles. A
// concurrent Close() must not let a queued closure message a released object.
func scenarioCloseRace(app *App, _ *slog.Logger) error {
	for i := 0; i < 80; i++ {
		wc, err := app.CreateWindow(core.WindowOptions{Label: "race", Width: 200, Height: 150})
		if err != nil {
			return err
		}
		w := wc.(*Window)
		var wg sync.WaitGroup
		stop := make(chan struct{})
		for g := 0; g < 6; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					select {
					case <-stop:
						return
					default:
					}
					_ = w.Eval("1+1")
					w.SetTitle("t")
					w.SetSize(210, 160)
					_, _ = w.InnerSize()
					_ = w.IsVisible()
					_ = w.SetZoom(1.0)
				}
			}()
		}
		time.Sleep(5 * time.Millisecond)
		if err := w.Close(); err != nil {
			return err
		}
		time.Sleep(2 * time.Millisecond)
		close(stop)
		wg.Wait()
		objc.DispatchMainSync(func() {})
	}
	time.Sleep(200 * time.Millisecond)
	objc.DispatchMainSync(func() {})
	return nil
}

func primaryScreenHeight() float64 {
	screens := pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("screens"))
	if screens == 0 || objc.SendUintptr(screens, objc.Sel("count")) == 0 {
		return 0
	}
	primary := screens.Send(objc.Sel("objectAtIndex:"), uintptr(0))
	return objc.SendRect(primary, objc.Sel("frame")).Size.Height
}

// Window geometry follows tao/Tauri: physical pixels, with positions measured
// from the top-left corner of the primary screen. AppKit frames are logical
// points with a bottom-left origin, so every getter and setter converts.
func scenarioTopLeftPosition(app *App, _ *slog.Logger) error {
	wc, err := app.CreateWindow(core.WindowOptions{Label: "pos", Width: 300, Height: 200, Resizable: true})
	if err != nil {
		return err
	}
	w := wc.(*Window)
	nsWin, _ := nativeHandles(w)
	scale := w.ScaleFactor()
	screenH := onMain(primaryScreenHeight)

	if err := w.SetPosition(240, 280); err != nil {
		return err
	}
	frame := onMain(func() objc.NSRect { return objc.SendRect(nsWin, objc.Sel("frame")) })
	top := screenH - (frame.Origin.Y + frame.Size.Height)
	if math.Abs(frame.Origin.X*scale-240) > 0.5 || math.Abs(top*scale-280) > 0.5 {
		return scenarioErrorf("SetPosition(240,280) placed frame at logical x=%v top=%v (scale %v, screen height %v)", frame.Origin.X, top, scale, screenH)
	}
	if x, y := w.OuterPosition(); x != 240 || y != 280 {
		return scenarioErrorf("OuterPosition() = (%d,%d), want (240,280)", x, y)
	}
	content := onMain(func() objc.NSRect { return objc.SendRectWithRect(nsWin, objc.Sel("contentRectForFrameRect:"), frame) })
	wantIX := int(math.Round(content.Origin.X * scale))
	wantIY := int(math.Round((screenH - (content.Origin.Y + content.Size.Height)) * scale))
	if ix, iy := w.InnerPosition(); ix != wantIX || iy != wantIY {
		return scenarioErrorf("InnerPosition() = (%d,%d), want (%d,%d)", ix, iy, wantIX, wantIY)
	}

	// Sizes: physical in, physical out.
	w.SetSize(600, 400)
	if !waitFor(2*time.Second, func() bool { iw, ih := w.InnerSize(); return iw == 600 && ih == 400 }) {
		iw, ih := w.InnerSize()
		return scenarioErrorf("SetSize(600,400) then InnerSize() = (%d,%d)", iw, ih)
	}
	content = onMain(func() objc.NSRect {
		return objc.SendRectWithRect(nsWin, objc.Sel("contentRectForFrameRect:"), objc.SendRect(nsWin, objc.Sel("frame")))
	})
	if math.Abs(content.Size.Width-600/scale) > 0.5 || math.Abs(content.Size.Height-400/scale) > 0.5 {
		return scenarioErrorf("SetSize(600,400) gave logical content %vx%v at scale %v", content.Size.Width, content.Size.Height, scale)
	}
	frame = onMain(func() objc.NSRect { return objc.SendRect(nsWin, objc.Sel("frame")) })
	if ow, oh := w.OuterSize(); ow != int(math.Round(frame.Size.Width*scale)) || oh != int(math.Round(frame.Size.Height*scale)) {
		return scenarioErrorf("OuterSize() = (%d,%d), frame %vx%v at scale %v", ow, oh, frame.Size.Width, frame.Size.Height, scale)
	}
	if err := w.SetMinSize(500, 300); err != nil {
		return err
	}
	minSize := onMain(func() objc.NSSize { return pureobjc.Send[objc.NSSize](nsWin, objc.Sel("contentMinSize")) })
	if math.Abs(minSize.Width-500/scale) > 0.01 || math.Abs(minSize.Height-300/scale) > 0.01 {
		return scenarioErrorf("SetMinSize(500,300) gave logical min %vx%v at scale %v", minSize.Width, minSize.Height, scale)
	}

	// window-state style round trip: reading and writing back must not drift.
	for i := 0; i < 3; i++ {
		x, y := w.OuterPosition()
		iw, ih := w.InnerSize()
		if err := w.SetPosition(x, y); err != nil {
			return err
		}
		w.SetSize(iw, ih)
		objc.DispatchMainSync(func() {})
		x2, y2 := w.OuterPosition()
		iw2, ih2 := w.InnerSize()
		if x2 != x || y2 != y || iw2 != iw || ih2 != ih {
			return scenarioErrorf("round trip drifted: pos (%d,%d)->(%d,%d) size (%d,%d)->(%d,%d)", x, y, x2, y2, iw, ih, iw2, ih2)
		}
	}
	return w.Close()
}

func TestDarwinBorderlessWindowAcceptsKeyFocus(t *testing.T) {
	runNativeScenario(t, "borderless_key")
}

func TestDarwinWebViewIsFirstResponder(t *testing.T) {
	runNativeScenario(t, "first_responder")
}

func TestDarwinUserCloseDoesNotUseFreedObjects(t *testing.T) {
	runNativeScenario(t, "user_close", "NSZombieEnabled=YES")
}

func TestDarwinCloseRaceDoesNotUseFreedObjects(t *testing.T) {
	runNativeScenario(t, "close_race", "NSZombieEnabled=YES")
}

func TestDarwinWindowGeometryUsesPhysicalTopLeft(t *testing.T) {
	runNativeScenario(t, "top_left_position")
}

// A hook that AppKit runs inside a native call closes the window that call is about.
// NSZombieEnabled aborts the process if anything still messages a released object.
func scenarioHookCloses(app *App, _ *slog.Logger) error {
	for _, tc := range []struct {
		name  string
		focus bool // close from the focus hook, otherwise from the resize hook
		op    func(w *Window) error
	}{
		{"size", false, func(w *Window) error { w.SetSize(700, 500); return nil }},
		{"maximize", false, (*Window).Maximize},
		// Without decorations the content of a window is as large as before, and so is the
		// window, as in Tauri. Adding them makes it larger.
		{"decorations", false, func(w *Window) error { return w.SetDecorations(true) }},
		{"fullscreen", false, func(w *Window) error { return w.SetFullscreen(true) }},
		{"show", true, (*Window).Show},
		{"hide", true, (*Window).Hide},
	} {
		label := "victim-" + tc.name
		wc, err := app.CreateWindow(core.WindowOptions{Label: label, Width: 300, Height: 200, Resizable: true, Decorations: boolPtr(tc.name != "fullscreen" && tc.name != "decorations")})
		if err != nil {
			return err
		}
		w := wc.(*Window)
		nsWin, _ := nativeHandles(w)
		objc.DispatchMainSync(func() { objc.Retain(nsWin) }) // to look at it when it is closed
		if tc.name == "show" {
			if err := w.Hide(); err != nil {
				return err
			}
		}
		time.Sleep(200 * time.Millisecond)
		closed := false // main thread only
		closeIt := func(id string) {
			if id == label && !closed {
				closed = true
				_ = w.Close()
			}
		}
		if tc.focus {
			app.SetOnWindowFocusChanged(func(id string, _ bool) { closeIt(id) })
		} else {
			app.SetOnWindowResized(func(id string, _, _ int) { closeIt(id) })
		}
		if err := tc.op(w); err != nil && !errors.Is(err, ErrWindowClosed) {
			return err
		}
		// Maximize and fullscreen follow from the main loop.
		waitFor(3*time.Second, w.isClosed)
		app.SetOnWindowFocusChanged(nil)
		app.SetOnWindowResized(nil)
		if !w.isClosed() {
			// Whether focus is reported depends on who is in front.
			slog.Info("hook_did_not_run", "case", tc.name)
			_ = w.Close()
			continue
		}
		slog.Info("hook_closed", "case", tc.name)
		time.Sleep(time.Second) // an animation that should not go on
		if onMain(func() bool { return objc.SendBool(nsWin, objc.Sel("isVisible")) }) {
			return scenarioErrorf("%s: the closed window is still on screen", tc.name)
		}
		if app.WindowExists(label) {
			return scenarioErrorf("%s: the closed window is still registered", tc.name)
		}
		objc.DispatchMainSync(func() { objc.Release(nsWin) })
	}
	time.Sleep(300 * time.Millisecond)
	objc.DispatchMainSync(func() {})
	return nil
}

// Showing and focusing are separate, as in tao: focusing leaves a hidden window
// hidden and a minimized one minimized.
func scenarioShowFocusSplit(app *App, _ *slog.Logger) error {
	wc, err := app.CreateWindow(core.WindowOptions{Label: "split", Width: 300, Height: 200, Resizable: true})
	if err != nil {
		return err
	}
	w := wc.(*Window)
	if err := errors.Join(w.Hide(), w.Focus()); err != nil {
		return err
	}
	if w.IsVisible() {
		return scenarioErrorf("Focus showed a hidden window")
	}
	if err := w.Show(); err != nil {
		return err
	}
	if !w.IsVisible() {
		return scenarioErrorf("Show did not show the window")
	}
	if err := w.Minimize(); err != nil {
		return err
	}
	if !waitFor(5*time.Second, w.IsMinimized) {
		return scenarioErrorf("window did not minimize")
	}
	if err := w.Focus(); err != nil {
		return err
	}
	time.Sleep(time.Second)
	if !w.IsMinimized() {
		return scenarioErrorf("Focus restored a minimized window")
	}
	// What an application does when it is started a second time.
	if err := errors.Join(w.Show(), w.Unminimize(), w.Focus()); err != nil {
		return err
	}
	if !waitFor(5*time.Second, func() bool { return !w.IsMinimized() && w.IsVisible() }) {
		return scenarioErrorf("Show, Unminimize and Focus did not bring the window back")
	}
	// A click on the Dock icon without visible windows: the first window comes back.
	anchor := app.Windows()[0]
	app.handleReopen(false)
	if !anchor.IsVisible() {
		return scenarioErrorf("reopening did not show the first window")
	}
	return errors.Join(anchor.Hide(), w.Close())
}

// scenarioHookClosesNewWindow closes a window from the first hook it causes. Those of the
// creation wait until the window is registered.
func scenarioHookClosesNewWindow(app *App, _ *slog.Logger) error {
	// The first hook is that of the focus, which only an active application gets. The minimum
	// size causes none: as in Tauri it is set before anyone listens.
	activateForFullscreen(app)
	for _, fullscreen := range []bool{false, true} {
		label := "newborn"
		if fullscreen {
			label = "newborn-fullscreen"
		}
		var closed atomic.Bool
		closeIt := func(id string) {
			if id != label {
				return
			}
			w, ok := app.WindowByLabel(label)
			if !ok {
				slog.Error("hook_before_registration", "case", label)
				return
			}
			closed.Store(true)
			_ = w.Close()
		}
		app.SetOnWindowFocusChanged(func(id string, _ bool) { closeIt(id) })
		app.SetOnWindowResized(func(id string, _, _ int) { closeIt(id) })
		w, err := app.CreateWindow(core.WindowOptions{Label: label, Width: 300, Height: 200, Fullscreen: fullscreen, Decorations: boolPtr(!fullscreen), AlwaysOnTop: true, MinWidth: 400, MinHeight: 300})
		if err != nil && !errors.Is(err, ErrWindowClosed) {
			return err
		}
		waitFor(3*time.Second, closed.Load)
		app.SetOnWindowFocusChanged(nil)
		app.SetOnWindowResized(nil)
		slog.Info("hook_closed_new", "case", label, "closed", closed.Load())
		if !closed.Load() {
			return scenarioErrorf("%s: no hook ran; the case proves nothing", label)
		}
		if w != nil && !w.(*Window).isClosed() || app.WindowExists(label) {
			return scenarioErrorf("%s: the closed window is still there", label)
		}
	}
	time.Sleep(300 * time.Millisecond)
	objc.DispatchMainSync(func() {})
	return nil
}

// scenarioHookClosesInQueuedFullscreen asks an undecorated window for fullscreen. The request
// runs from the main loop, and changes the style mask first, which calls the resize hook that
// closes the window.
func scenarioHookClosesInQueuedFullscreen(app *App, _ *slog.Logger) error {
	activateForFullscreen(app)
	w, nsWin, err := openFullscreenWindow(app, core.WindowOptions{Label: "queued", Width: 500, Height: 400, Resizable: true, Decorations: boolPtr(false), AlwaysOnTop: true})
	if err != nil {
		return err
	}
	watch, err := watchFullscreen(nsWin)
	if err != nil {
		return err
	}
	objc.DispatchMainSync(func() { objc.Retain(nsWin) })
	app.SetOnWindowResized(func(id string, _, _ int) {
		// That the window has a title bar is the work of the queued request.
		if id == "queued" && objc.SendUintptr(nsWin, objc.Sel("styleMask"))&nsWindowStyleMaskTitled != 0 {
			_ = w.Close()
		}
	})
	if err := w.SetFullscreen(true); err != nil {
		return err
	}
	if !waitFor(30*time.Second, w.isClosed) {
		return scenarioErrorf("the hook never closed the window")
	}
	app.SetOnWindowResized(nil)
	time.Sleep(2 * time.Second) // an animation that should not have started
	visible := onMain(func() bool { return objc.SendBool(nsWin, objc.Sel("isVisible")) })
	if watch.started.Load() != 0 || visible || app.WindowExists("queued") {
		return scenarioErrorf("the closed window went on: %d transitions, visible %v", watch.started.Load(), visible)
	}
	objc.DispatchMainSync(func() { objc.Release(nsWin) })
	return nil
}

func TestDarwinHookClosesNewWindow(t *testing.T) {
	t.Log(runNativeScenario(t, "hook_closes_new", "NSZombieEnabled=YES"))
}

func TestDarwinHookClosesWindowInQueuedFullscreen(t *testing.T) {
	runNativeScenario(t, "hook_closes_queued", "NSZombieEnabled=YES")
}

func TestDarwinHookClosesWindow(t *testing.T) {
	// Focus depends on who is in front.
	out := runNativeScenario(t, "hook_closes", "NSZombieEnabled=YES")
	for _, name := range []string{"size", "maximize", "decorations", "fullscreen", "show", "hide"} {
		inside := strings.Contains(out, `hook_closed case=`+name+"\n")
		t.Logf("%s: the hook closed the window: %v", name, inside)
		if !inside && name != "show" && name != "hide" {
			t.Errorf("%s: the hook did not run; the case proves nothing", name)
		}
	}
}

func TestDarwinShowAndFocusAreSeparate(t *testing.T) {
	runNativeScenario(t, "show_focus_split")
}

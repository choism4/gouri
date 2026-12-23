//go:build darwin && !ios

package darwin

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	taomacos "github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
	"github.com/choism4/gouri/pkg/core"
)

// ErrWindowClosed is returned when operating on a closed Window.
var ErrWindowClosed = errors.New("darwin: window is closed")

var (
	_ core.Window               = (*Window)(nil)
	_ core.NativeWindowProvider = (*Window)(nil)
	_ core.WindowReloader       = (*Window)(nil)
)

// Window implements core.Window backed by macOS NSWindow + WKWebView.
type Window struct {
	id         string
	app        *App
	disableIPC bool
	// dragDropEnabled mirrors Tauri's dragDropEnabled: when false the web view
	// keeps WebKit's own drag-and-drop and no tauri://drag-* events are emitted.
	dragDropEnabled      bool
	acceptFirstMouse     bool
	hasIPCResponseScheme bool

	// tao owns the native window, its delegate and its view. It is set once, before
	// anyone else sees the Window, and does nothing after its Close.
	tao *taomacos.Window

	mu       sync.Mutex
	closed   bool
	nsWindow pureobjc.ID // borrowed from tao
	// trafficLightPos is where the application wants the buttons of the title bar.
	trafficLightPos *dpi.Position

	// The web view and what belongs to it: made by createWebViewOnMain, released by
	// closeWebViewOnMain. Nobody may use them once closed is set.
	contentView     pureobjc.ID
	webView         pureobjc.ID
	ucc             pureobjc.ID
	msgHandler      pureobjc.ID
	navDelegate     pureobjc.ID
	uiDelegate      pureobjc.ID
	bgActivityToken pureobjc.ID
	lastNavURL      string

	jsCloseListener  atomic.Bool
	destroyedEmitted atomic.Bool

	// Main thread only.
	creating           bool // createWindowOnMain is not done yet
	holdEvents         bool
	heldEvents         []taomacos.EventWrapper
	liveResizeObserver pureobjc.ID
}

// ID returns the window label/identifier.
func (w *Window) ID() string {
	return w.id
}

// NativeHandle returns the container NSView* pointer as uintptr (0 if closed).
func (w *Window) NativeHandle() uintptr {
	return w.NSView()
}

// NSView returns the container NSView* pointer as uintptr (0 if closed).
func (w *Window) NSView() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	return uintptr(w.contentView)
}

// NSWindow returns the native NSWindow* pointer as uintptr (0 if closed).
func (w *Window) NSWindow() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	return uintptr(w.nsWindow)
}

// liveHandlesOnMain returns the window's native handles if the window is still
// open. It must be called on the main thread: closing a window releases the handles
// in a later turn of the main queue (teardownOnMain), so a handle read here
// stays valid until the calling main-thread closure returns, even if a hook that
// AppKit runs inside one of its calls closes the window. Such a window must not be
// ordered in again, so check isClosed before a call that would do that.
func (w *Window) liveHandlesOnMain() (nsWin, webView pureobjc.ID, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.nsWindow == 0 {
		return 0, 0, false
	}
	return w.nsWindow, w.webView, true
}

func (w *Window) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed || w.nsWindow == 0
}

// onMainSync runs fn on the main thread with the live native handles and waits for
// it. Handles are read on the main thread, never captured on the calling goroutine,
// because a concurrent Close can release them between the read and the dispatch.
func (w *Window) onMainSync(fn func(nsWin, webView pureobjc.ID)) error {
	if w.isClosed() {
		return ErrWindowClosed
	}
	err := ErrWindowClosed
	objc.DispatchMainSync(func() {
		nsWin, wv, ok := w.liveHandlesOnMain()
		if !ok {
			return
		}
		err = nil
		withRetained(nsWin, wv, fn)
	})
	return err
}

// onMainAsync is the fire-and-forget variant of onMainSync. It returns
// ErrWindowClosed if the window was already closed when called; a close that races
// with the queued closure makes the closure a no-op.
func (w *Window) onMainAsync(fn func(nsWin, webView pureobjc.ID)) error {
	if w.isClosed() {
		return ErrWindowClosed
	}
	w.runOnMain(func() { w.withLiveHandlesOnMain(fn) })
	return nil
}

// onMainNextTurn is onMainAsync, except that fn never runs before it returns.
func (w *Window) onMainNextTurn(fn func(nsWin, webView pureobjc.ID)) error {
	if w.isClosed() {
		return ErrWindowClosed
	}
	objc.DispatchMainAsync(func() { w.withLiveHandlesOnMain(fn) })
	return nil
}

// withLiveHandlesOnMain runs fn with retained handles, or not at all if the window is
// closed by now.
func (w *Window) withLiveHandlesOnMain(fn func(nsWin, webView pureobjc.ID)) {
	if nsWin, wv, ok := w.liveHandlesOnMain(); ok {
		withRetained(nsWin, wv, fn)
	}
}

// withRetained keeps the handles alive while fn runs. A native call in fn may run a
// nested event loop, which also drains the main queue and with it a deferred release.
func withRetained(nsWin, wv pureobjc.ID, fn func(nsWin, webView pureobjc.ID)) {
	objc.Retain(nsWin)
	objc.Retain(wv)
	defer objc.Release(nsWin)
	defer objc.Release(wv)
	fn(nsWin, wv)
}

// SetTitle updates the native NSWindow title on the main thread.
func (w *Window) SetTitle(title string) {
	_ = w.onMainAsync(func(_, _ pureobjc.ID) { w.tao.SetTitle(title) })
}

// SetSize resizes the content area to width x height physical pixels.
func (w *Window) SetSize(width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	size := dpi.PhysicalSize{Width: uint32(width), Height: uint32(height)}
	_ = w.onMainAsync(func(_, _ pureobjc.ID) { w.tao.SetInnerSize(size) })
}

// Show makes the native NSWindow visible in front of the application's other windows.
// It does not activate the application; Focus does.
func (w *Window) Show() error {
	return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetVisible(true) })
}

// Focus makes the native NSWindow key, orders it to front, and activates the
// application. It does nothing while the window is hidden or minimized: call Show and
// Unminimize first.
func (w *Window) Focus() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		if w.app != nil && w.app.smokeTest { // without taking the keyboard from others
			if objc.SendBool(nsWin, objc.Sel("isVisible")) && !w.tao.IsMinimized() {
				w.tao.SetVisible(true)
			}
			return
		}
		w.tao.SetFocus()
	})
}

// Hide removes the native NSWindow from the screen window list on the main thread.
func (w *Window) Hide() error {
	return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetVisible(false) })
}

// query runs fn on the main thread and returns what it does, or the zero value if the
// window is closed.
func query[T any](w *Window, fn func() T) (v T) {
	_ = w.onMainSync(func(_, _ pureobjc.ID) { v = fn() })
	return v
}

// IsVisible reports whether the native NSWindow is currently visible on screen.
func (w *Window) IsVisible() bool { return query(w, w.tao.IsVisible) }

// SetPosition moves the window so its outer top-left corner is at (x, y) physical
// pixels, measured from the top-left corner of the primary screen.
func (w *Window) SetPosition(x, y int) error {
	return w.onMainSync(func(_, _ pureobjc.ID) {
		w.tao.SetOuterPosition(dpi.PhysicalPosition{X: int32(x), Y: int32(y)})
	})
}

// StartDragging initiates a native macOS window drag using the current AppKit NSEvent.
func (w *Window) StartDragging() error {
	return w.onMainSync(func(_, _ pureobjc.ID) {
		if err := w.tao.DragWindow(); err != nil {
			w.app.Logger().Warn("window_drag_failed", "window", w.id, "error", err.Error())
		}
	})
}

// ToggleMaximize toggles the native NSWindow zoomed/maximized state on the main thread.
func (w *Window) ToggleMaximize() error {
	return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetMaximized(!w.tao.IsMaximized()) })
}

// Minimize miniaturizes the native NSWindow on the main thread.
func (w *Window) Minimize() error {
	return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetMinimized(true) })
}

// Unminimize deminiaturizes the native NSWindow on the main thread.
func (w *Window) Unminimize() error {
	return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetMinimized(false) })
}

// Maximize maximizes the native NSWindow if it is not already. The window follows from the
// main loop.
func (w *Window) Maximize() error {
	return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetMaximized(true) })
}

// Unmaximize gives the native NSWindow its old size back if it is maximized.
func (w *Window) Unmaximize() error {
	return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetMaximized(false) })
}

// IsMaximized reports whether the native NSWindow is currently zoomed/maximized.
func (w *Window) IsMaximized() bool { return query(w, w.tao.IsMaximized) }

// IsMinimized reports whether the native NSWindow is currently miniaturized.
func (w *Window) IsMinimized() bool { return query(w, w.tao.IsMinimized) }

// IsFullscreen reports whether the window is in full screen mode or on its way there.
func (w *Window) IsFullscreen() bool {
	return query(w, func() bool { return w.tao.Fullscreen() != nil })
}

// SetFullscreen enters or exits macOS full screen mode if the current state differs. The
// window follows from the main loop.
func (w *Window) SetFullscreen(fullscreen bool) error {
	var target *tao.Fullscreen
	if fullscreen {
		target = &tao.Fullscreen{}
	}
	var err error
	if closed := w.onMainSync(func(_, _ pureobjc.ID) { err = w.tao.SetFullscreen(target) }); closed != nil {
		return closed
	}
	if errors.Is(err, taomacos.ErrWindowClosed) { // by a hook, inside
		return ErrWindowClosed
	}
	return err
}

// IsFocused reports whether the native NSWindow is currently the key window.
func (w *Window) IsFocused() bool { return query(w, w.tao.IsFocused) }

// InnerSize returns the size of the web view in physical pixels.
func (w *Window) InnerSize() (int, int) {
	var size dpi.PhysicalSize
	_ = w.onMainSync(func(_, webView pureobjc.ID) { size = w.webViewSizeOnMain(webView) })
	return int(size.Width), int(size.Height)
}

// OuterSize returns the window frame size in physical pixels.
func (w *Window) OuterSize() (int, int) {
	size := query(w, w.tao.OuterSize)
	return int(size.Width), int(size.Height)
}

func (w *Window) position(get func() (dpi.PhysicalPosition, error)) (int, int) {
	pos := query(w, func() dpi.PhysicalPosition { p, _ := get(); return p })
	return int(pos.X), int(pos.Y)
}

// InnerPosition returns the top-left corner of the content area in physical
// pixels, measured from the top-left corner of the primary screen.
func (w *Window) InnerPosition() (int, int) { return w.position(w.tao.InnerPosition) }

// OuterPosition returns the top-left corner of the window frame in physical
// pixels, measured from the top-left corner of the primary screen.
func (w *Window) OuterPosition() (int, int) { return w.position(w.tao.OuterPosition) }

// ScaleFactor returns the display backing scale factor for the native NSWindow.
func (w *Window) ScaleFactor() float64 {
	if scale := query(w, w.tao.ScaleFactor); scale > 0 {
		return scale
	}
	return 1.0
}

// Center centers the native NSWindow on its screen.
func (w *Window) Center() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("center"))
	})
}

// SetResizable enables or disables user resizing of the native NSWindow.
// In fullscreen the change is applied when fullscreen ends.
func (w *Window) SetResizable(resizable bool) error {
	return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetResizable(resizable) })
}

// SetTheme sets the appearance to dark ("dark"), light ("light"), or system default ("").
// As in Tauri it is that of the whole application, and setting it causes no
// tauri://theme-changed.
func (w *Window) SetTheme(theme string) error {
	return w.onMainSync(func(_, _ pureobjc.ID) {
		w.tao.SetTheme(taoTheme(theme))
		w.reapplyTrafficLightsOnMain()
	})
}

// SetBackgroundColor sets the NSWindow native backdrop color using normalized
// sRGB RGBA channels in [0, 1] on the main thread.
func (w *Window) SetBackgroundColor(r, g, b, a float64) error {
	rgba, err := normalizeRGBAFloat(r, g, b, a)
	if err != nil {
		return err
	}
	channel := func(v float64) uint8 { return uint8(math.Round(v * 255)) }
	color := tao.RGBA{R: channel(rgba[0]), G: channel(rgba[1]), B: channel(rgba[2]), A: channel(rgba[3])}
	return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetBackgroundColor(&color) })
}

// SetMinSize sets the minimum content area size in physical pixels.
// Passing 0, 0 removes any minimum size constraint.
func (w *Window) SetMinSize(width, height int) error {
	if width < 0 || height < 0 {
		return fmt.Errorf("darwin: min size must be non-negative (%d, %d)", width, height)
	}
	var size dpi.Size
	if width > 0 || height > 0 {
		size = dpi.PhysicalSize{Width: uint32(width), Height: uint32(height)}
	}
	return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetMinInnerSize(size) })
}

// SetAlwaysOnTop sets whether the native NSWindow floats above standard windows. As in
// Tauri, entering fullscreen ends it.
func (w *Window) SetAlwaysOnTop(alwaysOnTop bool) error {
	return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetAlwaysOnTop(alwaysOnTop) })
}

// SetDecorations enables or disables native macOS title bar chrome on the NSWindow.
// In fullscreen the change is applied when fullscreen ends.
func (w *Window) SetDecorations(decorations bool) error {
	return w.onMainSync(func(_, _ pureobjc.ID) {
		w.tao.SetDecorations(decorations)
		w.reapplyTrafficLightsOnMain()
	})
}

// SetTitleBarStyle configures the macOS title bar appearance ("visible",
// "transparent", or "overlay").
func (w *Window) SetTitleBarStyle(style string) error {
	transparent, fullsize, ok := titleBarStyle(style)
	if !ok {
		return fmt.Errorf("darwin: invalid titleBarStyle %q (want \"visible\", \"transparent\", or \"overlay\")", style)
	}
	return w.onMainSync(func(_, _ pureobjc.ID) {
		w.tao.SetTitlebarTransparent(transparent)
		w.tao.SetFullsizeContentView(fullsize)
		w.reapplyTrafficLightsOnMain()
	})
}

// SetTrafficLightPosition positions the standard macOS window buttons (close,
// miniaturize, zoom) at custom titlebar coordinates (x, y from top-left).
func (w *Window) SetTrafficLightPosition(x, y float64) error {
	var pos dpi.Position = dpi.LogicalPosition{X: x, Y: y}
	return w.onMainSync(func(_, _ pureobjc.ID) {
		w.mu.Lock()
		w.trafficLightPos = &pos
		w.mu.Unlock()
		w.reapplyTrafficLightsOnMain()
	})
}

func (w *Window) emitEvent(event string, payload any) {
	if w == nil {
		return
	}
	js, err := buildEmitJS(event, payload)
	if err != nil {
		return
	}
	_ = w.Eval(js)
}

func (w *Window) emitDestroyed() {
	if w == nil || !w.destroyedEmitted.CompareAndSwap(false, true) {
		return
	}
	if w.app != nil {
		if cb := w.app.getOnWindowDestroyed(); cb != nil {
			callVoidCallbackSafe(w.app.Logger(), "on_window_destroyed_panic", func() {
				cb(w.id)
			})
		}
		_ = w.app.Emit("tauri://destroyed", map[string]any{"label": w.id})
	}
}

// closeRequested runs the close-requested flow shared by the native close
// button and App.CloseWindow (Tauri on_close_requested): the Go
// OnWindowCloseRequested hook may block the close, tauri://close-requested is
// emitted, and an active JS onCloseRequested listener takes over (it calls
// destroy unless preventDefault was used). It reports whether the window may
// close now.
func (w *Window) closeRequested() bool {
	if w.app != nil {
		if cb := w.app.getOnWindowCloseRequested(); cb != nil {
			allow := callBoolCallbackSafe(w.app.Logger(), "on_window_close_requested_panic", true, func() bool {
				return cb(w.id)
			})
			if !allow {
				w.emitEvent("tauri://close-requested", map[string]any{"blocked": true})
				return false
			}
		}
	}
	w.emitEvent("tauri://close-requested", nil)
	return !w.jsCloseListener.Load()
}

// Close closes the window and releases what belongs to it.
func (w *Window) Close() error {
	w.close(w.runOnMain)
	return nil
}

// close marks the window closed, takes it from the app and has run call the rest on the main
// thread.
func (w *Window) close(run func(func())) {
	if w.markedClosed() {
		return
	}
	w.emitDestroyed()
	if w.app != nil && w.app.directInflight != nil {
		w.app.directInflight.CancelWindow(w.id)
	}
	w.mu.Lock()
	if w.closed { // by the hook
		w.mu.Unlock()
		return
	}
	w.closed = true
	w.mu.Unlock()

	remaining := w.app.removeWindow(w)
	run(w.teardownOnMain)
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
}

func (w *Window) markedClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

// abortOnMain ends a window that could not be finished. The application never had it.
func (w *Window) abortOnMain() {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
	w.creating = false
	w.teardownOnMain()
}

// teardownOnMain closes the native window and lets go of everything. It runs once.
func (w *Window) teardownOnMain() {
	w.mu.Lock()
	nsWin := w.nsWindow
	w.nsWindow = 0
	w.mu.Unlock()
	if nsWin == 0 {
		return
	}
	// A hook can close the window from inside a native call that AppKit or a caller further
	// up this stack is making with it, so it stays until that has returned.
	objc.Retain(nsWin)
	delete(taoEvents.windows, nsWin)
	closeEvents(w.heldEvents)
	w.heldEvents = nil
	w.unwatchLiveResizeOnMain()
	w.tao.Close()
	if !w.creating { // else createWindowOnMain does it, when createWebViewOnMain is done
		w.closeWebViewOnMain()
	}
	objc.DispatchMainAsync(func() { objc.Release(nsWin) })
}

func (w *Window) runOnMain(fn func()) {
	if objc.IsMainThread() {
		objc.AutoreleasePool(fn)
		return
	}
	objc.DispatchMainAsync(fn)
}

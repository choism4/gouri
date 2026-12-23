//go:build darwin && !ios

package darwin

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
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
	transparent          bool

	mu               sync.Mutex
	closed           bool
	nsWindow         pureobjc.ID
	contentView      pureobjc.ID
	webView          pureobjc.ID
	ucc              pureobjc.ID
	msgHandler       pureobjc.ID
	winDelegate      pureobjc.ID
	navDelegate      pureobjc.ID
	uiDelegate       pureobjc.ID
	bgActivityToken  pureobjc.ID
	lastNavURL       string
	trafficLightPos  *objc.NSPoint
	hasCustomBG      bool
	bgColor          [4]float64
	jsCloseListener  atomic.Bool
	destroyedEmitted atomic.Bool
	lastTheme        string // guarded by mu; last theme reported via tauri://theme-changed
	// notMaximizable mirrors tao's maximizable ivar for windows without a zoom
	// button (undecorated). Guarded by mu.
	notMaximizable bool

	// Fullscreen state, guarded by mu and only changed on the main thread
	// (mirrors tao's in_fullscreen_transition / target_fullscreen / saved_style).
	// fsSavedMask and fsSavedLevel hold the style mask and level to apply when
	// fullscreen ends. They are the desired state, not a snapshot: SetResizable,
	// SetDecorations and SetAlwaysOnTop update them while the window is
	// fullscreen or animating, as tao defers resizable/decorations changes.
	fsTransition bool
	fsTarget     *bool
	fsSavedMask  uintptr
	fsHasSaved   bool
	fsSavedLevel uintptr
	fsLevelSaved bool
	// fsSettled counts finished fullscreen transitions (entered, exited or failed).
	fsSettled atomic.Uint64
}

// fullscreenDeferLocked reports whether style mask and level changes must wait
// until fullscreen ends: the window is fullscreen, animating, or carries state
// to restore. Caller holds w.mu.
func (w *Window) fullscreenDeferLocked(mask uintptr) bool {
	return mask&nsWindowStyleMaskFullScreen != 0 || w.fsTransition || w.fsHasSaved || w.fsLevelSaved
}

// deferMaskChangeLocked records set/clear bits in the mask restored when
// fullscreen ends. Caller holds w.mu.
func (w *Window) deferMaskChangeLocked(mask, set, clear uintptr) {
	saved := mask &^ nsWindowStyleMaskFullScreen
	if w.fsHasSaved {
		saved = w.fsSavedMask
	}
	w.fsSavedMask = (saved | set) &^ clear
	w.fsHasSaved = true
}

// noteEffectiveAppearanceOnMain emits tauri://theme-changed when the web view's
// effective appearance switches between light and dark.
func (w *Window) noteEffectiveAppearanceOnMain(view pureobjc.ID) {
	theme := appearanceThemeOnMain(view)
	w.mu.Lock()
	if w.closed || theme == w.lastTheme {
		w.mu.Unlock()
		return
	}
	w.lastTheme = theme
	w.mu.Unlock()
	w.emitEvent("tauri://theme-changed", theme)
}

func (w *Window) hasUIDelegate() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	has := w.uiDelegate != 0
	w.mu.Unlock()
	return has
}

func (w *Window) setLastNavURL(rawURL string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.lastNavURL = rawURL
	w.mu.Unlock()
}

func (w *Window) getLastNavURL() string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	u := w.lastNavURL
	w.mu.Unlock()
	return u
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

// WKWebView returns the native WKWebView* pointer as uintptr (0 if closed).
func (w *Window) WKWebView() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	return uintptr(w.webView)
}

// AttachChildView attaches childNSView to the window's container NSView positioned
// below (core.NativeZOrderBelow) or above (core.NativeZOrderAbove) the WKWebView.
func (w *Window) AttachChildView(childNSView uintptr, zOrder core.NativeZOrder) error {
	if childNSView == 0 {
		return errors.New("darwin: child NSView handle must not be zero")
	}
	return w.onMainSync(func(_, wv pureobjc.ID) {
		w.mu.Lock()
		cv := w.contentView
		w.mu.Unlock()
		if cv == 0 || wv == 0 {
			return
		}
		// Ensure layer-backed compositing so CALayer sublayer order mirrors NSView
		// subview order when hosting native child surfaces below or above WKWebView.
		cv.Send(objc.Sel("setWantsLayer:"), true)
		child := pureobjc.ID(childNSView)
		pos := uintptr(1) // NSWindowAbove
		if zOrder == core.NativeZOrderBelow {
			pos = ^uintptr(0) // NSWindowBelow (-1)
		}
		cv.Send(objc.Sel("addSubview:positioned:relativeTo:"), child, pos, wv)
	})
}

// DetachChildView removes childNSView from its superview on the main thread.
func (w *Window) DetachChildView(childNSView uintptr) error {
	if childNSView == 0 {
		return errors.New("darwin: child NSView handle must not be zero")
	}
	return w.onMainSync(func(_, _ pureobjc.ID) {
		pureobjc.ID(childNSView).Send(objc.Sel("removeFromSuperview"))
	})
}

// Reload reloads the active document in the WKWebView.
func (w *Window) Reload() error {
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		wv.Send(objc.Sel("reload"))
	})
}

// liveHandlesOnMain returns the window's native handles if the window is still
// open. It must be called on the main thread: closing a window releases the handles
// in a later turn of the main queue (cleanupWindowObjects), so a handle read here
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
	_ = w.onMainAsync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("setTitle:"), objc.NSString(title))
		// AppKit resets standard window buttons after title updates (tao set_title).
		w.reapplyTrafficLightPositionOnMain()
	})
}

// SetSize resizes the content area to width x height physical pixels, converted
// with the window's current backing scale factor (tao set_inner_size).
func (w *Window) SetSize(width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	_ = w.onMainAsync(func(nsWin, _ pureobjc.ID) {
		scale := windowScaleOnMain(nsWin)
		nsWin.Send(objc.Sel("setContentSize:"), objc.NSMakeSize(float64(width)/scale, float64(height)/scale))
	})
}

// Show makes the native NSWindow visible in front of the application's other windows.
// Like tao's set_visible it does not activate the application; Focus does.
func (w *Window) Show() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("makeKeyAndOrderFront:"), pureobjc.ID(0))
		w.reapplyTrafficLightPositionOnMain()
	})
}

// Focus makes the native NSWindow key, orders it to front, and activates the
// application. Like tao's set_focus it does nothing while the window is hidden or
// minimized: call Show and Unminimize first.
func (w *Window) Focus() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		if objc.SendBool(nsWin, objc.Sel("isMiniaturized")) || !objc.SendBool(nsWin, objc.Sel("isVisible")) {
			return
		}
		nsWin.Send(objc.Sel("makeKeyAndOrderFront:"), pureobjc.ID(0))
		w.reapplyTrafficLightPositionOnMain()
		if w.app != nil && !w.app.smokeTest {
			nsApp := w.app.nsApp
			if nsApp == 0 {
				nsApp = sharedApplication()
			}
			if nsApp != 0 {
				nsApp.Send(objc.Sel("activateIgnoringOtherApps:"), true)
			}
		}
	})
}

// Hide removes the native NSWindow from the screen window list on the main thread.
func (w *Window) Hide() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("orderOut:"), pureobjc.ID(0))
	})
}

// IsVisible reports whether the native NSWindow is currently visible on screen.
func (w *Window) IsVisible() bool {
	var visible bool
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		visible = objc.SendBool(nsWin, objc.Sel("isVisible"))
	})
	return visible
}

// SetPosition moves the window so its outer top-left corner is at (x, y) physical
// pixels, measured from the top-left corner of the primary screen and converted
// with the window's current scale factor (tao set_outer_position).
func (w *Window) SetPosition(x, y int) error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		scale := windowScaleOnMain(nsWin)
		lx, ly := float64(x)/scale, float64(y)/scale
		topY := ly
		if h, ok := primaryScreenHeightOnMain(); ok {
			topY = h - ly
		}
		nsWin.Send(objc.Sel("setFrameTopLeftPoint:"), objc.NSMakePoint(lx, topY))
	})
}

// StartDragging initiates a native macOS window drag using the current AppKit NSEvent.
func (w *Window) StartDragging() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsApp := sharedApplication()
		if nsApp == 0 {
			return
		}
		event := nsApp.Send(objc.Sel("currentEvent"))
		if event != 0 {
			nsWin.Send(objc.Sel("performWindowDragWithEvent:"), event)
		}
	})
}

// ToggleMaximize toggles the native NSWindow zoomed/maximized state on the main thread.
func (w *Window) ToggleMaximize() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("zoom:"), pureobjc.ID(0))
	})
}

// Minimize miniaturizes the native NSWindow on the main thread.
func (w *Window) Minimize() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("miniaturize:"), pureobjc.ID(0))
	})
}

// Unminimize deminiaturizes the native NSWindow on the main thread.
func (w *Window) Unminimize() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("deminiaturize:"), pureobjc.ID(0))
		w.reapplyTrafficLightPositionOnMain()
	})
}

// Maximize zooms/maximizes the native NSWindow if it is not already zoomed.
func (w *Window) Maximize() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		if !objc.SendBool(nsWin, objc.Sel("isZoomed")) {
			nsWin.Send(objc.Sel("zoom:"), pureobjc.ID(0))
		}
	})
}

// Unmaximize un-zooms the native NSWindow if it is currently zoomed.
func (w *Window) Unmaximize() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		if objc.SendBool(nsWin, objc.Sel("isZoomed")) {
			nsWin.Send(objc.Sel("zoom:"), pureobjc.ID(0))
		}
	})
}

// IsMaximized reports whether the native NSWindow is currently zoomed/maximized.
func (w *Window) IsMaximized() bool {
	var zoomed bool
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		zoomed = objc.SendBool(nsWin, objc.Sel("isZoomed"))
	})
	return zoomed
}

// IsMinimized reports whether the native NSWindow is currently miniaturized.
func (w *Window) IsMinimized() bool {
	var minimized bool
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		minimized = objc.SendBool(nsWin, objc.Sel("isMiniaturized"))
	})
	return minimized
}

// IsFullscreen reports whether the native NSWindow is currently in macOS full screen mode.
func (w *Window) IsFullscreen() bool {
	var fs bool
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		fs = (mask & nsWindowStyleMaskFullScreen) != 0
	})
	return fs
}

// SetFullscreen enters or exits macOS full screen mode if the current state differs.
func (w *Window) SetFullscreen(fullscreen bool) error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		w.setFullscreenOnMain(nsWin, fullscreen)
	})
}

// IsFocused reports whether the native NSWindow is currently the key window.
func (w *Window) IsFocused() bool {
	var focused bool
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		focused = objc.SendBool(nsWin, objc.Sel("isKeyWindow"))
	})
	return focused
}

// InnerSize returns the content area size in physical pixels (tao inner_size).
func (w *Window) InnerSize() (int, int) {
	var width, height int
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		width, height = windowContentSizeOnMain(nsWin)
	})
	return width, height
}

// OuterSize returns the window frame size in physical pixels (tao outer_size).
func (w *Window) OuterSize() (int, int) {
	var width, height int
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		frame := objc.SendRect(nsWin, objc.Sel("frame"))
		scale := windowScaleOnMain(nsWin)
		width = toPhysical(frame.Size.Width, scale)
		height = toPhysical(frame.Size.Height, scale)
	})
	return width, height
}

// InnerPosition returns the top-left corner of the content area in physical
// pixels, measured from the top-left corner of the primary screen.
func (w *Window) InnerPosition() (int, int) {
	var x, y int
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		x, y = windowInnerPositionOnMain(nsWin)
	})
	return x, y
}

// OuterPosition returns the top-left corner of the window frame in physical
// pixels, measured from the top-left corner of the primary screen.
func (w *Window) OuterPosition() (int, int) {
	var x, y int
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		x, y = windowOuterPositionOnMain(nsWin)
	})
	return x, y
}

// ScaleFactor returns the display backing scale factor for the native NSWindow.
func (w *Window) ScaleFactor() float64 {
	var scale float64
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		scale = objc.SendFloat64(nsWin, objc.Sel("backingScaleFactor"))
	})
	if scale <= 0 {
		return 1.0
	}
	return scale
}

// Center centers the native NSWindow on its screen.
func (w *Window) Center() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("center"))
	})
}

// SetResizable enables or disables user resizing of the native NSWindow.
// In fullscreen the change is applied when fullscreen ends (as tao does).
func (w *Window) SetResizable(resizable bool) error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		w.mu.Lock()
		if w.fullscreenDeferLocked(mask) {
			if resizable {
				w.deferMaskChangeLocked(mask, nsWindowStyleMaskResizable, 0)
			} else {
				w.deferMaskChangeLocked(mask, 0, nsWindowStyleMaskResizable)
			}
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		if resizable {
			mask |= nsWindowStyleMaskResizable
		} else {
			mask &^= nsWindowStyleMaskResizable
		}
		nsWin.Send(objc.Sel("setStyleMask:"), mask)
	})
}

// SetTheme sets the NSWindow appearance to dark ("dark"), light ("light"), or system default ("").
func (w *Window) SetTheme(theme string) error {
	normalized := strings.ToLower(strings.TrimSpace(theme))
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		setWindowThemeOnMain(nsWin, normalized)
		w.mu.Lock()
		hasCustomBG := w.hasCustomBG
		bg := w.bgColor
		transparent := w.transparent
		w.mu.Unlock()
		if hasCustomBG {
			applyNSBackgroundColorOnMain(nsWin, bg[0], bg[1], bg[2], bg[3], transparent)
		}
		w.reapplyTrafficLightPositionOnMain()
	})
}

// SetBackgroundColor sets the NSWindow native backdrop color using normalized
// sRGB RGBA channels in [0, 1] on the main thread.
func (w *Window) SetBackgroundColor(r, g, b, a float64) error {
	rgba, err := normalizeRGBAFloat(r, g, b, a)
	if err != nil {
		return err
	}
	w.mu.Lock()
	if w.closed || w.nsWindow == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.hasCustomBG = true
	w.bgColor = rgba
	transparent := w.transparent
	w.mu.Unlock()

	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		applyNSBackgroundColorOnMain(nsWin, rgba[0], rgba[1], rgba[2], rgba[3], transparent)
	})
}

// SetMinSize sets the minimum content area size in physical pixels, converted with
// the window's current scale factor (tao set_min_inner_size).
// Passing 0, 0 removes any minimum size constraint.
func (w *Window) SetMinSize(width, height int) error {
	if width < 0 || height < 0 {
		return fmt.Errorf("darwin: min size must be non-negative (%d, %d)", width, height)
	}
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		scale := windowScaleOnMain(nsWin)
		nsWin.Send(objc.Sel("setContentMinSize:"), objc.NSMakeSize(float64(width)/scale, float64(height)/scale))
	})
}

// SetAlwaysOnTop sets whether the native NSWindow floats above standard windows.
// A floating level blocks fullscreen, so while the window is fullscreen the
// level is applied when fullscreen ends.
func (w *Window) SetAlwaysOnTop(alwaysOnTop bool) error {
	level := nsNormalWindowLevel
	if alwaysOnTop {
		level = nsFloatingWindowLevel
	}
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		w.mu.Lock()
		if w.fullscreenDeferLocked(mask) {
			w.fsSavedLevel, w.fsLevelSaved = level, true
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		nsWin.Send(objc.Sel("setLevel:"), level)
	})
}

// SetDecorations enables or disables native macOS title bar chrome on the NSWindow.
// In fullscreen the change is applied when fullscreen ends (as tao does).
func (w *Window) SetDecorations(decorations bool) error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		w.mu.Lock()
		if w.fullscreenDeferLocked(mask) {
			if decorations {
				w.deferMaskChangeLocked(mask, nsWindowStyleMaskTitled, 0)
			} else {
				w.deferMaskChangeLocked(mask, 0, nsWindowStyleMaskTitled)
			}
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		if decorations {
			mask |= nsWindowStyleMaskTitled
		} else {
			mask &^= nsWindowStyleMaskTitled
		}
		nsWin.Send(objc.Sel("setStyleMask:"), mask)
		w.reapplyTrafficLightPositionOnMain()
	})
}

// SetTitleBarStyle configures the macOS title bar appearance ("visible",
// "transparent", or "overlay") and preserves any configured traffic light inset.
func (w *Window) SetTitleBarStyle(style string) error {
	normalized := strings.ToLower(strings.TrimSpace(style))
	switch normalized {
	case "", "visible", "transparent", "overlay":
	default:
		return fmt.Errorf("darwin: invalid titleBarStyle %q (want \"visible\", \"transparent\", or \"overlay\")", style)
	}
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		overlay := normalized == "overlay"
		transparentBar := overlay || normalized == "transparent"
		w.mu.Lock()
		deferred := w.fullscreenDeferLocked(mask)
		if deferred {
			if overlay {
				w.deferMaskChangeLocked(mask, nsWindowStyleMaskFullSizeContentView, 0)
			} else {
				w.deferMaskChangeLocked(mask, 0, nsWindowStyleMaskFullSizeContentView)
			}
		}
		w.mu.Unlock()
		if !deferred {
			if overlay {
				mask |= nsWindowStyleMaskFullSizeContentView
			} else {
				mask &^= nsWindowStyleMaskFullSizeContentView
			}
			nsWin.Send(objc.Sel("setStyleMask:"), mask)
		}
		nsWin.Send(objc.Sel("setTitlebarAppearsTransparent:"), transparentBar)
		w.reapplyTrafficLightPositionOnMain()
	})
}

// SetTrafficLightPosition positions the standard macOS window buttons (close,
// miniaturize, zoom) at custom titlebar coordinates (x, y from top-left).
func (w *Window) SetTrafficLightPosition(x, y float64) error {
	pos := objc.NSMakePoint(x, y)
	w.mu.Lock()
	if w.closed || w.nsWindow == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.trafficLightPos = &pos
	w.mu.Unlock()

	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		applyTrafficLightPositionOnMain(nsWin, pos)
	})
}

// SetZoom sets the WKWebView page zoom scale factor (macOS 11+ setPageZoom:).
func (w *Window) SetZoom(factor float64) error {
	if factor <= 0 || math.IsNaN(factor) || math.IsInf(factor, 0) {
		return fmt.Errorf("darwin: zoom factor must be positive and finite (got %v)", factor)
	}
	return w.onMainSync(func(_, wv pureobjc.ID) {
		sel := objc.Sel("setPageZoom:")
		if wv != 0 && objc.RespondsToSelector(wv, sel) {
			objc.SendVoidWithFloat64(wv, sel, factor)
		}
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

// Eval evaluates JavaScript inside the window's WKWebView on the main thread.
func (w *Window) Eval(js string) error {
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		wv.Send(objc.Sel("evaluateJavaScript:completionHandler:"), objc.NSString(js), pureobjc.ID(0))
	})
}

// LoadURL navigates the WKWebView to rawURL (supports http://, https://, gouri://, about:, file://).
func (w *Window) LoadURL(rawURL string) error {
	if rawURL == "" {
		return errors.New("loadURL: empty URL")
	}
	if _, err := url.Parse(rawURL); err != nil {
		return fmt.Errorf("loadURL: parse %q: %w", rawURL, err)
	}
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		nsURL := objc.NSURL(rawURL)
		if nsURL == 0 {
			w.app.logger.Error("load_url_invalid", "window", w.id, "url", rawURL)
			return
		}
		req := pureobjc.ID(objc.Class("NSURLRequest")).Send(objc.Sel("requestWithURL:"), nsURL)
		wv.Send(objc.Sel("loadRequest:"), req)
	})
}

// LoadHTML loads an inline HTML string into the WKWebView with an optional baseURL.
func (w *Window) LoadHTML(html, baseURL string) error {
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		var baseNS pureobjc.ID
		if baseURL != "" {
			baseNS = objc.NSURL(baseURL)
		}
		wv.Send(objc.Sel("loadHTMLString:baseURL:"), objc.NSString(html), baseNS)
	})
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

// Close removes the WKScriptMessageHandler, closes the NSWindow, and releases Objective-C resources.
func (w *Window) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.mu.Unlock()

	w.emitDestroyed()
	if w.app != nil && w.app.directInflight != nil {
		w.app.directInflight.CancelWindow(w.id)
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	nsWin := w.nsWindow
	cv := w.contentView
	wv := w.webView
	ucc := w.ucc
	mh := w.msgHandler
	del := w.winDelegate
	navDel := w.navDelegate
	uiDel := w.uiDelegate
	bgAct := w.bgActivityToken
	w.nsWindow = 0
	w.contentView = 0
	w.webView = 0
	w.ucc = 0
	w.msgHandler = 0
	w.winDelegate = 0
	w.navDelegate = 0
	w.uiDelegate = 0
	w.bgActivityToken = 0
	w.mu.Unlock()

	remaining := w.app.removeWindow(w)

	w.runOnMain(func() {
		cleanupWindowObjects(nsWin, cv, wv, ucc, mh, del, navDel, uiDel, bgAct, true)
	})
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
	return nil
}

func (w *Window) cleanupFromDelegate() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()

	w.emitDestroyed()
	if w.app != nil && w.app.directInflight != nil {
		w.app.directInflight.CancelWindow(w.id)
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	nsWin := w.nsWindow
	cv := w.contentView
	wv := w.webView
	ucc := w.ucc
	mh := w.msgHandler
	del := w.winDelegate
	navDel := w.navDelegate
	uiDel := w.uiDelegate
	bgAct := w.bgActivityToken
	w.nsWindow = 0
	w.contentView = 0
	w.webView = 0
	w.ucc = 0
	w.msgHandler = 0
	w.winDelegate = 0
	w.navDelegate = 0
	w.uiDelegate = 0
	w.bgActivityToken = 0
	w.mu.Unlock()

	remaining := w.app.removeWindow(w)
	cleanupWindowObjects(nsWin, cv, wv, ucc, mh, del, navDel, uiDel, bgAct, false)
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
}

func cleanupWindowObjects(nsWin, cv, wv, ucc, mh, del, navDel, uiDel, bgAct pureobjc.ID, closeWindow bool) {
	if bgAct != 0 {
		if procInfoCls := objc.Class("NSProcessInfo"); procInfoCls != 0 {
			procInfo := pureobjc.ID(procInfoCls).Send(objc.Sel("processInfo"))
			if procInfo != 0 && objc.RespondsToSelector(procInfo, objc.Sel("endActivity:")) {
				procInfo.Send(objc.Sel("endActivity:"), bgAct)
			}
		}
		objc.Release(bgAct)
	}
	if ucc != 0 {
		ucc.Send(objc.Sel("removeScriptMessageHandlerForName:"), objc.NSString(gouriMessageHandlerName))
	}
	if mh != 0 {
		msgHandlerMu.Lock()
		delete(msgHandlerWindows, mh)
		msgHandlerMu.Unlock()
	}
	if del != 0 {
		winDelegateMu.Lock()
		delete(delegateWindows, del)
		winDelegateMu.Unlock()
	}
	if navDel != 0 {
		navDelegateMu.Lock()
		delete(navDelegateWindows, navDel)
		navDelegateMu.Unlock()
	}
	if uiDel != 0 {
		uiDelegateMu.Lock()
		delete(uiDelegateWindows, uiDel)
		uiDelegateMu.Unlock()
	}
	if nsWin != 0 {
		nonFocusableWindows.Delete(nsWin)
		nsWin.Send(objc.Sel("setDelegate:"), pureobjc.ID(0))
		if closeWindow {
			nsWin.Send(objc.Sel("close"))
		}
		nsWin.Send(objc.Sel("setContentView:"), pureobjc.ID(0))
	}
	if wv != 0 {
		wv.Send(objc.Sel("setNavigationDelegate:"), pureobjc.ID(0))
		wv.Send(objc.Sel("setUIDelegate:"), pureobjc.ID(0))
		unregisterDragView(wv)
		wv.Send(objc.Sel("removeFromSuperview"))
	}
	// A hook can close the window from inside a native call that a caller further up
	// this stack is making with these objects, so release them when it has returned.
	objc.DispatchMainAsync(func() {
		for _, id := range []pureobjc.ID{ucc, mh, del, navDel, uiDel, wv, cv, nsWin} {
			objc.Release(id)
		}
	})
}

func (w *Window) runOnMain(fn func()) {
	if objc.IsMainThread() {
		objc.AutoreleasePool(fn)
		return
	}
	objc.DispatchMainAsync(fn)
}


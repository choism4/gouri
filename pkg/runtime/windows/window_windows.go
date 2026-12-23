//go:build windows

package windows

import (
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	taowin "github.com/choism4/gouri/internal/port/tao/platform_impl/windows"
	"github.com/choism4/gouri/pkg/core"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

// ErrWindowClosed is returned when operating on a closed Window.
var ErrWindowClosed = errors.New("windows: window is closed")

var (
	_ core.Window               = (*Window)(nil)
	_ core.NativeWindowProvider = (*Window)(nil)
	_ core.WindowReloader       = (*Window)(nil)
)

// Window implements core.Window backed by a Win32 HWND + WebView2 controller.
type Window struct {
	id         string
	app        *App
	// native owns the style bits, the show state and fullscreen.
	native     *taowin.Window
	// minWidth/minHeight is the minimum inner size. Like tao's min_inner_size it
	// keeps the unit it was given: logical (window options) is rescaled for the
	// window's current DPI, physical (SetMinSize) is used as is.
	minWidth   int
	minHeight  int
	minLogical bool
	// dragDropEnabled is fixed at creation (Tauri dragDropEnabled).
	dragDropEnabled      bool
	transparent          bool
	shadow               bool
	backgroundColor      string
	useDirectComposition bool
	wantVis              bool
	userAgent            string
	disableIPC           bool

	mu                sync.Mutex
	closed            bool
	focused           bool
	jsCloseListener   atomic.Bool
	destroyedEmitted  atomic.Bool
	hasFocusState     bool
	theme             string // "", "dark", or "light" ("" follows OS dark mode)
	darkMode          bool
	hasCustomBG       bool
	bgColor           COREWEBVIEW2_COLOR
	// skipTaskbar is the wanted state of the taskbar button.
	skipTaskbar       bool
	hwnd              uintptr
	customIcon        uintptr
	controller        *ICoreWebView2Controller
	compController    *ICoreWebView2CompositionController
	dcompDevice       *IDCompositionDevice
	dcompTarget       *IDCompositionTarget
	dcompRootVisual   *IDCompositionVisual
	dcompWebVisual    *IDCompositionVisual
	webView           *ICoreWebView2
	msgToken          EventRegistrationToken
	resToken          EventRegistrationToken
	navToken          EventRegistrationToken
	navStartToken     EventRegistrationToken
	newWinToken       EventRegistrationToken
	dlStartToken       EventRegistrationToken
	procFailedToken      EventRegistrationToken
	closeReqToken        EventRegistrationToken
	fullScreenToken      EventRegistrationToken
	cursorToken          EventRegistrationToken
	msgHandlerPtr        uintptr
	resHandlerPtr        uintptr
	navHandlerPtr        uintptr
	navStartHandlerPtr   uintptr
	newWinHandlerPtr     uintptr
	dlStartHandlerPtr    uintptr
	procFailedHandlerPtr uintptr
	closeReqHandlerPtr   uintptr
	fullScreenHandlerPtr uintptr
	cursorHandlerPtr     uintptr
	trackingMouse        bool
	lastNavURL        string
	coreMenu          *coreMenuBar
	pendingURL        string
	pendingHTML       string
	hasPendingHTML    bool
	pendingEvals      []string
}

// ID returns the window label/identifier.
func (w *Window) ID() string {
	return w.id
}

// HWND returns the native Win32 window handle (0 if closed).
func (w *Window) HWND() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	return w.hwnd
}

// NativeHandle implements core.NativeWindowProvider, returning the top-level HWND (0 if closed).
func (w *Window) NativeHandle() uintptr {
	return w.HWND()
}

// WebViewHWND returns the WebView2 child host HWND (Chrome_WidgetWin_0) when
// present under the top-level window, falling back to the top-level HWND.
func (w *Window) WebViewHWND() uintptr {
	hwnd := w.HWND()
	if hwnd == 0 {
		return 0
	}
	var child uintptr
	_ = w.app.dispatchMainSync(func() {
		cls := syswin32.UTF16Ptr("Chrome_WidgetWin_0")
		child, _, _ = syswin32.ProcFindWindowExW.Call(hwnd, 0, uintptr(unsafe.Pointer(cls)), 0)
		runtime.KeepAlive(cls)
	})
	if child != 0 {
		return child
	}
	return hwnd
}

// AttachChildView reparents childHWND into this window and sets its Z-order
// above or below sibling child windows (with WS_CLIPSIBLINGS enabled).
func (w *Window) AttachChildView(childHWND uintptr, zOrder core.NativeZOrder) error {
	if childHWND == 0 {
		return errors.New("windows: child HWND must not be zero")
	}
	hwnd := w.HWND()
	if hwnd == 0 {
		return ErrWindowClosed
	}
	return w.app.dispatchMainSync(func() {
		style := syswin32.GetWindowLongStyle(childHWND)
		if style&WS_CLIPSIBLINGS == 0 {
			syswin32.SetWindowLongStyle(childHWND, style|WS_CLIPSIBLINGS)
		}
		_, _, _ = syswin32.ProcSetParent.Call(childHWND, hwnd)
		insertAfter := HWND_TOP
		if zOrder == core.NativeZOrderBelow {
			insertAfter = HWND_BOTTOM
		}
		_, _, _ = syswin32.ProcSetWindowPos.Call(childHWND, insertAfter, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE|SWP_FRAMECHANGED)
	})
}

// DetachChildView detaches childHWND from this window on the UI main thread.
func (w *Window) DetachChildView(childHWND uintptr) error {
	if childHWND == 0 {
		return errors.New("windows: child HWND must not be zero")
	}
	if w.HWND() == 0 {
		return ErrWindowClosed
	}
	return w.app.dispatchMainSync(func() {
		_, _, _ = syswin32.ProcSetParent.Call(childHWND, 0)
	})
}

// CompositionDevice returns the IDCompositionDevice* (as uintptr) if DirectComposition is active.
func (w *Window) CompositionDevice() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.dcompDevice == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(w.dcompDevice))
}

// CompositionRootVisual returns the root IDCompositionVisual* (as uintptr) if DirectComposition is active.
func (w *Window) CompositionRootVisual() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.dcompRootVisual == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(w.dcompRootVisual))
}

// CompositionWebViewVisual returns the WebView2 IDCompositionVisual* (as uintptr) if DirectComposition is active.
func (w *Window) CompositionWebViewVisual() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.dcompWebVisual == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(w.dcompWebVisual))
}

// AttachCompositionVisual inserts a caller-owned IDCompositionVisual* below or above
// the WebView2 visual in this window's DirectComposition tree and commits the device.
func (w *Window) AttachCompositionVisual(visual uintptr, zOrder core.NativeZOrder) error {
	if visual == 0 {
		return errors.New("windows: composition visual must not be zero")
	}
	return w.app.onMain(func() error {
		if _, err := w.open(); err != nil {
			return err
		}
		root := hold(w, &w.dcompRootVisual)
		if root == nil {
			return errCompositionInactive
		}
		defer root.Release()
		dev := hold(w, &w.dcompDevice)
		if dev == nil {
			return errCompositionInactive
		}
		defer dev.Release()
		wvVis := hold(w, &w.dcompWebVisual)
		insertAbove := zOrder != core.NativeZOrderBelow
		var ref uintptr
		if wvVis != nil {
			defer wvVis.Release()
			ref = uintptr(unsafe.Pointer(wvVis))
		}
		if err := root.AddVisual(visual, insertAbove, ref); err != nil {
			return err
		}
		return dev.Commit()
	})
}

var errCompositionInactive = errors.New("windows: DirectComposition is not active on this window")

// CommitComposition commits pending DirectComposition visual tree changes.
func (w *Window) CommitComposition() error {
	return w.app.onMain(func() error {
		if _, err := w.open(); err != nil {
			return err
		}
		dev := hold(w, &w.dcompDevice)
		if dev == nil {
			return errCompositionInactive
		}
		defer dev.Release()
		return dev.Commit()
	})
}

// Reload reloads the active document inside WebView2.
func (w *Window) Reload() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()
	return w.app.dispatchMainAsync(func() {
		w.withWebView(func(wv *ICoreWebView2) {
			if err := wv.Reload(); err != nil {
				w.app.logger.Error("webview2_reload_failed", "window", w.id, "error", err.Error())
			}
		})
	})
}

// SetTitle updates the Win32 window title on the main thread.
func (w *Window) SetTitle(title string) {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	_ = w.app.dispatchMainAsync(func() {
		_, _, _ = syswin32.ProcSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(syswin32.UTF16Ptr(title))))
	})
}

// SetSize sets the inner (client) size in physical pixels (tao set_inner_size with a
// PhysicalSize). Logical sizes are converted by the caller with ScaleFactor. As in
// Tauri on Windows the minimum size limits the user, not this call.
func (w *Window) SetSize(width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	_ = w.app.dispatchMainAsync(func() {
		if w.native.IsMaximized() {
			w.native.SetMaximized(false)
		}
		style, exStyle := w.native.State().WindowFlags().ToWindowStyles()
		decorated := w.native.IsDecorated()
		// width/height are the physical client size (tao set_inner_size semantics).
		outerW, outerH := syswin32.ComputeWindowOuterSize(width, height, style, exStyle, decorated, AttachedMenuBar(hwnd) != 0, syswin32.GetWindowDPI(hwnd))
		_, _, _ = syswin32.ProcSetWindowPos.Call(
			hwnd,
			0,
			0, 0,
			uintptr(outerW), uintptr(outerH),
			SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE,
		)
		w.resizeWebViewToClient()
	})
}

// SetPosition moves the outer window origin to (x, y) in physical screen pixels,
// top-left origin of the virtual screen (tao set_outer_position).
func (w *Window) SetPosition(x, y int) error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	return w.app.dispatchMainSync(func() {
		if w.native.IsMaximized() {
			w.native.SetMaximized(false)
		}
		_, _, _ = syswin32.ProcSetWindowPos.Call(
			hwnd,
			0,
			uintptr(int32(x)), uintptr(int32(y)),
			0, 0,
			SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE,
		)
		w.notifyControllerMoved()
	})
}

// open returns the HWND, or ErrWindowClosed once the window is closed.
func (w *Window) open() (uintptr, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.hwnd == 0 {
		return 0, ErrWindowClosed
	}
	return w.hwnd, nil
}

// Show makes the window visible (tao set_visible). Windows usually activates a
// hidden window that is shown, but a window that is visible already, behind others
// or minimized, stays where it is. To bring a window to the user whatever its state,
// call Show, Unminimize and Focus.
func (w *Window) Show() error {
	hwnd, err := w.open()
	if err != nil {
		return err
	}
	return w.app.dispatchMainSync(func() { w.showOnMain(hwnd) })
}

// showOnMain makes the window and its web view visible.
func (w *Window) showOnMain(hwnd uintptr) {
	w.mu.Lock()
	w.wantVis = true
	w.mu.Unlock()

	w.native.SetVisible(true)
	_, _, _ = syswin32.ProcUpdateWindow.Call(hwnd)
	w.resizeWebViewToClient()
}

// Focus brings the window to the foreground (tao set_focus). As in Tauri it does
// nothing for a hidden or minimized window; see Show.
func (w *Window) Focus() error {
	if _, err := w.open(); err != nil {
		return err
	}
	if w.app.smokeTest {
		return nil
	}
	return w.app.dispatchMainSync(w.native.SetFocus)
}

// Hide hides the window (tao set_visible). As in Tauri the web view is not told: the
// page keeps running as if it were visible.
func (w *Window) Hide() error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.wantVis = false
	w.mu.Unlock()

	return w.app.dispatchMainSync(func() {
		w.native.SetVisible(false)
	})
}

// IsVisible reports whether the Win32 window is currently visible.
func (w *Window) IsVisible() bool {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return false
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	var visible bool
	_ = w.app.dispatchMainSync(func() {
		r1, _, _ := syswin32.ProcIsWindowVisible.Call(hwnd)
		visible = r1 != 0
	})
	return visible
}

// StartDragging initiates a native Win32 window caption drag.
func (w *Window) StartDragging() error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	return w.app.dispatchMainSync(func() {
		// Post, never send: WM_NCLBUTTONDOWN/HTCAPTION enters the modal move loop,
		// and StartDragging is invoked from inside the WebView2 WebMessageReceived
		// callback. Sending would run that nested loop inside the COM event handler
		// (WebView2 reentrancy) and block the caller until the mouse is released.
		// tao's drag_window posts the message with the cursor position too.
		var pt POINT
		_, _, _ = syswin32.ProcGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		_, _, _ = syswin32.ProcReleaseCapture.Call()
		_, _, _ = syswin32.ProcPostMessageW.Call(hwnd, WM_NCLBUTTONDOWN, HTCAPTION, MakePointsLParam(pt.X, pt.Y))
	})
}

// ToggleMaximize toggles maximized vs restored state on the Win32 window.
func (w *Window) ToggleMaximize() error {
	if _, err := w.open(); err != nil {
		return err
	}
	return w.app.dispatchMainSync(func() { w.native.SetMaximized(!w.native.IsMaximized()) })
}

// Minimize minimizes the Win32 window to the taskbar.
func (w *Window) Minimize() error {
	if _, err := w.open(); err != nil {
		return err
	}
	return w.app.dispatchMainSync(func() { w.native.SetMinimized(true) })
}

// Unminimize restores a minimized Win32 window.
func (w *Window) Unminimize() error {
	if _, err := w.open(); err != nil {
		return err
	}
	return w.app.dispatchMainSync(func() { w.native.SetMinimized(false) })
}

// Maximize maximizes the Win32 window.
func (w *Window) Maximize() error {
	if _, err := w.open(); err != nil {
		return err
	}
	return w.app.dispatchMainSync(func() { w.native.SetMaximized(true) })
}

// Unmaximize restores a maximized Win32 window.
func (w *Window) Unmaximize() error {
	if _, err := w.open(); err != nil {
		return err
	}
	return w.app.dispatchMainSync(func() { w.native.SetMaximized(false) })
}

// IsMaximized reports whether the Win32 window is currently maximized.
func (w *Window) IsMaximized() bool {
	_, err := w.open()
	return err == nil && w.native.IsMaximized()
}

// IsMinimized reports whether the Win32 window is currently minimized.
func (w *Window) IsMinimized() bool {
	_, err := w.open()
	return err == nil && w.native.IsMinimized()
}

// IsFullscreen reports whether the Win32 window is currently in fullscreen mode.
func (w *Window) IsFullscreen() bool {
	_, err := w.open()
	return err == nil && w.native.Fullscreen() != nil
}

// SetFullscreen enters or exits borderless monitor fullscreen mode on Windows.
func (w *Window) SetFullscreen(fullscreen bool) error {
	hwnd, err := w.open()
	if err != nil {
		return err
	}
	var mode *taowin.Fullscreen
	if fullscreen {
		mode = &taowin.Fullscreen{} // borderless on the current monitor
	}
	return w.app.onMain(func() error {
		if (w.native.Fullscreen() != nil) == fullscreen {
			return nil
		}
		if err := w.native.SetFullscreen(mode); err != nil {
			return err
		}
		if _, err := w.open(); err != nil {
			return err
		}
		w.applyDwmChromeOnMain(hwnd)
		w.resizeWebViewToClient()
		return nil
	})
}

// IsFocused reports whether the Win32 window is currently the active foreground window.
func (w *Window) IsFocused() bool {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return false
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	var focused bool
	_ = w.app.dispatchMainSync(func() {
		fg, _, _ := syswin32.ProcGetForegroundWindow.Call()
		focused = fg == hwnd
	})
	return focused
}

// InnerSize returns the inner (client) size in physical pixels.
func (w *Window) InnerSize() (int, int) {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return 0, 0
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	var width, height int
	_ = w.app.dispatchMainSync(func() {
		var rc RECT
		if ok, _, _ := syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok != 0 {
			width = int(rc.Right - rc.Left)
			height = int(rc.Bottom - rc.Top)
		}
	})
	return width, height
}

// OuterSize returns the outer (frame) size in physical pixels.
func (w *Window) OuterSize() (int, int) {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return 0, 0
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	var width, height int
	_ = w.app.dispatchMainSync(func() {
		var rc RECT
		if ok, _, _ := syswin32.ProcGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok != 0 {
			width = int(rc.Right - rc.Left)
			height = int(rc.Bottom - rc.Top)
		}
	})
	return width, height
}

// InnerPosition returns the client area origin in physical screen pixels, top-left
// origin of the virtual screen.
func (w *Window) InnerPosition() (int, int) {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return 0, 0
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	var x, y int
	_ = w.app.dispatchMainSync(func() {
		pt := POINT{X: 0, Y: 0}
		if ok, _, _ := syswin32.ProcClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt))); ok != 0 {
			x = int(pt.X)
			y = int(pt.Y)
		}
	})
	return x, y
}

// OuterPosition returns the outer window origin in physical screen pixels, top-left
// origin of the virtual screen.
func (w *Window) OuterPosition() (int, int) {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return 0, 0
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	var x, y int
	_ = w.app.dispatchMainSync(func() {
		var rc RECT
		if ok, _, _ := syswin32.ProcGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok != 0 {
			x = int(rc.Left)
			y = int(rc.Top)
		}
	})
	return x, y
}

// ScaleFactor returns the window's DPI scale (physical pixels per logical pixel).
func (w *Window) ScaleFactor() float64 {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return 1.0
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	var scale float64
	_ = w.app.dispatchMainSync(func() {
		scale = ScaleFactorFromDPI(syswin32.GetWindowDPI(hwnd))
	})
	if scale <= 0 {
		return 1.0
	}
	return scale
}

// Center centers the Win32 window within its monitor work area.
func (w *Window) Center() error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	return w.app.dispatchMainSync(func() {
		var winRC RECT
		if ok, _, _ := syswin32.ProcGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&winRC))); ok == 0 {
			return
		}
		winW := winRC.Right - winRC.Left
		winH := winRC.Bottom - winRC.Top
		var x, y int32
		if mi, ok := syswin32.GetWindowMonitorInfo(hwnd); ok {
			x, y = ComputeCenteredPosition(mi.RcWork.Left, mi.RcWork.Top, mi.RcWork.Right, mi.RcWork.Bottom, winW, winH)
		} else {
			cx, _, _ := syswin32.ProcGetSystemMetrics.Call(SM_CXSCREEN)
			cy, _, _ := syswin32.ProcGetSystemMetrics.Call(SM_CYSCREEN)
			x, y = ComputeCenteredPosition(0, 0, int32(cx), int32(cy), winW, winH)
		}
		_, _, _ = syswin32.ProcSetWindowPos.Call(
			hwnd,
			0,
			uintptr(x), uintptr(y),
			0, 0,
			SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE,
		)
		w.notifyControllerMoved()
	})
}

// SetResizable enables or disables user resizing of the Win32 window.
func (w *Window) SetResizable(resizable bool) error {
	return w.setFrameFlag(func() { w.native.SetResizable(resizable) })
}

// SetMinSize sets the minimum inner (client) size in physical pixels, enforced in
// WM_GETMINMAXINFO (tao set_min_inner_size with a PhysicalSize).
func (w *Window) SetMinSize(width, height int) error {
	if width < 0 || height < 0 {
		return fmt.Errorf("windows: min size must be non-negative (%d, %d)", width, height)
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.minWidth = width
	w.minHeight = height
	w.minLogical = false
	w.mu.Unlock()
	return nil
}

// minInnerSizeAt returns the minimum inner size in physical pixels at dpi.
func (w *Window) minInnerSizeAt(dpi uint32) (int, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.minLogical {
		return LogicalToPhysical(w.minWidth, dpi), LogicalToPhysical(w.minHeight, dpi)
	}
	return w.minWidth, w.minHeight
}

// SetTheme configures the Windows DWM dark/light title bar attribute ("dark", "light", "auto", "system", or "").
// When theme is empty/"auto"/"system", the window tracks the OS dark mode setting dynamically.
func (w *Window) SetTheme(theme string) error {
	darkVal, norm, err := NormalizeWindowTheme(theme)
	if err != nil {
		return err
	}
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.theme = norm
	w.darkMode = darkVal != 0
	redrawBG := !w.hasCustomBG && !w.transparent
	w.mu.Unlock()

	return w.app.dispatchMainSync(func() {
		syswin32.SetDwmDarkMode(hwnd, darkVal)
		if redrawBG {
			_, _, _ = syswin32.ProcInvalidateRect.Call(hwnd, 0, 1)
		}
	})
}

// refreshAutoThemeOnMain updates DWM dark mode and backdrop painting when the
// Windows OS light/dark preference changes and this window uses auto theme.
func (w *Window) refreshAutoThemeOnMain(hwnd uintptr) {
	w.mu.Lock()
	if w.closed || w.hwnd != hwnd || w.theme != "" {
		w.mu.Unlock()
		return
	}
	dark := querySystemDarkMode()
	changed := dark != w.darkMode
	w.darkMode = dark
	redrawBG := !w.hasCustomBG && !w.transparent
	decorated := w.native.IsDecorated()
	w.mu.Unlock()

	var darkVal uint32
	if dark {
		darkVal = 1
	}
	syswin32.SetDwmDarkMode(hwnd, darkVal)
	if redrawBG {
		_, _, _ = syswin32.ProcInvalidateRect.Call(hwnd, 0, 1)
	}
	if changed {
		if decorated {
			_, _, _ = syswin32.ProcSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_FRAMECHANGED)
		}
		themeName := "light"
		if dark {
			themeName = "dark"
		}
		w.emitEvent("tauri://theme-changed", themeName)
	}
}

// SetBackgroundColor sets the native HWND erase backdrop color and WebView2
// default background color using normalized sRGB RGBA channels in [0, 1].
func (w *Window) SetBackgroundColor(r, g, b, a float64) error {
	color, err := WebView2ColorFromRGBA(r, g, b, a)
	if err != nil {
		return err
	}
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.hasCustomBG = true
	w.bgColor = color
	w.mu.Unlock()

	return w.app.dispatchMainSync(func() {
		w.withController(w.applyController2BackgroundColorOnMain)
		_, _, _ = syswin32.ProcInvalidateRect.Call(hwnd, 0, 1)
		_, _, _ = syswin32.ProcUpdateWindow.Call(hwnd)
	})
}

// SetIcon sets the runtime window icon from tightly-packed 32-bit top-down RGBA
// pixel data via CreateIconIndirect and WM_SETICON (ICON_BIG and ICON_SMALL).
// Passing (nil, 0, 0) clears the runtime override so Win32 reverts to the window
// class icon (resource 32512).
func (w *Window) SetIcon(rgba []byte, width, height int) error {
	if w == nil {
		return ErrWindowClosed
	}
	clearIcon := len(rgba) == 0 && width == 0 && height == 0
	if !clearIcon {
		if err := ValidateIconRGBA(rgba, width, height); err != nil {
			return err
		}
	}
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	var copied []byte
	if !clearIcon {
		copied = append([]byte(nil), rgba...)
	}

	return w.app.onMain(func() error {
		if clearIcon {
			return w.applyIconHandleOnMain(0)
		}
		return w.applyIconRGBAOnMain(copied, width, height)
	})
}

// SetIconBytes decodes encoded PNG or ICO bytes and applies the resulting icon
// to the window via WM_SETICON. Passing an empty slice clears the runtime override.
func (w *Window) SetIconBytes(data []byte) error {
	if len(data) == 0 {
		return w.SetIcon(nil, 0, 0)
	}
	rgba, width, height, err := DecodeIconRGBA(data)
	if err != nil {
		return err
	}
	return w.SetIcon(rgba, width, height)
}

func (w *Window) applyIconBytesOnMain(data []byte) error {
	if len(data) == 0 {
		return w.applyIconHandleOnMain(0)
	}
	rgba, width, height, err := DecodeIconRGBA(data)
	if err != nil {
		return err
	}
	return w.applyIconRGBAOnMain(rgba, width, height)
}

func (w *Window) applyIconRGBAOnMain(rgba []byte, width, height int) error {
	w.mu.Lock()
	closed := w.closed || w.hwnd == 0
	w.mu.Unlock()
	if closed {
		return ErrWindowClosed
	}
	hIcon, err := syswin32.CreateHICONFromRGBA(rgba, width, height)
	if err != nil {
		return err
	}
	if err := w.applyIconHandleOnMain(hIcon); err != nil {
		syswin32.DestroyHICON(hIcon)
		return err
	}
	return nil
}

func (w *Window) applyIconHandleOnMain(hIcon uintptr) error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	oldIcon := w.customIcon
	w.customIcon = hIcon
	w.mu.Unlock()

	syswin32.SetWindowIconHandlesOnMain(hwnd, hIcon)
	if oldIcon != 0 && oldIcon != hIcon {
		syswin32.DestroyHICON(oldIcon)
	}
	return nil
}

// applyDwmChromeOnMain applies DWM frame margins and Windows 11 rounded corners
// for undecorated windows while preserving DirectComposition / WS_EX_NOREDIRECTIONBITMAP
// visuals, and resets them when native decorations are restored.
func (w *Window) applyDwmChromeOnMain(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	switch {
	case w.native.Fullscreen() != nil:
		syswin32.SetDwmFrameMargins(hwnd, MARGINS{})
		syswin32.SetDwmCornerPreference(hwnd, DWMWCP_DONOTROUND)
	case !w.native.IsDecorated():
		noBitmap := w.native.State().WindowFlags().Contains(taowin.NoBackBuffer)
		if w.shadow && !w.transparent && !noBitmap {
			syswin32.SetDwmFrameMargins(hwnd, MARGINS{CyBottomHeight: 1})
		} else {
			syswin32.SetDwmFrameMargins(hwnd, MARGINS{})
		}
		syswin32.SetDwmCornerPreference(hwnd, DWMWCP_ROUND)
	default:
		syswin32.SetDwmFrameMargins(hwnd, MARGINS{})
		syswin32.SetDwmCornerPreference(hwnd, DWMWCP_DEFAULT)
	}
}

// SetAlwaysOnTop sets whether the Win32 window stays above normal windows.
func (w *Window) SetAlwaysOnTop(alwaysOnTop bool) error {
	if _, err := w.open(); err != nil {
		return err
	}
	return w.app.dispatchMainSync(func() { w.native.SetAlwaysOnTop(alwaysOnTop) })
}

// SetDecorations enables or disables the native Win32 title bar and window frame chrome.
func (w *Window) SetDecorations(decorations bool) error {
	return w.setFrameFlag(func() { w.native.SetDecorations(decorations) })
}

// closeRequested runs the close-requested flow shared by WM_CLOSE (close button,
// Alt+F4, DOM window.close()) and App.CloseWindow. UI thread.
func (w *Window) closeRequested() {
	allow := true
	if w.app != nil {
		if cb := w.app.getOnWindowCloseRequested(); cb != nil {
			allow = callBoolCallbackSafe(w.app.Logger(), "on_window_close_requested_panic", true, func() bool {
				return cb(w.id)
			})
		}
	}
	if !allow {
		w.emitEvent("tauri://close-requested", map[string]any{"blocked": true})
		return
	}
	w.emitEvent("tauri://close-requested", nil)
	if w.jsCloseListener.Load() {
		return
	}
	_ = w.Close()
}

func (w *Window) emitEvent(event string, payload any) {
	if w == nil {
		return
	}
	js, err := BuildEmitJS(event, payload)
	if err != nil {
		return
	}
	_ = w.Eval(js)
}

func (w *Window) handleFocusChanged(focused bool) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	if w.hasFocusState && w.focused == focused {
		w.mu.Unlock()
		return
	}
	w.hasFocusState = true
	w.focused = focused
	w.mu.Unlock()

	if focused {
		w.emitEvent("tauri://focus", true)
	} else {
		w.emitEvent("tauri://blur", false)
	}
	if w.app != nil {
		if cb := w.app.getOnWindowFocusChanged(); cb != nil {
			callVoidCallbackSafe(w.app.Logger(), "on_window_focus_changed_panic", func() {
				cb(w.id, focused)
			})
		}
	}
}

// Eval evaluates JavaScript inside the window's WebView2 instance on the main thread.
// If WebView2 initialization is still in flight, Eval is queued and executed as soon as ready.
func (w *Window) Eval(js string) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	if w.webView == nil {
		w.pendingEvals = append(w.pendingEvals, js)
		w.mu.Unlock()
		return nil
	}
	w.mu.Unlock()

	return w.app.dispatchMainAsync(func() {
		w.withWebView(func(wv *ICoreWebView2) {
			if err := wv.ExecuteScript(js); err != nil {
				w.app.logger.Error("eval_script_failed", "window", w.id, "error", err.Error())
			}
		})
	})
}

// LoadURL navigates the WebView2 instance to rawURL (supports gouri://, http://, https://, file://, about:).
func (w *Window) LoadURL(rawURL string) error {
	if rawURL == "" {
		return errors.New("loadURL: empty URL")
	}
	if _, err := url.Parse(rawURL); err != nil {
		return fmt.Errorf("loadURL: parse %q: %w", rawURL, err)
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	if w.webView == nil {
		w.pendingURL = rawURL
		w.hasPendingHTML = false
		w.pendingHTML = ""
		w.mu.Unlock()
		return nil
	}
	w.mu.Unlock()

	return w.app.dispatchMainAsync(func() {
		w.withWebView(func(wv *ICoreWebView2) {
			if err := wv.Navigate(rawURL); err != nil {
				w.app.logger.Error("load_url_failed", "window", w.id, "url", rawURL, "error", err.Error())
			}
		})
	})
}

// LoadHTML loads an inline HTML string into the WebView2 instance via NavigateToString.
func (w *Window) LoadHTML(html, _ string) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	if w.webView == nil {
		w.pendingHTML = html
		w.hasPendingHTML = true
		w.pendingURL = ""
		w.mu.Unlock()
		return nil
	}
	w.mu.Unlock()

	return w.app.dispatchMainAsync(func() {
		w.withWebView(func(wv *ICoreWebView2) {
			if err := wv.NavigateToString(html); err != nil {
				w.app.logger.Error("load_html_failed", "window", w.id, "error", err.Error())
			}
		})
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

// Close closes the WebView2 controller, destroys the Win32 window, and releases COM objects.
func (w *Window) Close() error {
	w.mu.Lock()
	closed := w.closed
	w.mu.Unlock()
	if closed {
		return nil
	}
	w.emitDestroyed()
	if w.app != nil && w.app.directInflight != nil {
		w.app.directInflight.CancelWindow(w.id)
	}

	res, shouldCleanup := w.detachResources()
	if !shouldCleanup {
		return nil
	}

	remaining := w.app.removeWindow(w)

	// Rejected only while the app ends, when Windows frees what is left.
	_ = w.app.dispatchMainAsync(func() {
		cleanupWin32AndCOM(res, true)
	})
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
	return nil
}

func (w *Window) cleanupFromDestroy() {
	w.mu.Lock()
	closed := w.closed
	w.mu.Unlock()
	if closed {
		return
	}
	w.emitDestroyed()
	if w.app != nil && w.app.directInflight != nil {
		w.app.directInflight.CancelWindow(w.id)
	}

	res, shouldCleanup := w.detachResources()
	if !shouldCleanup {
		return
	}
	remaining := w.app.removeWindow(w)
	cleanupWin32AndCOM(res, false)
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
}


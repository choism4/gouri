//go:build windows

package windows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	taowin "github.com/choism4/gouri/internal/port/tao/platform_impl/windows"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	syswv2 "github.com/choism4/gouri/internal/port/sys/webview2"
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

// moveFocusToWebView forwards keyboard focus from the parent HWND into WebView2.
// MoveFocus fails while the window is minimized; that is expected and not logged.
func (w *Window) moveFocusToWebView() {
	w.withController(func(ctrl *ICoreWebView2Controller) {
		_ = ctrl.MoveFocus(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
	})
}

func (w *Window) notifyControllerMoved() {
	w.withController(func(ctrl *ICoreWebView2Controller) { ctrl.NotifyParentWindowPositionChanged() })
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

type windowCOMResources struct {
	hwnd             uintptr
	customIcon       uintptr
	ctrl             *ICoreWebView2Controller
	compCtrl         *ICoreWebView2CompositionController
	dcompDevice      *IDCompositionDevice
	dcompTarget      *IDCompositionTarget
	dcompRootVisual  *IDCompositionVisual
	dcompWebVisual   *IDCompositionVisual
	wv               *ICoreWebView2
	msgTok           EventRegistrationToken
	resTok           EventRegistrationToken
	navTok           EventRegistrationToken
	navStartTok      EventRegistrationToken
	newWinTok        EventRegistrationToken
	dlStartTok       EventRegistrationToken
	procFailedTok    EventRegistrationToken
	closeReqTok      EventRegistrationToken
	fullScreenTok    EventRegistrationToken
	cursorTok        EventRegistrationToken
	msgH             uintptr
	resH             uintptr
	navH             uintptr
	navStartH        uintptr
	newWinH          uintptr
	dlStartH         uintptr
	procFailedH      uintptr
	closeReqH        uintptr
	fullScreenH      uintptr
	cursorH          uintptr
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

func (w *Window) detachResources() (res windowCOMResources, shouldCleanup bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return res, false
	}
	w.closed = true
	res = windowCOMResources{
		hwnd:            w.hwnd,
		customIcon:      w.customIcon,
		ctrl:            w.controller,
		compCtrl:        w.compController,
		dcompDevice:     w.dcompDevice,
		dcompTarget:     w.dcompTarget,
		dcompRootVisual: w.dcompRootVisual,
		dcompWebVisual:  w.dcompWebVisual,
		wv:              w.webView,
		msgTok:      w.msgToken,
		resTok:      w.resToken,
		navTok:      w.navToken,
		navStartTok: w.navStartToken,
		newWinTok:   w.newWinToken,
		dlStartTok:    w.dlStartToken,
		procFailedTok: w.procFailedToken,
		closeReqTok:   w.closeReqToken,
		fullScreenTok: w.fullScreenToken,
		cursorTok:     w.cursorToken,
		msgH:          w.msgHandlerPtr,
		resH:          w.resHandlerPtr,
		navH:          w.navHandlerPtr,
		navStartH:     w.navStartHandlerPtr,
		newWinH:       w.newWinHandlerPtr,
		dlStartH:      w.dlStartHandlerPtr,
		procFailedH:   w.procFailedHandlerPtr,
		closeReqH:     w.closeReqHandlerPtr,
		fullScreenH:   w.fullScreenHandlerPtr,
		cursorH:       w.cursorHandlerPtr,
	}
	w.hwnd = 0
	w.customIcon = 0
	w.controller = nil
	w.compController = nil
	w.dcompDevice = nil
	w.dcompTarget = nil
	w.dcompRootVisual = nil
	w.dcompWebVisual = nil
	w.webView = nil
	w.cursorToken = EventRegistrationToken{}
	w.msgHandlerPtr = 0
	w.resHandlerPtr = 0
	w.navHandlerPtr = 0
	w.navStartHandlerPtr = 0
	w.newWinHandlerPtr = 0
	w.dlStartHandlerPtr = 0
	w.procFailedHandlerPtr = 0
	w.closeReqHandlerPtr = 0
	w.fullScreenHandlerPtr = 0
	w.cursorHandlerPtr = 0
	w.trackingMouse = false
	w.pendingURL = ""
	w.pendingHTML = ""
	w.hasPendingHTML = false
	w.pendingEvals = nil
	return res, true
}

func cleanupWin32AndCOM(res windowCOMResources, destroyHWND bool) {
	if res.hwnd != 0 {
		// Unsubscribe AcceleratorKeyPressed while the controller is still alive.
		releaseWindowAccelerators(res.hwnd)
		releaseDropTargets(res.hwnd)
	}
	if res.wv != nil {
		if res.msgTok.Value != 0 {
			res.wv.RemoveWebMessageReceived(res.msgTok)
		}
		if res.resTok.Value != 0 {
			res.wv.RemoveWebResourceRequested(res.resTok)
		}
		if res.navTok.Value != 0 {
			res.wv.RemoveNavigationCompleted(res.navTok)
		}
		if res.navStartTok.Value != 0 {
			res.wv.RemoveNavigationStarting(res.navStartTok)
		}
		if res.newWinTok.Value != 0 {
			res.wv.RemoveNewWindowRequested(res.newWinTok)
		}
		if res.dlStartTok.Value != 0 {
			if wv4, err := res.wv.QueryInterface4(); err == nil && wv4 != nil {
				wv4.RemoveDownloadStarting(res.dlStartTok)
				wv4.Release()
			}
		}
		if res.procFailedTok.Value != 0 {
			res.wv.RemoveProcessFailed(res.procFailedTok)
		}
		if res.closeReqTok.Value != 0 {
			res.wv.RemoveWindowCloseRequested(res.closeReqTok)
		}
		if res.fullScreenTok.Value != 0 {
			res.wv.RemoveContainsFullScreenElementChanged(res.fullScreenTok)
		}
		res.wv.Release()
	}
	if res.msgH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.msgH))
	}
	if res.resH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.resH))
	}
	if res.navH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.navH))
	}
	if res.navStartH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.navStartH))
	}
	if res.newWinH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.newWinH))
	}
	if res.dlStartH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.dlStartH))
	}
	if res.procFailedH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.procFailedH))
	}
	if res.closeReqH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.closeReqH))
	}
	if res.fullScreenH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.fullScreenH))
	}
	if res.compCtrl != nil {
		if res.cursorTok.Value != 0 {
			res.compCtrl.RemoveCursorChanged(res.cursorTok)
		}
		_ = res.compCtrl.PutRootVisualTarget(0)
		res.compCtrl.Release()
	}
	if res.cursorH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.cursorH))
	}
	if res.ctrl != nil {
		_ = res.ctrl.Close()
		res.ctrl.Release()
	}
	if res.dcompWebVisual != nil {
		res.dcompWebVisual.Release()
	}
	if res.dcompRootVisual != nil {
		res.dcompRootVisual.Release()
	}
	if res.dcompTarget != nil {
		res.dcompTarget.Release()
	}
	if res.dcompDevice != nil {
		res.dcompDevice.Release()
	}
	if res.hwnd != 0 {
		hwndRegistryMu.Lock()
		delete(hwndWindows, res.hwnd)
		hwndRegistryMu.Unlock()
		if destroyHWND {
			_, _, _ = syswin32.ProcDestroyWindow.Call(res.hwnd)
		}
	}
	if res.customIcon != 0 {
		syswin32.DestroyHICON(res.customIcon)
	}
}

var errClosedDuringCreation = fmt.Errorf("%w while it was being created", ErrWindowClosed)

func (a *App) createWindowOnMain(opts core.WindowOptions) (*Window, error) {
	// tao window.rs init. VISIBLE follows once the window is set up.
	flags := taowin.OnTaskbar | taowin.Closable | taowin.Focusable
	flags.Set(taowin.MarkerDecorations, opts.HasDecorations())
	flags.Set(taowin.AlwaysOnTop, opts.AlwaysOnTop)
	flags.Set(taowin.Transparent, opts.Transparent)
	flags.Set(taowin.Resizable, opts.Resizable)
	flags.Set(taowin.Minimizable, opts.IsMinimizable())
	flags.Set(taowin.Maximizable, opts.IsMaximizable())
	flags.Set(taowin.MarkerDontFocus, a.smokeTest)
	decorated := opts.HasDecorations()
	// The web view is a child of this window, whose background must not be painted
	// over it. Upstream puts the web view in a container window with this style.
	const extraStyle = uint32(WS_CLIPCHILDREN)
	style, exStyle := flags.ToWindowStyles()
	style |= extraStyle
	screenW, _, _ := syswin32.ProcGetSystemMetrics.Call(SM_CXSCREEN)
	screenH, _, _ := syswin32.ProcGetSystemMetrics.Call(SM_CYSCREEN)
	// The process is per-monitor DPI aware, so CreateWindowExW takes physical pixels.
	// Window options are logical; scale them by the DPI the window will open on.
	// The menu bar is attached after creation, which grows the frame to match.
	createDPI := syswin32.GetSystemDPI()
	physW := LogicalToPhysical(opts.Width, createDPI)
	physH := LogicalToPhysical(opts.Height, createDPI)
	outerW, outerH := syswin32.ComputeWindowOuterSize(physW, physH, style, exStyle, decorated, false, createDPI)
	if outerW <= 0 {
		outerW = int32(physW)
	}
	if outerH <= 0 {
		outerH = int32(physH)
	}
	_, x, y := ComputeCreateWindowParams(a.smokeTest, int(outerW), int(outerH), int(screenW), int(screenH))

	hInst := syswin32.GetModuleHandle()
	classNamePtr := syswin32.UTF16Ptr(gouriWindowClassName)
	titlePtr := syswin32.UTF16Ptr(opts.Title)
	hwnd, _, lastErr := syswin32.ProcCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(classNamePtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(style),
		uintptr(x),
		uintptr(y),
		uintptr(outerW),
		uintptr(outerH),
		0,
		0,
		hInst,
		0,
	)
	runtime.KeepAlive(classNamePtr)
	runtime.KeepAlive(titlePtr)
	if hwnd == 0 || !syswin32.IsValidWindow(hwnd) {
		return nil, fmt.Errorf("windows: CreateWindowExW failed (hwnd=0x%x): %v", hwnd, lastErr)
	}

	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = strings.TrimSpace(a.getUserAgent())
	}

	darkVal, normTheme, themeErr := NormalizeWindowTheme(opts.Theme)
	if themeErr != nil {
		darkVal, normTheme = 0, ""
		if querySystemDarkMode() {
			darkVal = 1
		}
	}
	rawBG := strings.TrimSpace(opts.BackgroundColor)
	var parsedBG COREWEBVIEW2_COLOR
	hasCustomBG := false
	if rawBG != "" {
		if c, ok := WebView2ColorFromHex(rawBG); ok {
			parsedBG = c
			hasCustomBG = true
		}
	}

	w := &Window{
		id:         opts.Label,
		app:        a,
		// Option min sizes are logical (Tauri config) and follow the window's DPI.
		minWidth:   opts.MinWidth,
		minHeight:  opts.MinHeight,
		minLogical: true,
		// Tauri dragDropEnabled (default true): OS file drops become tauri://drag-*.
		dragDropEnabled:      opts.IsDragDropEnabled(),
		transparent:          opts.Transparent,
		shadow:               opts.HasShadow(),
		backgroundColor:      rawBG,
		useDirectComposition: a.useDirectComposition,
		wantVis:              opts.IsVisible(),
		userAgent:            ua,
		disableIPC:           opts.DisableIPC,
		theme:                normTheme,
		darkMode:             darkVal != 0,
		hasCustomBG:          hasCustomBG,
		bgColor:              parsedBG,
		skipTaskbar:          opts.SkipTaskbar,
		hwnd:                 hwnd,
	}

	taowin.NewWindow(hwnd, flags, extraStyle, taowin.Hooks{
		ExecuteInThread:       func(f func()) { _ = a.dispatchMainSync(f) },
		ForceWindowActive:     forceWindowActive,
		TaskbarMarkFullscreen: syswin32.MarkTaskbarFullscreenWindow,
	}, func(native *taowin.Window) {
		w.native = native
		hwndRegistryMu.Lock()
		hwndWindows[hwnd] = w
		hwndRegistryMu.Unlock()
	})

	syswin32.SetDwmDarkMode(hwnd, darkVal)
	a.mu.RLock()
	defaultIcon := append([]byte(nil), a.defaultIcon...)
	a.mu.RUnlock()
	if len(defaultIcon) > 0 {
		if err := w.applyIconBytesOnMain(defaultIcon); err != nil {
			a.logger.Warn("window_icon_apply_failed", "window", w.id, "error", err.Error())
		}
	}
	if !decorated {
		w.applyDwmChromeOnMain(hwnd)
		_, _, _ = syswin32.ProcSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_FRAMECHANGED)
	}

	// GetDpiForSystem can be stale (scale changed since sign-in) or differ from the
	// monitor the window landed on; re-apply the logical size at the window's DPI.
	if winDPI := syswin32.GetWindowDPI(hwnd); winDPI != createDPI {
		ow, oh := syswin32.ComputeWindowOuterSize(LogicalToPhysical(opts.Width, winDPI), LogicalToPhysical(opts.Height, winDPI), style, exStyle, decorated, false, winDPI)
		_, _, _ = syswin32.ProcSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(ow), uintptr(oh), SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE)
	}

	// Menu bars (App.SetMenu and plugin menus attached by the created hook) take
	// their height out of the client area; grow the frame so the requested client
	// size still holds, as AdjustWindowRectEx(bMenu=TRUE) would.
	var before RECT
	_, _, _ = syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&before)))
	a.applyCoreMenuOnMain(w)
	notifyWindowCreated(hwnd, w.id)
	if _, err := w.open(); err != nil {
		return nil, errClosedDuringCreation
	}
	var after RECT
	_, _, _ = syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&after)))
	if dh := (before.Bottom - before.Top) - (after.Bottom - after.Top); dh > 0 {
		var wr RECT
		_, _, _ = syswin32.ProcGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
		_, _, _ = syswin32.ProcSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(wr.Right-wr.Left), uintptr(wr.Bottom-wr.Top+dh), SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE)
	}

	if opts.SkipTaskbar {
		if err := setTaskbarTab(hwnd, false); err != nil {
			a.logger.Warn("window_skip_taskbar_failed", "window", w.id, "error", err.Error())
		}
	}
	if opts.IsVisible() || a.smokeTest {
		w.showOnMain(hwnd)
	}
	if opts.Fullscreen {
		if err := w.SetFullscreen(true); err != nil {
			a.logger.Warn("window_fullscreen_failed", "window", w.id, "error", err.Error())
		}
		if _, err := w.open(); err == nil && !a.smokeTest {
			forceWindowActive(hwnd)
		}
	}
	// Showing or resizing the window runs application hooks, which can close it.
	if _, err := w.open(); err != nil {
		return nil, errClosedDuringCreation
	}

	a.ensureWebView2EnvironmentOnMain(func(env *ICoreWebView2Environment, err error) {
		if err != nil {
			a.logger.Error("webview2_init_failed", "window", w.id, "error", err.Error())
			return
		}
		w.initWebView2ControllerOnMain(env)
	})

	return w, nil
}

func (w *Window) initWebView2ControllerOnMain(env *ICoreWebView2Environment) {
	if !w.app.isMainThread() {
		_ = w.app.dispatchMainAsync(func() {
			w.initWebView2ControllerOnMain(env)
		})
		return
	}

	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return
	}
	hwnd := w.hwnd
	wantVis := w.wantVis
	w.mu.Unlock()

	if !syswin32.IsValidWindow(hwnd) {
		err := fmt.Errorf("windows: parent HWND 0x%x is not a valid window before CreateCoreWebView2Controller", hwnd)
		w.app.logger.Error("webview2_invalid_hwnd", "window", w.id, "hwnd", fmt.Sprintf("0x%x", hwnd))
		if w.app.smokeTest {
			w.app.setRunErr(err)
			w.app.Quit()
		}
		return
	}

	if (wantVis || w.app.smokeTest) && !syswin32.IsWindowVisible(hwnd) {
		_, _, _ = syswin32.ProcSetWindowPos.Call(
			hwnd,
			0,
			0, 0, 0, 0,
			SWP_NOSIZE|SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_SHOWWINDOW,
		)
	}

	if w.useDirectComposition {
		if w.tryInitDirectCompositionControllerOnMain(env, hwnd) {
			return
		}
	}

	handler := syswv2.NewControllerCompletedHandler(func(hr uintptr, ctrl *ICoreWebView2Controller) {
		if !SucceededHRESULT(hr) || ctrl == nil {
			w.mu.Lock()
			closed := w.closed
			w.mu.Unlock()
			if IsHarmlessControllerAbort(hr, closed) {
				return
			}
			sessID, hasSess := syswin32.GetCurrentSessionID()
			err := fmt.Errorf("windows: CreateCoreWebView2Controller callback failed: HRESULT 0x%08x (hwnd=0x%x isWindow=%v isVisible=%v hwndTid=%d curTid=%d session=%d)",
				uint32(hr), hwnd, syswin32.IsValidWindow(hwnd), syswin32.IsWindowVisible(hwnd), syswin32.GetWindowThreadID(hwnd), syswin32.GetCurrentThreadID(), sessID)
			w.app.logger.Error("webview2_controller_failed",
				"window", w.id,
				"error", err.Error(),
				"hwnd", fmt.Sprintf("0x%x", hwnd),
				"isWindow", syswin32.IsValidWindow(hwnd),
				"isVisible", syswin32.IsWindowVisible(hwnd),
				"hwndThreadId", syswin32.GetWindowThreadID(hwnd),
				"curThreadId", syswin32.GetCurrentThreadID(),
				"sessionId", sessID,
				"hasSessionId", hasSess,
			)
			if w.app.smokeTest {
				w.app.setRunErr(err)
				w.app.Quit()
			}
			return
		}
		ctrl.AddRef()
		w.attachControllerOnMain(env, ctrl)
	})
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(handler))

	if err := env.CreateCoreWebView2Controller(hwnd, handler); err != nil {
		w.app.logger.Error("webview2_create_controller_failed",
			"window", w.id,
			"hwnd", fmt.Sprintf("0x%x", hwnd),
			"isWindow", syswin32.IsValidWindow(hwnd),
			"error", err.Error(),
		)
		if w.app.smokeTest {
			w.app.setRunErr(err)
			w.app.Quit()
		}
	}
}

func (w *Window) tryInitDirectCompositionControllerOnMain(env *ICoreWebView2Environment, hwnd uintptr) bool {
	env3, err := env.QueryInterface3()
	if err != nil || env3 == nil {
		return false
	}
	defer env3.Release()

	dev, err := syswv2.CreateDCompositionDevice()
	if err != nil {
		w.app.logger.Warn("windows_dcomp_unavailable", "window", w.id, "error", err.Error())
		return false
	}
	target, err := dev.CreateTargetForHwnd(hwnd, true)
	if err != nil {
		dev.Release()
		w.app.logger.Warn("windows_dcomp_target_failed", "window", w.id, "error", err.Error())
		return false
	}
	rootVis, err := dev.CreateVisual()
	if err != nil {
		target.Release()
		dev.Release()
		return false
	}
	wvVis, err := dev.CreateVisual()
	if err != nil {
		rootVis.Release()
		target.Release()
		dev.Release()
		return false
	}
	if err := rootVis.AddVisual(uintptr(unsafe.Pointer(wvVis)), true, 0); err != nil {
		wvVis.Release()
		rootVis.Release()
		target.Release()
		dev.Release()
		return false
	}
	if err := target.SetRoot(rootVis); err != nil {
		wvVis.Release()
		rootVis.Release()
		target.Release()
		dev.Release()
		return false
	}

	handler := syswv2.NewCompositionControllerCompletedHandler(func(hr uintptr, compCtrl *ICoreWebView2CompositionController) {
		if !SucceededHRESULT(hr) || compCtrl == nil {
			wvVis.Release()
			rootVis.Release()
			target.Release()
			dev.Release()
			w.mu.Lock()
			closed := w.closed
			w.mu.Unlock()
			if IsHarmlessControllerAbort(hr, closed) {
				return
			}
			w.app.logger.Warn("webview2_composition_controller_failed", "window", w.id, "hresult", fmt.Sprintf("0x%08x", uint32(hr)))
			// Fall back to standard HWND-hosted controller.
			w.mu.Lock()
			w.useDirectComposition = false
			w.mu.Unlock()
			w.initWebView2ControllerOnMain(env)
			return
		}
		ctrl, qErr := compCtrl.QueryController()
		if qErr != nil || ctrl == nil {
			wvVis.Release()
			rootVis.Release()
			target.Release()
			dev.Release()
			return
		}
		w.mu.Lock()
		if w.closed {
			w.mu.Unlock()
			_ = ctrl.Close()
			ctrl.Release()
			wvVis.Release()
			rootVis.Release()
			target.Release()
			dev.Release()
			return
		}
		w.mu.Unlock()

		compCtrl.AddRef()
		if pErr := compCtrl.PutRootVisualTarget(uintptr(unsafe.Pointer(wvVis))); pErr != nil {
			w.app.logger.Error("webview2_put_root_visual_failed", "window", w.id, "error", pErr.Error())
		}
		_ = dev.Commit()

		cursorHandlerPtr := syswv2.NewCOMHandler(IIDCoreWebView2CursorChangedEventHandler, func(_, _ uintptr) uintptr {
			w.syncCompositionCursorOnMain()
			return HRESULT_S_OK
		})
		cursorTok, curErr := compCtrl.AddCursorChanged(cursorHandlerPtr)
		if curErr != nil {
			syswin32.ComRelease(syswin32.PtrFromUintptr(cursorHandlerPtr))
			cursorHandlerPtr = 0
			cursorTok = EventRegistrationToken{}
		}

		w.mu.Lock()
		if w.closed {
			w.mu.Unlock()
			if cursorTok.Value != 0 {
				compCtrl.RemoveCursorChanged(cursorTok)
			}
			if cursorHandlerPtr != 0 {
				syswin32.ComRelease(syswin32.PtrFromUintptr(cursorHandlerPtr))
			}
			_ = compCtrl.PutRootVisualTarget(0)
			compCtrl.Release()
			_ = ctrl.Close()
			ctrl.Release()
			wvVis.Release()
			rootVis.Release()
			target.Release()
			dev.Release()
			return
		}
		w.compController = compCtrl
		w.cursorToken = cursorTok
		w.cursorHandlerPtr = cursorHandlerPtr
		w.dcompDevice = dev
		w.dcompTarget = target
		w.dcompRootVisual = rootVis
		w.dcompWebVisual = wvVis
		w.mu.Unlock()
		w.attachControllerOnMain(env, ctrl)
	})
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(handler))

	if err := env3.CreateCoreWebView2CompositionController(hwnd, handler); err != nil {
		wvVis.Release()
		rootVis.Release()
		target.Release()
		dev.Release()
		w.mu.Lock()
		closed := w.closed
		w.mu.Unlock()
		if closed || strings.Contains(strings.ToLower(err.Error()), "0x80004004") {
			return true
		}
		w.app.logger.Warn("webview2_create_composition_controller_failed", "window", w.id, "error", err.Error())
		return false
	}
	return true
}

func (w *Window) handleCompositionMouseMessage(hwnd, msg, wParam, lParam uintptr) (uintptr, bool) {
	compCtrl := hold(w, &w.compController)
	if compCtrl == nil {
		return 0, false
	}
	defer compCtrl.Release()
	ev, ok := TranslateWin32MouseMessage(msg, wParam, lParam)
	if !ok {
		return 0, false
	}
	if ev.IsMouseMove {
		w.mu.Lock()
		tracking := w.trackingMouse
		if !tracking {
			w.trackingMouse = true
		}
		w.mu.Unlock()
		if !tracking {
			tme := TRACKMOUSEEVENT{
				CbSize:    uint32(unsafe.Sizeof(TRACKMOUSEEVENT{})),
				DwFlags:   TME_LEAVE,
				HwndTrack: hwnd,
			}
			_, _, _ = syswin32.ProcTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
		}
	} else if ev.IsMouseLeave {
		w.mu.Lock()
		w.trackingMouse = false
		w.mu.Unlock()
	}
	if ev.IsScreenCoords {
		_, _, _ = procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&ev.Point)))
	}
	if ev.IsButtonDown {
		_, _, _ = syswin32.ProcSetCapture.Call(hwnd)
	}
	_ = compCtrl.SendMouseInput(ev.Kind, ev.VirtualKeys, ev.MouseData, ev.Point)
	if ev.IsButtonUp && ev.VirtualKeys&syswv2.CoreWebView2MouseButtonsMask == 0 {
		if captured, _, _ := syswin32.ProcGetCapture.Call(); captured == hwnd {
			_, _, _ = syswin32.ProcReleaseCapture.Call()
		}
	}
	return ev.RetVal, true
}

func (w *Window) handleCompositionSetCursor(hwnd, lParam uintptr) bool {
	if uint16(lParam&0xFFFF) != HTCLIENT {
		return false
	}
	compCtrl := hold(w, &w.compController)
	if compCtrl == nil {
		return false
	}
	defer compCtrl.Release()
	hCursor, err := compCtrl.GetCursor()
	if err != nil || hCursor == 0 {
		return false
	}
	_, _, _ = syswin32.ProcSetCursor.Call(hCursor)
	return true
}

func (w *Window) syncCompositionCursorOnMain() {
	hwnd, err := w.open()
	if err != nil {
		return
	}
	compCtrl := hold(w, &w.compController)
	if compCtrl == nil {
		return
	}
	defer compCtrl.Release()

	hCursor, err := compCtrl.GetCursor()
	if err != nil || hCursor == 0 {
		return
	}
	var pt POINT
	if ok, _, _ := syswin32.ProcGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	if ok, _, _ := procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	var rc RECT
	if ok, _, _ := syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok == 0 {
		return
	}
	if pt.X >= rc.Left && pt.X < rc.Right && pt.Y >= rc.Top && pt.Y < rc.Bottom {
		_, _, _ = syswin32.ProcSetCursor.Call(hCursor)
	}
}

func (w *Window) applyController2BackgroundColorOnMain(ctrl *ICoreWebView2Controller) {
	if ctrl == nil {
		return
	}
	w.mu.Lock()
	hasCustomBG := w.hasCustomBG
	customBG := w.bgColor
	w.mu.Unlock()

	var bg COREWEBVIEW2_COLOR
	apply := false
	if w.transparent {
		bg = COREWEBVIEW2_COLOR{A: 0, R: 0, G: 0, B: 0}
		apply = true
	} else if hasCustomBG {
		bg = customBG
		apply = true
	} else if w.backgroundColor != "" {
		if parsed, ok := WebView2ColorFromHex(w.backgroundColor); ok {
			bg = parsed
			apply = true
		}
	}
	if !apply {
		return
	}
	ctrl2, err := ctrl.QueryInterface2()
	if err != nil || ctrl2 == nil {
		return
	}
	defer ctrl2.Release()
	if err := ctrl2.PutDefaultBackgroundColor(bg); err != nil {
		w.app.logger.Warn("webview2_put_default_background_color_failed", "window", w.id, "error", err.Error())
	}
}

func (w *Window) attachControllerOnMain(env *ICoreWebView2Environment, ctrl *ICoreWebView2Controller) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		_ = ctrl.Close()
		ctrl.Release()
		return
	}
	w.mu.Unlock()

	wv, err := ctrl.GetCoreWebView2()
	if err != nil {
		w.app.logger.Error("webview2_get_core_failed", "window", w.id, "error", err.Error())
		_ = ctrl.Close()
		ctrl.Release()
		if w.app.smokeTest {
			w.app.setRunErr(err)
			w.app.Quit()
		}
		return
	}

	policy := w.app.getIPCPolicy()
	ipcDisabled := w.disableIPC || (policy != nil && !policy.ShouldInjectBridge(w.id))

	settings, sErr := wv.GetSettings()
	if sErr != nil || settings == nil {
		w.app.logger.Error("webview2_get_settings_failed", "window", w.id, "error", fmt.Sprint(sErr))
	} else {
		settings.PutIsScriptEnabled(true)
		settings.PutIsWebMessageEnabled(!ipcDisabled)
		settings.PutAreDefaultScriptDialogsEnabled(true)
		settings.PutAreDevToolsEnabled(true)
		// wry: the status bar (hovered link URL in the bottom-left corner) is browser
		// chrome, not app UI.
		settings.PutIsStatusBarEnabled(false)
		if w.userAgent != "" {
			if s2, s2Err := settings.QuerySettings2(); s2Err == nil && s2 != nil {
				if uaErr := s2.PutUserAgent(w.userAgent); uaErr != nil {
					w.app.logger.Error("webview2_put_user_agent_failed", "window", w.id, "error", uaErr.Error())
				}
				s2.Release()
			}
		}
		settings.Release()
	}

	// Register custom scheme filters (gouri://* and any user-registered schemes).
	w.app.mu.RLock()
	extraScripts := ipc.PrependGlobalTauri(w.app.cfg.App.WithGlobalTauri, w.app.initScripts)
	schemes := make([]string, 0, len(w.app.schemeHandlers)+1)
	seenScheme := make(map[string]struct{})
	for s := range w.app.schemeHandlers {
		schemes = append(schemes, s)
		seenScheme[s] = struct{}{}
	}
	if _, ok := seenScheme["gouri"]; !ok {
		schemes = append(schemes, "gouri")
	}
	w.app.mu.RUnlock()

	for _, s := range schemes {
		if fErr := wv.AddWebResourceRequestedFilter(s+"://*", COREWEBVIEW2_RESOURCE_ALL); fErr != nil {
			w.app.logger.Error("webview2_add_filter_failed", "window", w.id, "scheme", s, "error", fErr.Error())
		}
	}
	if fErr := wv.AddWebResourceRequestedFilter("*", COREWEBVIEW2_RESOURCE_ALL); fErr != nil {
		w.app.logger.Error("webview2_add_filter_failed", "window", w.id, "scheme", "*", "error", fErr.Error())
	}

	resHandlerPtr := syswv2.NewWebResourceRequestedHandler(func(_ *ICoreWebView2, args *ICoreWebView2WebResourceRequestedEventArgs) {
		w.onWebResourceRequested(env, args)
	})
	resTok, rErr := wv.AddWebResourceRequested(resHandlerPtr)
	if rErr != nil {
		w.app.logger.Error("webview2_add_resource_handler_failed", "window", w.id, "error", rErr.Error())
	}

	var (
		msgHandlerPtr uintptr
		msgTok        EventRegistrationToken
	)
	if !ipcDisabled {
		msgHandlerPtr = syswv2.NewWebMessageReceivedHandler(func(_ *ICoreWebView2, args *ICoreWebView2WebMessageReceivedEventArgs) {
			w.onWebMessageReceived(args)
		})
		var mErr error
		msgTok, mErr = wv.AddWebMessageReceived(msgHandlerPtr)
		if mErr != nil {
			w.app.logger.Error("webview2_add_message_handler_failed", "window", w.id, "error", mErr.Error())
		}
	}

	navStartHandlerPtr := syswv2.NewCOMHandler(IIDCoreWebView2NavigationStartingEventHandler, func(_ uintptr, argsPtr uintptr) uintptr {
		if argsPtr != 0 {
			args := (*ICoreWebView2NavigationStartingEventArgs)(syswin32.PtrFromUintptr(argsPtr))
			w.onNavigationStarting(args)
		}
		return HRESULT_S_OK
	})
	navStartTok, nsErr := wv.AddNavigationStarting(navStartHandlerPtr)
	if nsErr != nil {
		w.app.logger.Error("webview2_add_nav_starting_handler_failed", "window", w.id, "error", nsErr.Error())
	}

	newWinHandlerPtr := syswv2.NewCOMHandler(IIDCoreWebView2NewWindowRequestedEventHandler, func(_ uintptr, argsPtr uintptr) uintptr {
		if argsPtr != 0 {
			args := (*ICoreWebView2NewWindowRequestedEventArgs)(syswin32.PtrFromUintptr(argsPtr))
			w.onNewWindowRequested(args)
		}
		return HRESULT_S_OK
	})
	newWinTok, nwErr := wv.AddNewWindowRequested(newWinHandlerPtr)
	if nwErr != nil {
		w.app.logger.Error("webview2_add_new_window_handler_failed", "window", w.id, "error", nwErr.Error())
	}

	var (
		dlStartHandlerPtr uintptr
		dlStartTok        EventRegistrationToken
	)
	if wv4, qErr := wv.QueryInterface4(); qErr == nil && wv4 != nil {
		dlStartHandlerPtr = syswv2.NewCOMHandler(IIDCoreWebView2DownloadStartingEventHandler, func(_ uintptr, argsPtr uintptr) uintptr {
			if argsPtr != 0 {
				args := (*ICoreWebView2DownloadStartingEventArgs)(syswin32.PtrFromUintptr(argsPtr))
				w.onDownloadStarting(args)
			}
			return HRESULT_S_OK
		})
		var dsErr error
		dlStartTok, dsErr = wv4.AddDownloadStarting(dlStartHandlerPtr)
		if dsErr != nil {
			w.app.logger.Error("webview2_add_download_handler_failed", "window", w.id, "error", dsErr.Error())
		}
		wv4.Release()
	}

	navHandlerPtr := syswv2.NewNavigationCompletedHandler(func(_ *ICoreWebView2, args *ICoreWebView2NavigationCompletedEventArgs) {
		// Navigations can recreate WebView2's child windows (and their drop targets).
		if dErr := w.installDropTargets(); dErr != nil {
			w.app.logger.Error("windows_drop_target_install_failed", "window", w.id, "error", dErr.Error())
		}
		isSuccess := args.GetIsSuccess()
		errStatus := args.GetWebErrorStatus()
		navID := args.GetNavigationId()
		if !isSuccess {
			w.app.logger.Error("webview2_navigation_completed",
				"window", w.id,
				"isSuccess", isSuccess,
				"webErrorStatus", errStatus,
				"navigationId", navID,
			)
		} else if w.app.traceLifecycle() {
			w.app.logger.Info("webview2_navigation_completed",
				"window", w.id,
				"isSuccess", isSuccess,
				"webErrorStatus", errStatus,
				"navigationId", navID,
			)
		}
		if onLoad := w.app.getOnPageLoad(); onLoad != nil {
			curURL := wv.GetSource()
			if curURL == "" {
				w.mu.Lock()
				curURL = w.lastNavURL
				w.mu.Unlock()
			}
			ev := core.PageLoadEvent{
				WindowLabel: w.id,
				URL:         curURL,
			}
			if isSuccess {
				ev.Event = core.PageLoadFinished
			} else {
				ev.Event = core.PageLoadFailed
				ev.Error = fmt.Sprintf("webview2 error status %d", errStatus)
			}
			callVoidCallbackSafe(w.app.Logger(), "on_page_load_panic", func() {
				onLoad(ev)
			})
		}
	})
	navTok, nErr := wv.AddNavigationCompleted(navHandlerPtr)
	if nErr != nil {
		w.app.logger.Error("webview2_add_nav_handler_failed", "window", w.id, "error", nErr.Error())
	}
	procFailedHandlerPtr := syswv2.NewProcessFailedHandler(func(_ *ICoreWebView2) {
		if w.app != nil {
			if cb := w.app.getOnWebContentProcessTerminate(); cb != nil {
				callVoidCallbackSafe(w.app.Logger(), "on_web_content_process_terminate_panic", func() {
					cb(w.id)
				})
			}
		}
	})
	// DOM window.close() raises WindowCloseRequested; route it through WM_CLOSE so
	// it runs the close-requested flow like the close button (wry does the same).
	closeReqHandlerPtr := syswv2.NewWindowCloseRequestedHandler(func() {
		if hwnd := w.HWND(); hwnd != 0 {
			_, _, _ = syswin32.ProcPostMessageW.Call(hwnd, WM_CLOSE, 0, 0)
		}
	})
	closeReqTok, crErr := wv.AddWindowCloseRequested(closeReqHandlerPtr)
	if crErr != nil {
		w.app.logger.Error("webview2_add_window_close_requested_failed", "window", w.id, "error", crErr.Error())
	}
	fullScreenHandlerPtr := syswv2.NewContainsFullScreenElementChangedHandler(func(sender *ICoreWebView2) {
		if w == nil || w.app == nil || sender == nil {
			return
		}
		w.mu.Lock()
		closed := w.closed || w.hwnd == 0
		w.mu.Unlock()
		if closed {
			return
		}
		contains, err := sender.GetContainsFullScreenElement()
		if err != nil {
			return
		}
		_ = w.SetFullscreen(contains)
	})
	fullScreenTok, fsErr := wv.AddContainsFullScreenElementChanged(fullScreenHandlerPtr)
	if fsErr != nil {
		w.app.logger.Error("webview2_add_contains_fullscreen_element_changed_failed", "window", w.id, "error", fsErr.Error())
	}
	procFailedTok, pfErr := wv.AddProcessFailed(procFailedHandlerPtr)
	if pfErr != nil {
		w.app.logger.Error("webview2_add_process_failed_handler_failed", "window", w.id, "error", pfErr.Error())
	}

	// Inject window label, window.ipc.postMessage, __GOURI_INTERNALS__, __TAURI_INTERNALS__,
	// and any caller-configured init scripts (such as ipc.BridgeScript()) at document creation.
	// User init scripts are installed even without IPC; only the bridge depends on it.
	initScripts := ipc.DocumentStartScripts(policy, w.id, ipcDisabled, BuildInitScripts(w.id, extraScripts), extraScripts)
	for _, script := range initScripts {
		if sErr := wv.AddScriptToExecuteOnDocumentCreated(script); sErr != nil {
			w.app.logger.Error("webview2_add_init_script_failed", "window", w.id, "error", sErr.Error())
		}
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		cleanupWin32AndCOM(windowCOMResources{
			ctrl:        ctrl,
			wv:          wv,
			msgTok:      msgTok,
			resTok:      resTok,
			navTok:      navTok,
			navStartTok: navStartTok,
			newWinTok:   newWinTok,
			dlStartTok:    dlStartTok,
			procFailedTok: procFailedTok,
			closeReqTok:   closeReqTok,
			fullScreenTok: fullScreenTok,
			msgH:          msgHandlerPtr,
			resH:          resHandlerPtr,
			navH:          navHandlerPtr,
			navStartH:     navStartHandlerPtr,
			newWinH:       newWinHandlerPtr,
			dlStartH:      dlStartHandlerPtr,
			procFailedH:   procFailedHandlerPtr,
			closeReqH:     closeReqHandlerPtr,
			fullScreenH:   fullScreenHandlerPtr,
		}, false)
		return
	}
	w.controller = ctrl
	w.webView = wv
	w.msgToken = msgTok
	w.resToken = resTok
	w.navToken = navTok
	w.navStartToken = navStartTok
	w.newWinToken = newWinTok
	w.dlStartToken = dlStartTok
	w.procFailedToken = procFailedTok
	w.closeReqToken = closeReqTok
	w.fullScreenToken = fullScreenTok
	w.msgHandlerPtr = msgHandlerPtr
	w.resHandlerPtr = resHandlerPtr
	w.navHandlerPtr = navHandlerPtr
	w.navStartHandlerPtr = navStartHandlerPtr
	w.newWinHandlerPtr = newWinHandlerPtr
	w.dlStartHandlerPtr = dlStartHandlerPtr
	w.procFailedHandlerPtr = procFailedHandlerPtr
	w.closeReqHandlerPtr = closeReqHandlerPtr
	w.fullScreenHandlerPtr = fullScreenHandlerPtr
	pendingURL := w.pendingURL
	pendingHTML := w.pendingHTML
	hasPendingHTML := w.hasPendingHTML
	pendingEvals := w.pendingEvals
	w.pendingURL = ""
	w.pendingHTML = ""
	w.hasPendingHTML = false
	w.pendingEvals = nil
	hwnd := w.hwnd
	w.mu.Unlock()

	// From here on Close releases the window's references, also from a hook that
	// runs inside one of the calls below. Ours keep both objects valid; calls on a
	// closed controller only fail.
	ctrl.AddRef()
	defer ctrl.Release()
	wv.AddRef()
	defer wv.Release()

	if aErr := attachAcceleratorForwarding(hwnd, ctrl); aErr != nil {
		w.app.logger.Error("webview2_add_accelerator_handler_failed", "window", w.id, "error", aErr.Error())
	}
	// dragDropEnabled false (Tauri dragDropEnabled) leaves drops to WebView2, so
	// HTML5 drag and drop of files inside the page keeps working.
	if w.dragDropEnabled {
		if dErr := disableExternalDrop(ctrl); dErr != nil {
			w.app.logger.Error("webview2_disable_external_drop_failed", "window", w.id, "error", dErr.Error())
		}
	}
	if dErr := w.installDropTargets(); dErr != nil {
		w.app.logger.Error("windows_drop_target_install_failed", "window", w.id, "error", dErr.Error())
	}
	w.applyController2BackgroundColorOnMain(ctrl)
	w.resizeWebViewToClient()
	if _, err := w.open(); err != nil {
		// Closed by a hook meanwhile: drop what was registered after Close cleaned up.
		releaseWindowAccelerators(hwnd)
		releaseDropTargets(hwnd)
		return
	}
	// wry: the web view is visible also while its window is hidden.
	if visErr := ctrl.PutIsVisible(true); visErr != nil {
		w.app.logger.Error("webview2_put_visible_failed", "window", w.id, "error", visErr.Error())
	}
	// wry moves the focus into every new web view it creates as focused, which is
	// Tauri's default. That activates the window, even a hidden one.
	if !w.app.smokeTest {
		w.moveFocusToWebView()
	}
	if _, err := w.open(); err != nil {
		return
	}

	if w.app.traceLifecycle() {
		w.app.logger.Info("webview2_controller_ready",
			"window", w.id,
			"pendingURL", pendingURL,
			"hasPendingHTML", hasPendingHTML,
			"initScripts", len(initScripts),
			"schemes", schemes,
		)
	}

	if hasPendingHTML {
		if w.app.traceLifecycle() {
			w.app.logger.Info("webview2_navigating", "window", w.id, "mode", "html", "bytes", len(pendingHTML))
		}
		if err := wv.NavigateToString(pendingHTML); err != nil {
			w.app.logger.Error("webview2_navigate_html_failed", "window", w.id, "error", err.Error())
		}
	} else if pendingURL != "" {
		if w.app.traceLifecycle() {
			w.app.logger.Info("webview2_navigating", "window", w.id, "url", pendingURL)
		}
		if err := wv.Navigate(pendingURL); err != nil {
			w.app.logger.Error("webview2_navigate_url_failed", "window", w.id, "url", pendingURL, "error", err.Error())
		}
	}
	for _, js := range pendingEvals {
		if err := wv.ExecuteScript(js); err != nil {
			w.app.logger.Error("webview2_pending_eval_failed", "window", w.id, "error", err.Error())
		}
	}
}

func (w *Window) resizeWebViewToClient() {
	hwnd, err := w.open()
	if err != nil {
		return
	}
	ctrl := hold(w, &w.controller)
	if ctrl == nil {
		return
	}
	defer ctrl.Release()
	var rc RECT
	_, _, _ = syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	if rc.Right <= rc.Left {
		rc.Right = rc.Left + 1
	}
	if rc.Bottom <= rc.Top {
		rc.Bottom = rc.Top + 1
	}
	if err := ctrl.PutBounds(rc); err != nil {
		w.app.logger.Error("webview2_put_bounds_failed", "window", w.id, "error", err.Error())
	}
}

// --- WebView2 WebMessageReceived -> Gouri IPC Bridge ---

func (w *Window) onWebMessageReceived(args *ICoreWebView2WebMessageReceivedEventArgs) {
	if args == nil {
		return
	}
	var raw []byte
	var ok bool
	if str, gotStr := args.TryGetWebMessageAsString(); gotStr {
		raw, ok = NormalizeWebMessagePayload(str, false)
	}
	if !ok {
		if jsonStr, gotJSON := args.GetWebMessageAsJson(); gotJSON {
			raw, ok = NormalizeWebMessagePayload(jsonStr, true)
		}
	}
	if !ok || len(raw) == 0 {
		if w.app.traceLifecycle() {
			w.app.logger.Warn("webview2_message_ignored", "window", w.id)
		}
		return
	}

	if w.app.traceLifecycle() {
		var envelope struct {
			Cmd string `json:"cmd"`
			ID  string `json:"id"`
		}
		_ = json.Unmarshal(raw, &envelope)
		w.app.logger.Info("webview2_message_received", "window", w.id, "cmd", envelope.Cmd, "id", envelope.ID, "bytes", len(raw))
	}

	pageURL := args.GetSource()
	if pageURL == "" {
		w.withWebView(func(wv *ICoreWebView2) { pageURL = wv.GetSource() })
	}
	origin := ipc.OriginFromURL(pageURL)

	if w.tryHandleMainThreadWindowIPC(raw, origin, pageURL) {
		return
	}
	go w.handleNativeIPCMessage(raw, origin, pageURL)
}

func (w *Window) onNavigationStarting(args *ICoreWebView2NavigationStartingEventArgs) {
	if args == nil || w.app == nil {
		return
	}
	navURL := args.GetUri()
	if onNav := w.app.getOnNavigation(); onNav != nil {
		req := core.NavigationRequest{
			WindowLabel:    w.id,
			URL:            navURL,
			IsMainFrame:    true,
			IsNewWindow:    false,
			NavigationType: core.NavigationOther,
		}
		allow := callBoolCallbackSafe(w.app.Logger(), "on_navigation_panic", true, func() bool {
			return onNav(req)
		})
		if !allow {
			args.PutCancel(true)
			return
		}
	}
	w.mu.Lock()
	w.lastNavURL = navURL
	w.mu.Unlock()
	if onLoad := w.app.getOnPageLoad(); onLoad != nil {
		callVoidCallbackSafe(w.app.Logger(), "on_page_load_panic", func() {
			onLoad(core.PageLoadEvent{
				WindowLabel: w.id,
				URL:         navURL,
				Event:       core.PageLoadStarted,
			})
		})
	}
}

func (w *Window) onNewWindowRequested(args *ICoreWebView2NewWindowRequestedEventArgs) {
	if args == nil || w.app == nil {
		return
	}
	targetURL := args.GetUri()
	if onNav := w.app.getOnNavigation(); onNav != nil {
		req := core.NavigationRequest{
			WindowLabel:    w.id,
			URL:            targetURL,
			IsMainFrame:    true,
			IsNewWindow:    true,
			NavigationType: core.NavigationLinkClicked,
		}
		allow := callBoolCallbackSafe(w.app.Logger(), "on_navigation_panic", true, func() bool {
			return onNav(req)
		})
		if !allow {
			args.PutHandled(true)
		}
	}
}

func (w *Window) onDownloadStarting(args *ICoreWebView2DownloadStartingEventArgs) {
	if args == nil || w.app == nil {
		return
	}
	onDL := w.app.getOnDownload()
	if onDL == nil {
		return
	}
	op, err := args.GetDownloadOperation()
	if err != nil || op == nil {
		return
	}
	defer op.Release()

	dlURL := op.GetUri()
	defaultPath := args.GetResultFilePath()
	suggested := ""
	if defaultPath != "" {
		suggested = filepath.Base(defaultPath)
	}

	decision := callDownloadCallbackSafe(w.app.Logger(), "on_download_panic", func() core.DownloadDecision {
		return onDL(core.DownloadEvent{
			Kind:              core.DownloadRequested,
			WindowLabel:       w.id,
			URL:               dlURL,
			SuggestedFilename: suggested,
			DestinationPath:   defaultPath,
		})
	})

	if decision.Cancel {
		args.PutCancel(true)
		return
	}
	finalDest := defaultPath
	if dest := strings.TrimSpace(decision.DestinationPath); dest != "" {
		if pErr := args.PutResultFilePath(dest); pErr == nil {
			finalDest = dest
			args.PutHandled(true)
		} else {
			w.app.logger.Error("webview2_put_download_path_failed", "window", w.id, "path", dest, "error", pErr.Error())
		}
	}

	// Keep op alive until download reaches a terminal state (COMPLETED or INTERRUPTED).
	op.AddRef()
	var (
		tok      EventRegistrationToken
		stateH   uintptr
		doneOnce atomic.Bool
	)
	stateH = syswv2.NewCOMHandler(IIDCoreWebView2StateChangedEventHandler, func(_, _ uintptr) uintptr {
		state := op.GetState()
		if state == COREWEBVIEW2_DOWNLOAD_STATE_IN_PROGRESS {
			return HRESULT_S_OK
		}
		if !doneOnce.CompareAndSwap(false, true) {
			return HRESULT_S_OK
		}
		if tok.Value != 0 {
			op.RemoveStateChanged(tok)
		}
		destPath := op.GetResultFilePath()
		if destPath == "" {
			destPath = finalDest
		}
		reason := op.GetInterruptReason()
		op.Release()
		if stateH != 0 {
			syswin32.ComRelease(syswin32.PtrFromUintptr(stateH))
		}
		ev := core.DownloadEvent{
			Kind:              core.DownloadFinished,
			WindowLabel:       w.id,
			URL:               dlURL,
			SuggestedFilename: suggested,
			DestinationPath:   destPath,
			Success:           state == COREWEBVIEW2_DOWNLOAD_STATE_COMPLETED,
		}
		if !ev.Success {
			ev.Error = fmt.Sprintf("download interrupted (reason=%d)", reason)
		}
		if cb := w.app.getOnDownload(); cb != nil {
			callVoidCallbackSafe(w.app.Logger(), "on_download_panic", func() {
				cb(ev)
			})
		}
		return HRESULT_S_OK
	})
	var sErr error
	tok, sErr = op.AddStateChanged(stateH)
	if sErr != nil {
		op.Release()
		if stateH != 0 {
			syswin32.ComRelease(syswin32.PtrFromUintptr(stateH))
		}
	}
}

func callVoidCallbackSafe(logger interface{ Error(string, ...any) }, event string, fn func()) {
	if fn == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil && logger != nil {
			logger.Error(event, "panic", fmt.Sprintf("%v", r))
		}
	}()
	fn()
}

func callDownloadCallbackSafe(logger interface{ Error(string, ...any) }, event string, fn func() core.DownloadDecision) (res core.DownloadDecision) {
	res = core.DownloadDecision{}
	if fn == nil {
		return res
	}
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Error(event, "panic", fmt.Sprintf("%v", r))
			}
			res = core.DownloadDecision{Cancel: true}
		}
	}()
	return fn()
}

func (w *Window) authorizeNativeIPC(raw []byte, origin, pageURL string) (core.InvokeRequest, error) {
	var req core.InvokeRequest
	_ = json.Unmarshal(raw, &req)
	if w.disableIPC {
		return req, fmt.Errorf("%s: ipc permission denied: ipc disabled for window %q", ipc.ErrCodePermissionDenied, w.id)
	}
	var pol *ipc.IPCPolicy
	if w.app != nil {
		pol = w.app.getIPCPolicy()
	}
	// AuthorizeNative rejects remote (non-app) origins unless a capability
	// trusts them explicitly, then applies the capability policy.
	if err := pol.AuthorizeNative(w.id, origin, pageURL, req.Cmd); err != nil {
		return req, fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return req, nil
}

func (w *Window) tryHandleMainThreadWindowIPC(raw []byte, origin, pageURL string) bool {
	var req core.InvokeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return false
	}
	switch req.Cmd {
	case "plugin:window|start_dragging", "__gouri_internal_start_dragging",
		"plugin:window|toggle_maximize", "plugin:window|internal_toggle_maximize", "__gouri_internal_toggle_maximize":
	default:
		return false
	}
	if _, authErr := w.authorizeNativeIPC(raw, origin, pageURL); authErr != nil {
		w.app.logger.Warn("ipc_permission_denied", "window", w.id, "origin", origin, "cmd", req.Cmd, "error", authErr.Error())
		w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
		return true
	}
	resp, _ := w.app.handleBuiltinWindowCommand(w, req)
	w.resolveIPC(resp)
	return true
}

func (w *Window) handleIPCMessage(raw []byte) {
	ctx := ipc.WithWindowLabel(context.Background(), ExtractIPCWindowLabel(raw, w.id))
	if w.disableIPC || (w.app != nil && w.app.getIPCPolicy().IsActive()) {
		if req, authErr := w.authorizeNativeIPC(raw, "", ""); authErr != nil {
			if req.ID != "" {
				w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
			}
			return
		}
		ctx = ipc.WithNativeWindowLabel(ctx, w.id)
	}
	w.dispatchIPCMessage(ctx, raw)
}

func (w *Window) handleNativeIPCMessage(raw []byte, origin, pageURL string) {
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	if req, authErr := w.authorizeNativeIPC(raw, origin, pageURL); authErr != nil {
		w.app.logger.Warn("ipc_permission_denied", "window", w.id, "origin", origin, "cmd", req.Cmd, "error", authErr.Error())
		if req.ID != "" {
			w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
		}
		return
	}

	ctx := ipc.WithNativeWindowLabel(context.Background(), w.id)
	if origin != "" {
		ctx = ipc.WithOrigin(ctx, origin)
	}
	if pageURL != "" {
		ctx = ipc.WithPageURL(ctx, pageURL)
	}
	w.dispatchIPCMessage(ctx, raw)
}

func (w *Window) dispatchIPCMessage(ctx context.Context, raw []byte) {
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	var respStore *ipc.ResponseStore
	if w.app != nil && w.app.ipcResponses != nil &&
		ipc.CanUseIPCResponseScheme(ipc.OriginFromContext(ctx), ipc.PageURLFromContext(ctx)) {
		respStore = w.app.ipcResponses
		ctx = ipc.WithResponseStore(ctx, respStore)
	}

	if w.app != nil && w.app.directInflight != nil && w.app.directInflight.HasActive() {
		var meta struct {
			ID  string `json:"id"`
			Cmd string `json:"cmd"`
		}
		if json.Unmarshal(raw, &meta) == nil && meta.ID != "" && meta.Cmd != "" {
			if inflight, claimed := w.app.directInflight.Claim(w.id, meta.ID, meta.Cmd); claimed {
				if entry, ok := inflight.Wait(ctx); ok {
					evalJS := ipc.FormatResolveEntryJSWithStore(meta.ID, entry, respStore)
					if evalErr := w.Eval(evalJS); evalErr != nil && !errors.Is(evalErr, ErrWindowClosed) {
						w.app.logger.Error("ipc_eval_error", "window", w.id, "cmd", meta.Cmd, "error", evalErr.Error())
					}
				}
				return
			}
		}
	}

	if directIPC := w.app.getDirectIPC(); directIPC != nil {
		var envelope struct {
			ID      string            `json:"id"`
			Cmd     string            `json:"cmd"`
			Args    json.RawMessage   `json:"args,omitempty"`
			Headers map[string]string `json:"headers"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			w.app.logger.Error("ipc_decode_error", "window", w.id, "error", err.Error())
			return
		}
		if len(envelope.Headers) > 0 {
			ctx = ipc.WithHeaders(ctx, envelope.Headers)
		}
		resp := directIPC(ctx, core.InvokeRequest{
			ID:   envelope.ID,
			Cmd:  envelope.Cmd,
			Args: envelope.Args,
		})
		w.resolveIPCWithStore(resp, respStore)
		return
	}

	if router := w.app.getRouter(); router != nil {
		evalJS, err := router(ctx, raw)
		if err != nil {
			w.app.logger.Error("ipc_router_error", "window", w.id, "error", err.Error())
			if evalJS == "" {
				var req core.InvokeRequest
				if json.Unmarshal(raw, &req) == nil && req.ID != "" {
					if js, fErr := BuildResolveJS(core.NewInvokeErrorResponse(req.ID, err)); fErr == nil {
						evalJS = js
					}
				}
			}
		}
		if evalJS != "" {
			evalJS = ipc.MaybeOffloadResolveJS(evalJS, respStore)
			if evalErr := w.Eval(evalJS); evalErr != nil && !errors.Is(evalErr, ErrWindowClosed) {
				w.app.logger.Error("ipc_eval_error", "window", w.id, "error", evalErr.Error())
			}
		}
		return
	}

	var req core.InvokeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		w.app.logger.Error("ipc_decode_error", "window", w.id, "error", err.Error())
		return
	}

	var resp core.InvokeResponse
	handler := w.app.lookupHandler(req.Cmd)
	if handler != nil {
		data, err := invokeWithRecover(ctx, handler, req.Args)
		if err != nil {
			resp = core.NewInvokeErrorResponse(req.ID, err)
		} else {
			resp = core.NewInvokeResponse(req.ID, SanitizeJSONValue(data))
		}
	} else if handledResp, handled := w.app.handleBuiltinWindowCommand(w, req); handled {
		resp = handledResp
	} else {
		resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
	}

	w.resolveIPCWithStore(resp, respStore)
}

func encodeWindowsDirectEntry(resp core.InvokeResponse) (ipc.ResponseEntry, error) {
	entry, err := ipc.EncodeDirectResponseEntry(resp)
	if err == nil {
		return entry, nil
	}
	var unsupported *json.UnsupportedValueError
	if resp.OK && resp.Data != nil && errors.As(err, &unsupported) {
		norm := SanitizeJSONValue(resp.Data)
		resp.Data = replaceNonFiniteToJSONTree(reflect.ValueOf(norm), make(map[uintptr]bool))
		return ipc.EncodeDirectResponseEntry(resp)
	}
	return ipc.ResponseEntry{}, err
}

func (w *Window) authorizeDirectIPC(cmd, origin, pageURL string) error {
	if w.disableIPC {
		return fmt.Errorf("%s: ipc permission denied: ipc disabled for window %q", ipc.ErrCodePermissionDenied, w.id)
	}
	var pol *ipc.IPCPolicy
	if w.app != nil {
		pol = w.app.getIPCPolicy()
	}
	if err := pol.AuthorizeNative(w.id, origin, pageURL, cmd); err != nil {
		return fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return nil
}

func directErrorEntry(errMsg string) ipc.ResponseEntry {
	if errMsg == "" {
		errMsg = "ERR_UNKNOWN: IPC call failed"
	}
	return ipc.ResponseEntry{
		Data:        []byte(errMsg),
		ContentType: "text/plain; charset=utf-8",
		OK:          false,
	}
}

func (w *Window) handleDirectIPCEntry(ctx context.Context, method, rawURL string, reqHeaders map[string]string, reqBody []byte, origin, pageURL string) (entry ipc.ResponseEntry) {
	defer func() {
		if r := recover(); r != nil {
			if w.app != nil {
				w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
			}
			entry = directErrorEntry(fmt.Sprintf("%s: handler panic: %v", ipc.ErrCodeHandlerPanic, r))
		}
	}()

	if !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodPost) && !strings.EqualFold(method, http.MethodHead) {
		return directErrorEntry(fmt.Sprintf("%s: method %s not allowed", ipc.ErrCodeInvalidArgs, method))
	}

	parsed, _, parseErr := ipc.ParseDirectIPCRequest(method, rawURL, reqHeaders, reqBody)
	if parseErr != nil {
		return directErrorEntry(parseErr.Error())
	}

	if authErr := w.authorizeDirectIPC(parsed.Cmd, origin, pageURL); authErr != nil {
		if w.app != nil {
			w.app.Logger().Warn("ipc_permission_denied", "window", w.id, "origin", origin, "cmd", parsed.Cmd, "error", authErr.Error())
		}
		return directErrorEntry(authErr.Error())
	}

	if ctx == nil {
		ctx = context.Background()
	}
	ctx = ipc.WithNativeWindowLabel(ctx, w.id)
	if origin != "" {
		ctx = ipc.WithOrigin(ctx, origin)
	}
	if pageURL != "" {
		ctx = ipc.WithPageURL(ctx, pageURL)
	}
	return w.app.dispatchDirectIPCEntry(ctx, w, parsed)
}

func (a *App) dispatchDirectIPCEntry(ctx context.Context, w *Window, parsed ipc.DirectIPCRequest) ipc.ResponseEntry {
	req := core.InvokeRequest{
		ID:   parsed.ID,
		Cmd:  parsed.Cmd,
		Args: parsed.Args,
	}

	if directIPC := a.getDirectIPC(); directIPC != nil {
		resp := directIPC(ctx, req)
		entry, encErr := encodeWindowsDirectEntry(resp)
		if encErr != nil {
			return directErrorEntry(encErr.Error())
		}
		return entry
	}

	if router := a.getRouter(); router != nil {
		var capture func() (ipc.ResponseEntry, bool)
		ctx, capture = ipc.WithDirectResponseCapture(ctx)
		if a.ipcResponses != nil {
			ctx = ipc.WithResponseStore(ctx, a.ipcResponses)
		}
		winLabel := ipc.WindowLabelFromContext(ctx)
		raw := ipc.BuildRawRequestEnvelope(req.ID, req.Cmd, req.Args, winLabel)
		evalJS, err := router(ctx, raw)
		if entry, captured := capture(); captured {
			return entry
		}
		if err != nil {
			a.logger.Error("ipc_router_error", "window", winLabel, "error", err.Error())
			return directErrorEntry(err.Error())
		}
		if evalJS != "" {
			if entry, ok := ipc.DecodeEvalJSResponse(evalJS, a.ipcResponses); ok {
				return entry
			}
			return directErrorEntry(ipc.ErrCodeInternal + ": unsupported router response on direct IPC")
		}
		return ipc.ResponseEntry{
			Data:        []byte("null"),
			ContentType: "application/json; charset=utf-8",
			OK:          true,
		}
	}

	var resp core.InvokeResponse
	if handler := a.lookupHandler(req.Cmd); handler != nil {
		data, err := invokeWithRecover(ctx, handler, req.Args)
		if err != nil {
			resp = core.NewInvokeErrorResponse(req.ID, err)
		} else {
			resp = core.NewInvokeResponse(req.ID, SanitizeJSONValue(data))
		}
	} else if w != nil {
		if handledResp, handled := a.handleBuiltinWindowCommand(w, req); handled {
			resp = handledResp
		} else {
			resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
		}
	} else {
		resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
	}

	entry, encErr := encodeWindowsDirectEntry(resp)
	if encErr != nil {
		return directErrorEntry(encErr.Error())
	}
	return entry
}

func (w *Window) resolveIPC(resp core.InvokeResponse) {
	w.resolveIPCWithStore(resp, nil)
}

func (w *Window) resolveIPCWithStore(resp core.InvokeResponse, store *ipc.ResponseStore) {
	if resp.ID == "" {
		return
	}
	evalJS, err := BuildResolveJSWithStore(resp, store)
	if err != nil {
		w.app.logger.Error("ipc_encode_error", "window", w.id, "error", err.Error())
		if fallbackJS, fErr := BuildResolveJS(core.NewInvokeErrorResponse(resp.ID, err)); fErr == nil {
			evalJS = fallbackJS
		} else {
			return
		}
	}
	if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
		w.app.logger.Error("ipc_eval_error", "window", w.id, "error", err.Error())
	}
}

func invokeWithRecover(ctx context.Context, handler core.InvokeHandler, args json.RawMessage) (res any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("handler panic: %v", r)
		}
	}()
	return handler(ctx, args)
}

// --- WebView2 WebResourceRequested -> Custom Scheme & Range Streaming ---

type webView2SchemeTask struct {
	app         *App
	env         *ICoreWebView2Environment
	args        *ICoreWebView2WebResourceRequestedEventArgs
	deferral    *ICoreWebView2Deferral
	windowLabel string

	rawURL  string
	method  string
	headers map[string]string
	body    []byte

	mu   sync.Mutex
	done bool
}

func (t *webView2SchemeTask) URL() string         { return t.rawURL }
func (t *webView2SchemeTask) Method() string      { return t.method }
func (t *webView2SchemeTask) WindowLabel() string { return t.windowLabel }

func (t *webView2SchemeTask) Headers() map[string]string {
	if len(t.headers) == 0 {
		return nil
	}
	cp := make(map[string]string, len(t.headers))
	for k, v := range t.headers {
		cp[k] = v
	}
	return cp
}

func (t *webView2SchemeTask) Body() []byte {
	if len(t.body) == 0 {
		return nil
	}
	cp := make([]byte, len(t.body))
	copy(cp, t.body)
	return cp
}

func (t *webView2SchemeTask) Respond(statusCode int, headers map[string]string, body []byte) error {
	return t.respond(statusCode, headers, body, true)
}

func (t *webView2SchemeTask) respondOwned(statusCode int, headers map[string]string, body []byte) error {
	return t.respond(statusCode, headers, body, false)
}

func (t *webView2SchemeTask) respond(statusCode int, headers map[string]string, body []byte, copyBody bool) error {
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return errors.New("scheme task already finished")
	}
	t.done = true
	t.mu.Unlock()

	payload := body
	if copyBody && len(body) > 0 {
		payload = append([]byte(nil), body...)
	}
	headerStr := FormatWebView2Headers(headers)
	reason := ReasonPhraseForStatus(statusCode)

	complete := func() {
		defer func() {
			if t.deferral != nil {
				_ = t.deferral.Complete()
				t.deferral.Release()
			}
			if t.args != nil {
				t.args.Release()
			}
		}()

		var stream *IStream
		if len(payload) > 0 {
			stream = syswin32.SHCreateMemStream(payload)
		}
		if stream != nil {
			defer stream.Release()
		}

		resp, err := t.env.CreateWebResourceResponse(stream, statusCode, reason, headerStr)
		if err != nil {
			t.app.logger.Error("webview2_create_response_failed", "url", t.rawURL, "status", statusCode, "error", err.Error())
			return
		}
		defer resp.Release()
		if err := t.args.PutResponse(resp); err != nil {
			t.app.logger.Error("webview2_put_response_failed", "url", t.rawURL, "error", err.Error())
			return
		}
		if t.app.traceLifecycle() {
			t.app.logger.Info("webview2_resource_responded", "url", t.rawURL, "status", statusCode, "bytes", len(payload))
		}
	}

	return t.app.dispatchMainAsync(complete)
}

func (t *webView2SchemeTask) Fail(err error) {
	msg := "scheme task failed"
	if err != nil {
		msg = err.Error()
	}
	_ = t.Respond(500, map[string]string{
		"Content-Type":                "text/plain; charset=utf-8",
		"Access-Control-Allow-Origin": "*",
	}, []byte(msg))
}

func (w *Window) onWebResourceRequested(env *ICoreWebView2Environment, args *ICoreWebView2WebResourceRequestedEventArgs) {
	if env == nil || args == nil {
		return
	}
	req, err := args.GetRequest()
	if err != nil || req == nil {
		return
	}
	defer req.Release()

	rawURL := req.GetUri()
	if w.app != nil && w.app.ipcResponses != nil && ipc.IsIPCResponseURL(rawURL) {
		method := req.GetMethod()
		status, hdrs, respBody, handled := w.app.ipcResponses.ServeHTTPResponse(method, rawURL)
		if handled {
			deferral, defErr := args.GetDeferral()
			if defErr != nil {
				w.app.logger.Error("webview2_get_deferral_failed", "url", rawURL, "error", defErr.Error())
				return
			}
			args.AddRef()
			task := &webView2SchemeTask{
				app:         w.app,
				env:         env,
				args:        args,
				deferral:    deferral,
				windowLabel: w.id,
				rawURL:      rawURL,
				method:      method,
			}
			_ = task.respondOwned(status, hdrs, respBody)
			return
		}
	}
	if w.app != nil && ipc.IsDirectIPCURL(rawURL) {
		method := req.GetMethod()
		var headers map[string]string
		if hdrs := req.GetHeaders(); hdrs != nil {
			headers = hdrs.ToMap()
			hdrs.Release()
		}
		var body []byte
		var bodyErr error
		if !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodHead) && !strings.EqualFold(method, http.MethodOptions) {
			if content := req.GetContent(); content != nil {
				body, bodyErr = content.ReadAll(DefaultMaxRequestBodyBytes)
				content.Release()
			}
		}
		var pageURL string
		w.withWebView(func(wv *ICoreWebView2) { pageURL = wv.GetSource() })

		deferral, defErr := args.GetDeferral()
		if defErr != nil {
			w.app.logger.Error("webview2_get_deferral_failed", "url", rawURL, "error", defErr.Error())
			return
		}
		args.AddRef()
		task := &webView2SchemeTask{
			app:         w.app,
			env:         env,
			args:        args,
			deferral:    deferral,
			windowLabel: w.id,
			rawURL:      rawURL,
			method:      method,
			headers:     headers,
			body:        body,
		}
		if strings.EqualFold(method, http.MethodOptions) {
			status, respHdrs, respBody := ipc.FormatDirectIPCOptions()
			_ = task.respondOwned(status, respHdrs, respBody)
			return
		}
		if bodyErr != nil {
			status, respHdrs, respBody := ipc.FormatDirectIPCError(method, ipc.ErrCodeInvalidArgs+": "+bodyErr.Error())
			_ = task.respondOwned(status, respHdrs, respBody)
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		var inflightCall *ipc.DirectInflightCall
		if w.app.directInflight != nil {
			if cmdMeta, reqIDMeta := ipc.ExtractDirectIPCMeta(rawURL, headers); cmdMeta != "" && reqIDMeta != "" {
				inflightCall = w.app.directInflight.Begin(w.id, reqIDMeta, cmdMeta, cancel)
			}
		}
		go func() {
			defer cancel()
			origin, effPageURL := ipc.ResolveSchemeCallerOrigin(headers, pageURL)
			entry := w.handleDirectIPCEntry(ctx, method, rawURL, headers, body, origin, effPageURL)
			if inflightCall != nil && !w.app.directInflight.Complete(inflightCall, entry) {
				task.Fail(context.Canceled)
				return
			}
			status, respHdrs, respBody := ipc.FormatDirectIPCResponse(method, entry)
			_ = task.respondOwned(status, respHdrs, respBody)
		}()
		return
	}
	scheme, ok := ResolveCustomScheme(rawURL, func(s string) bool {
		return w.app.lookupSchemeHandler(s) != nil
	})
	if !ok {
		return
	}

	handler := w.app.lookupSchemeHandler(scheme)
	if handler == nil {
		return
	}

	method := req.GetMethod()
	if w.app.traceLifecycle() {
		w.app.logger.Info("webview2_resource_requested", "window", w.id, "method", method, "url", rawURL)
	}
	var headers map[string]string
	if hdrs := req.GetHeaders(); hdrs != nil {
		headers = hdrs.ToMap()
		hdrs.Release()
	}
	var body []byte
	var bodyErr error
	if content := req.GetContent(); content != nil {
		body, bodyErr = content.ReadAll(DefaultMaxRequestBodyBytes)
		content.Release()
	}

	deferral, defErr := args.GetDeferral()
	if defErr != nil {
		w.app.logger.Error("webview2_get_deferral_failed", "url", rawURL, "error", defErr.Error())
		return
	}
	args.AddRef()

	task := &webView2SchemeTask{
		app:         w.app,
		env:         env,
		args:        args,
		deferral:    deferral,
		windowLabel: w.id,
		rawURL:      rawURL,
		method:      method,
		headers:     headers,
		body:        body,
	}
	if bodyErr != nil {
		// Never hand the handler a truncated body: answer the request ourselves.
		status := 400
		if errors.Is(bodyErr, ErrStreamTooLarge) {
			status = 413
		}
		w.app.logger.Error("webview2_request_body_failed", "window", w.id, "url", rawURL, "status", status, "error", bodyErr.Error())
		_ = task.Respond(status, map[string]string{
			"Content-Type":                "text/plain; charset=utf-8",
			"Access-Control-Allow-Origin": "*",
		}, []byte(bodyErr.Error()))
		return
	}
	handler.StartURLSchemeTask(task)
}

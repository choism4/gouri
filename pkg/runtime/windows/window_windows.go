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

	"github.com/choism4/gouri/internal/htmldoc"
	"github.com/choism4/gouri/internal/invokekey"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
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
	style      uint32
	exStyle    uint32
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
	fullscreen        bool
	theme             string // "", "dark", or "light" ("" follows OS dark mode)
	darkMode          bool
	hasCustomBG       bool
	bgColor           COREWEBVIEW2_COLOR
	// chrome holds the frame flags (tao WindowFlags RESIZABLE, MAXIMIZABLE,
	// MINIMIZABLE, MARKER_DECORATIONS); closable is the SC_CLOSE menu state.
	chrome            WindowChrome
	closable          bool
	// alwaysOnBottom pins the window under others in WM_WINDOWPOSCHANGING;
	// layeredForClickThrough records that setIgnoreCursorEvents added
	// WS_EX_LAYERED, so turning it off removes it again.
	alwaysOnBottom         bool
	layeredForClickThrough bool
	savedStyle        uint32
	savedRect         RECT
	savedPlacement    WINDOWPLACEMENT
	hasSavedPlacement bool
	hwnd              uintptr
	customIcon        uintptr
	controller        *ICoreWebView2Controller
	compController    *ICoreWebView2CompositionController
	dcompDevice       *IDCompositionDevice
	dcompTarget       *IDCompositionTarget
	dcompRootVisual   *IDCompositionVisual
	dcompWebVisual    *IDCompositionVisual
	webView           *ICoreWebView2
	starting          *windowCOMResources // the webview until its start scripts are registered
	msgToken          EventRegistrationToken
	resToken          EventRegistrationToken
	navToken          EventRegistrationToken
	navStartToken     EventRegistrationToken
	contentToken      EventRegistrationToken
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
	contentHandlerPtr    uintptr
	htmlDoc              htmldoc.Tracker // used on the UI thread only
	newWinHandlerPtr     uintptr
	dlStartHandlerPtr    uintptr
	procFailedHandlerPtr uintptr
	closeReqHandlerPtr   uintptr
	fullScreenHandlerPtr uintptr
	cursorHandlerPtr     uintptr
	trackingMouse        bool
	lastNavURL        string
	// shown is the page of the last commit, nil before the first one. It is
	// written on the UI thread.
	shown      atomic.Pointer[ipc.PageCall]
	warnedPage atomic.Pointer[ipc.PageCall]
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
	w.app.dispatchMainSync(func() {
		cls := utf16Ptr("Chrome_WidgetWin_0")
		child, _, _ = procFindWindowExW.Call(hwnd, 0, uintptr(unsafe.Pointer(cls)), 0)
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
	w.app.dispatchMainSync(func() {
		style := getWindowLongStyle(childHWND)
		if style&WS_CLIPSIBLINGS == 0 {
			setWindowLongStyle(childHWND, style|WS_CLIPSIBLINGS)
		}
		_, _, _ = procSetParent.Call(childHWND, hwnd)
		insertAfter := HWND_TOP
		if zOrder == core.NativeZOrderBelow {
			insertAfter = HWND_BOTTOM
		}
		_, _, _ = procSetWindowPos.Call(childHWND, insertAfter, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE|SWP_FRAMECHANGED)
	})
	return nil
}

// DetachChildView detaches childHWND from this window on the UI main thread.
func (w *Window) DetachChildView(childHWND uintptr) error {
	if childHWND == 0 {
		return errors.New("windows: child HWND must not be zero")
	}
	if w.HWND() == 0 {
		return ErrWindowClosed
	}
	w.app.dispatchMainSync(func() {
		_, _, _ = procSetParent.Call(childHWND, 0)
	})
	return nil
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
	var opErr error
	w.app.dispatchMainSync(func() {
		w.mu.Lock()
		root := w.dcompRootVisual
		wvVis := w.dcompWebVisual
		dev := w.dcompDevice
		closed := w.closed
		w.mu.Unlock()
		if closed {
			opErr = ErrWindowClosed
			return
		}
		if root == nil || dev == nil {
			opErr = errors.New("windows: DirectComposition is not active on this window")
			return
		}
		insertAbove := zOrder != core.NativeZOrderBelow
		var ref uintptr
		if wvVis != nil {
			ref = uintptr(unsafe.Pointer(wvVis))
		}
		if err := root.AddVisual(visual, insertAbove, ref); err != nil {
			opErr = err
			return
		}
		opErr = dev.Commit()
	})
	return opErr
}

// CommitComposition commits pending DirectComposition visual tree changes.
func (w *Window) CommitComposition() error {
	var opErr error
	w.app.dispatchMainSync(func() {
		w.mu.Lock()
		dev := w.dcompDevice
		closed := w.closed
		w.mu.Unlock()
		if closed {
			opErr = ErrWindowClosed
			return
		}
		if dev == nil {
			opErr = errors.New("windows: DirectComposition is not active on this window")
			return
		}
		opErr = dev.Commit()
	})
	return opErr
}

// Reload reloads the active document inside WebView2.
func (w *Window) Reload() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	wv := w.webView
	w.mu.Unlock()
	if wv == nil {
		return nil
	}
	w.app.dispatchMainAsync(func() {
		w.mu.Lock()
		if w.closed || w.webView != wv {
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		if err := wv.Reload(); err != nil {
			w.app.logger.Error("webview2_reload_failed", "window", w.id, "error", err.Error())
		}
	})
	return nil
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

	w.app.dispatchMainAsync(func() {
		_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(utf16Ptr(title))))
	})
}

// SetSize sets the inner (client) size in physical pixels (tao set_inner_size with a
// PhysicalSize). Logical sizes are converted by the caller with ScaleFactor.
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
	style := w.style
	exStyle := w.exStyle
	decorated := w.chrome.Decorated
	w.mu.Unlock()

	w.app.dispatchMainAsync(func() {
		// width/height are the physical client size (tao set_inner_size semantics).
		outerW, outerH := computeWindowOuterSize(width, height, style, exStyle, decorated, AttachedMenuBar(hwnd) != 0, getWindowDPI(hwnd))
		_, _, _ = procSetWindowPos.Call(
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

	w.app.dispatchMainSync(func() {
		_, _, _ = procSetWindowPos.Call(
			hwnd,
			0,
			uintptr(int32(x)), uintptr(int32(y)),
			0, 0,
			SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE,
		)
		w.mu.Lock()
		ctrl := w.controller
		w.mu.Unlock()
		if ctrl != nil {
			ctrl.NotifyParentWindowPositionChanged()
		}
	})
	return nil
}

// Show makes the native Win32 window visible and focuses it on the main thread.
func (w *Window) Show() error {
	return w.Focus()
}

// Focus shows the Win32 window, brings it to front, and gives it keyboard focus.
func (w *Window) Focus() error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.wantVis = true
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		if w.app != nil && w.app.smokeTest {
			_, _, _ = procShowWindow.Call(hwnd, SW_SHOWNOACTIVATE)
		} else {
			_, _, _ = procShowWindow.Call(hwnd, SW_SHOW)
			// tao set_focus: only a window that is not already in front
			// is forced, through force_window_active.
			if fg, _, _ := procGetForegroundWindow.Call(); fg != hwnd {
				forceWindowActive(hwnd)
			}
			_, _, _ = procSetFocus.Call(hwnd)
		}
		_, _, _ = procUpdateWindow.Call(hwnd)
		w.mu.Lock()
		ctrl := w.controller
		w.mu.Unlock()
		if ctrl != nil {
			_ = ctrl.PutIsVisible(true)
			w.resizeWebViewToClient()
		}
	})
	return nil
}

// Hide hides the Win32 window and pauses WebView2 visibility on the main thread.
func (w *Window) Hide() error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.wantVis = false
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		w.mu.Lock()
		ctrl := w.controller
		w.mu.Unlock()
		if ctrl != nil {
			_ = ctrl.PutIsVisible(false)
		}
		_, _, _ = procShowWindow.Call(hwnd, SW_HIDE)
	})
	return nil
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
	w.app.dispatchMainSync(func() {
		r1, _, _ := procIsWindowVisible.Call(hwnd)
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

	w.app.dispatchMainSync(func() {
		// Post, never send: WM_NCLBUTTONDOWN/HTCAPTION enters the modal move loop,
		// and StartDragging is invoked from inside the WebView2 WebMessageReceived
		// callback. Sending would run that nested loop inside the COM event handler
		// (WebView2 reentrancy) and block the caller until the mouse is released.
		// tao's drag_window posts the message with the cursor position too.
		var pt POINT
		_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		_, _, _ = procReleaseCapture.Call()
		_, _, _ = procPostMessageW.Call(hwnd, WM_NCLBUTTONDOWN, HTCAPTION, MakePointsLParam(pt.X, pt.Y))
	})
	return nil
}

// ToggleMaximize toggles maximized vs restored state on the Win32 window.
func (w *Window) ToggleMaximize() error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		zoomed, _, _ := procIsZoomed.Call(hwnd)
		if zoomed != 0 {
			_, _, _ = procShowWindow.Call(hwnd, SW_RESTORE)
		} else {
			_, _, _ = procShowWindow.Call(hwnd, SW_SHOWMAXIMIZED)
		}
	})
	return nil
}

// Minimize minimizes the Win32 window to the taskbar.
func (w *Window) Minimize() error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		_, _, _ = procShowWindow.Call(hwnd, SW_MINIMIZE)
	})
	return nil
}

// Unminimize restores a minimized Win32 window.
func (w *Window) Unminimize() error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		_, _, _ = procShowWindow.Call(hwnd, SW_RESTORE)
	})
	return nil
}

// Maximize maximizes the Win32 window.
func (w *Window) Maximize() error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		_, _, _ = procShowWindow.Call(hwnd, SW_SHOWMAXIMIZED)
	})
	return nil
}

// Unmaximize restores a maximized Win32 window.
func (w *Window) Unmaximize() error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		zoomed, _, _ := procIsZoomed.Call(hwnd)
		if zoomed != 0 {
			_, _, _ = procShowWindow.Call(hwnd, SW_RESTORE)
		}
	})
	return nil
}

// IsMaximized reports whether the Win32 window is currently maximized.
func (w *Window) IsMaximized() bool {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return false
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	var zoomed bool
	w.app.dispatchMainSync(func() {
		r1, _, _ := procIsZoomed.Call(hwnd)
		zoomed = r1 != 0
	})
	return zoomed
}

// IsMinimized reports whether the Win32 window is currently minimized.
func (w *Window) IsMinimized() bool {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return false
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	var iconic bool
	w.app.dispatchMainSync(func() {
		r1, _, _ := procIsIconic.Call(hwnd)
		iconic = r1 != 0
	})
	return iconic
}

// IsFullscreen reports whether the Win32 window is currently in fullscreen mode.
func (w *Window) IsFullscreen() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return false
	}
	return w.fullscreen
}

// SetFullscreen enters or exits borderless monitor fullscreen mode on Windows.
func (w *Window) SetFullscreen(fullscreen bool) error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	if w.fullscreen == fullscreen {
		w.mu.Unlock()
		return nil
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		if fullscreen {
			curStyle := getWindowLongStyle(hwnd)
			var curRect RECT
			_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&curRect)))
			savedPlacement, hasSavedPlacement := getWindowPlacement(hwnd)

			w.mu.Lock()
			w.savedStyle = curStyle
			w.savedRect = curRect
			w.savedPlacement = savedPlacement
			w.hasSavedPlacement = hasSavedPlacement
			w.fullscreen = true
			w.mu.Unlock()

			setWindowLongStyle(hwnd, ComputeFullscreenStyle(curStyle))
			setDwmFrameMargins(hwnd, MARGINS{})
			setDwmCornerPreference(hwnd, DWMWCP_DONOTROUND)

			var target RECT
			if mi, ok := getWindowMonitorInfo(hwnd); ok {
				target = mi.RcMonitor
			} else {
				cx, _, _ := procGetSystemMetrics.Call(SM_CXSCREEN)
				cy, _, _ := procGetSystemMetrics.Call(SM_CYSCREEN)
				target = RECT{Left: 0, Top: 0, Right: int32(cx), Bottom: int32(cy)}
			}
			_, _, _ = procSetWindowPos.Call(
				hwnd,
				HWND_TOP,
				uintptr(target.Left), uintptr(target.Top),
				uintptr(target.Right-target.Left), uintptr(target.Bottom-target.Top),
				SWP_FRAMECHANGED|SWP_NOACTIVATE,
			)
			markTaskbarFullscreenWindow(hwnd, true)
		} else {
			w.mu.Lock()
			savedStyle := w.savedStyle
			savedRect := w.savedRect
			savedPlacement := w.savedPlacement
			hasSavedPlacement := w.hasSavedPlacement
			if savedStyle == 0 {
				savedStyle = w.style
			}
			w.fullscreen = false
			w.hasSavedPlacement = false
			chrome := w.chrome
			w.mu.Unlock()

			setWindowLongStyle(hwnd, RestoreStyleAfterFullscreen(savedStyle, hasSavedPlacement))
			w.applyDwmChromeOnMain(hwnd, chrome)
			if hasSavedPlacement && setWindowPlacement(hwnd, &savedPlacement) {
				_, _, _ = procSetWindowPos.Call(
					hwnd,
					0,
					0, 0, 0, 0,
					SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER|SWP_FRAMECHANGED|SWP_NOACTIVATE,
				)
			} else {
				_, _, _ = procSetWindowPos.Call(
					hwnd,
					0,
					uintptr(savedRect.Left), uintptr(savedRect.Top),
					uintptr(savedRect.Right-savedRect.Left), uintptr(savedRect.Bottom-savedRect.Top),
					SWP_NOZORDER|SWP_FRAMECHANGED|SWP_NOACTIVATE,
				)
			}
			markTaskbarFullscreenWindow(hwnd, false)
		}
		w.resizeWebViewToClient()
	})
	return nil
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
	w.app.dispatchMainSync(func() {
		fg, _, _ := procGetForegroundWindow.Call()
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
	w.app.dispatchMainSync(func() {
		var rc RECT
		if ok, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok != 0 {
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
	w.app.dispatchMainSync(func() {
		var rc RECT
		if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok != 0 {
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
	w.app.dispatchMainSync(func() {
		pt := POINT{X: 0, Y: 0}
		if ok, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt))); ok != 0 {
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
	w.app.dispatchMainSync(func() {
		var rc RECT
		if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok != 0 {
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
	w.app.dispatchMainSync(func() {
		scale = ScaleFactorFromDPI(getWindowDPI(hwnd))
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

	w.app.dispatchMainSync(func() {
		var winRC RECT
		if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&winRC))); ok == 0 {
			return
		}
		winW := winRC.Right - winRC.Left
		winH := winRC.Bottom - winRC.Top
		var x, y int32
		if mi, ok := getWindowMonitorInfo(hwnd); ok {
			x, y = ComputeCenteredPosition(mi.RcWork.Left, mi.RcWork.Top, mi.RcWork.Right, mi.RcWork.Bottom, winW, winH)
		} else {
			cx, _, _ := procGetSystemMetrics.Call(SM_CXSCREEN)
			cy, _, _ := procGetSystemMetrics.Call(SM_CYSCREEN)
			x, y = ComputeCenteredPosition(0, 0, int32(cx), int32(cy), winW, winH)
		}
		_, _, _ = procSetWindowPos.Call(
			hwnd,
			0,
			uintptr(x), uintptr(y),
			0, 0,
			SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE,
		)
		w.notifyControllerMoved()
	})
	return nil
}

// SetResizable enables or disables user resizing of the Win32 window.
func (w *Window) SetResizable(resizable bool) error {
	return w.setChrome(func(c *WindowChrome) { c.Resizable = resizable })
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

	w.app.dispatchMainSync(func() {
		setDwmDarkMode(hwnd, darkVal)
		if redrawBG {
			_, _, _ = procInvalidateRect.Call(hwnd, 0, 1)
		}
	})
	return nil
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
	decorated := w.chrome.Decorated
	w.mu.Unlock()

	var darkVal uint32
	if dark {
		darkVal = 1
	}
	setDwmDarkMode(hwnd, darkVal)
	if redrawBG {
		_, _, _ = procInvalidateRect.Call(hwnd, 0, 1)
	}
	if changed {
		if decorated {
			_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_FRAMECHANGED)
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
	ctrl := w.controller
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		if ctrl != nil {
			w.applyController2BackgroundColorOnMain(ctrl)
		}
		_, _, _ = procInvalidateRect.Call(hwnd, 0, 1)
		_, _, _ = procUpdateWindow.Call(hwnd)
	})
	return nil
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

	var opErr error
	w.app.dispatchMainSync(func() {
		if clearIcon {
			opErr = w.applyIconHandleOnMain(0)
			return
		}
		opErr = w.applyIconRGBAOnMain(copied, width, height)
	})
	return opErr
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
	hIcon, err := createHICONFromRGBA(rgba, width, height)
	if err != nil {
		return err
	}
	if err := w.applyIconHandleOnMain(hIcon); err != nil {
		destroyHICON(hIcon)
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

	setWindowIconHandlesOnMain(hwnd, hIcon)
	if oldIcon != 0 && oldIcon != hIcon {
		destroyHICON(oldIcon)
	}
	return nil
}

// applyDwmChromeOnMain applies DWM frame margins and Windows 11 rounded corners
// for undecorated windows while preserving DirectComposition / WS_EX_NOREDIRECTIONBITMAP
// visuals, and resets them when native decorations are restored.
func (w *Window) applyDwmChromeOnMain(hwnd uintptr, chrome WindowChrome) {
	if hwnd == 0 {
		return
	}
	if !chrome.Decorated {
		if w.shadow && !w.transparent && (w.exStyle&WS_EX_NOREDIRECTIONBITMAP) == 0 {
			setDwmFrameMargins(hwnd, MARGINS{CyBottomHeight: 1})
		} else {
			setDwmFrameMargins(hwnd, MARGINS{})
		}
		setDwmCornerPreference(hwnd, DWMWCP_ROUND)
		return
	}
	setDwmFrameMargins(hwnd, MARGINS{})
	setDwmCornerPreference(hwnd, DWMWCP_DEFAULT)
}

// SetAlwaysOnTop sets whether the Win32 window stays above normal windows.
func (w *Window) SetAlwaysOnTop(alwaysOnTop bool) error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	zOrder := HWND_NOTOPMOST
	if alwaysOnTop {
		zOrder = HWND_TOPMOST
	}
	w.app.dispatchMainSync(func() {
		_, _, _ = procSetWindowPos.Call(hwnd, zOrder, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	})
	return nil
}

// SetDecorations enables or disables the native Win32 title bar and window frame chrome.
func (w *Window) SetDecorations(decorations bool) error {
	return w.setChrome(func(c *WindowChrome) { c.Decorated = decorations })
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
	_ = w.evalEvent(js)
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
	w.mu.Lock()
	ctrl := w.controller
	closed := w.closed
	w.mu.Unlock()
	if closed || ctrl == nil {
		return
	}
	_ = ctrl.MoveFocus(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
}

func (w *Window) notifyControllerMoved() {
	w.mu.Lock()
	ctrl := w.controller
	w.mu.Unlock()
	if ctrl != nil {
		ctrl.NotifyParentWindowPositionChanged()
	}
}

// evalEvent sends an event to the page. A page of another site gets it only if
// a capability allows it to listen. The page is looked at when the script is
// passed on, on the UI thread, because the window can have gone elsewhere since.
func (w *Window) evalEvent(js string) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	wv := w.webView
	w.mu.Unlock()
	if wv == nil {
		return nil // no page yet, nobody listens
	}

	w.app.dispatchMainAsync(func() {
		w.mu.Lock()
		live := !w.closed && w.webView == wv
		w.mu.Unlock()
		if !live || !w.mayReceiveEvents() {
			return
		}
		if err := wv.ExecuteScript(js); err != nil {
			w.app.logger.Error("eval_script_failed", "window", w.id, "error", err.Error())
		}
	})
	return nil
}

// mayReceiveEvents says in the log once per page that it gets no events.
func (w *Window) mayReceiveEvents() bool {
	page := w.shown.Load()
	if w.app.ipcGuard().MayReceiveEvents(page) {
		return true
	}
	if page != nil && w.warnedPage.Swap(page) != page {
		w.app.Logger().Warn("events_not_sent", "window", w.id, "origin", page.Origin,
			"error", "the page is not the application's own; a capability with \"remote\" and core:event:allow-listen lets it receive events")
	}
	return false
}

// pageCommitted records the page a navigation has just put into the window.
func (w *Window) pageCommitted(url string) {
	w.shown.Store(&ipc.PageCall{Window: w.id, Origin: ipc.OriginFromURL(url), PageURL: url, AppDocument: w.htmlDoc.Current()})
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
	wv := w.webView
	w.mu.Unlock()

	w.app.dispatchMainAsync(func() {
		w.mu.Lock()
		if w.closed || w.webView != wv {
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		if err := wv.ExecuteScript(js); err != nil {
			w.app.logger.Error("eval_script_failed", "window", w.id, "error", err.Error())
		}
	})
	return nil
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
	wv := w.webView
	w.mu.Unlock()

	w.app.dispatchMainAsync(func() {
		w.mu.Lock()
		if w.closed || w.webView != wv {
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		w.htmlDoc.Cancel()
		if err := wv.Navigate(rawURL); err != nil {
			w.app.logger.Error("load_url_failed", "window", w.id, "url", rawURL, "error", err.Error())
		}
	})
	return nil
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
	wv := w.webView
	w.mu.Unlock()

	w.app.dispatchMainAsync(func() {
		w.mu.Lock()
		if w.closed || w.webView != wv {
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		w.htmlDoc.Expect()
		if err := wv.NavigateToString(html); err != nil {
			w.htmlDoc.Failed()
			w.app.logger.Error("load_html_failed", "window", w.id, "error", err.Error())
		}
	})
	return nil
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
	contentTok       EventRegistrationToken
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
	contentH         uintptr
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

	w.app.dispatchMainAsync(func() {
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
		contentTok:  w.contentToken,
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
		contentH:      w.contentHandlerPtr,
		newWinH:       w.newWinHandlerPtr,
		dlStartH:      w.dlStartHandlerPtr,
		procFailedH:   w.procFailedHandlerPtr,
		closeReqH:     w.closeReqHandlerPtr,
		fullScreenH:   w.fullScreenHandlerPtr,
		cursorH:       w.cursorHandlerPtr,
	}
	if s := w.starting; s != nil {
		// Closed while the start scripts are being registered. The fields above
		// have only what the window itself holds by then.
		s.hwnd, s.customIcon = res.hwnd, res.customIcon
		s.compCtrl, s.cursorTok, s.cursorH = res.compCtrl, res.cursorTok, res.cursorH
		s.dcompDevice, s.dcompTarget = res.dcompDevice, res.dcompTarget
		s.dcompRootVisual, s.dcompWebVisual = res.dcompRootVisual, res.dcompWebVisual
		res = *s
		w.starting = nil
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
	w.contentHandlerPtr = 0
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
		if res.contentTok.Value != 0 {
			res.wv.RemoveContentLoading(res.contentTok)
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
		comRelease(ptrFromUintptr(res.msgH))
	}
	if res.resH != 0 {
		comRelease(ptrFromUintptr(res.resH))
	}
	if res.navH != 0 {
		comRelease(ptrFromUintptr(res.navH))
	}
	if res.navStartH != 0 {
		comRelease(ptrFromUintptr(res.navStartH))
	}
	if res.contentH != 0 {
		comRelease(ptrFromUintptr(res.contentH))
	}
	if res.newWinH != 0 {
		comRelease(ptrFromUintptr(res.newWinH))
	}
	if res.dlStartH != 0 {
		comRelease(ptrFromUintptr(res.dlStartH))
	}
	if res.procFailedH != 0 {
		comRelease(ptrFromUintptr(res.procFailedH))
	}
	if res.closeReqH != 0 {
		comRelease(ptrFromUintptr(res.closeReqH))
	}
	if res.fullScreenH != 0 {
		comRelease(ptrFromUintptr(res.fullScreenH))
	}
	if res.compCtrl != nil {
		if res.cursorTok.Value != 0 {
			res.compCtrl.RemoveCursorChanged(res.cursorTok)
		}
		_ = res.compCtrl.PutRootVisualTarget(0)
		res.compCtrl.Release()
	}
	if res.cursorH != 0 {
		comRelease(ptrFromUintptr(res.cursorH))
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
			_, _, _ = procDestroyWindow.Call(res.hwnd)
		}
	}
	if res.customIcon != 0 {
		destroyHICON(res.customIcon)
	}
}

func (a *App) createWindowOnMain(opts core.WindowOptions) (*Window, error) {
	style := ComputeWindowStyle(struct {
		Resizable   bool
		HiddenTitle bool
	}{
		Resizable:   opts.Resizable,
		HiddenTitle: opts.HiddenTitle,
	})
	chrome := WindowChrome{
		Decorated:   opts.HasDecorations(),
		Resizable:   opts.Resizable,
		Maximizable: opts.IsMaximizable(),
		Minimizable: opts.IsMinimizable(),
	}
	style = ComputeChromeStyle(style, chrome) | WS_CLIPCHILDREN
	screenW, _, _ := procGetSystemMetrics.Call(SM_CXSCREEN)
	screenH, _, _ := procGetSystemMetrics.Call(SM_CYSCREEN)
	exStyle, _, _ := ComputeCreateWindowParams(a.smokeTest, opts.Width, opts.Height, int(screenW), int(screenH))
	if opts.SkipTaskbar {
		exStyle |= WS_EX_TOOLWINDOW
	}
	// The process is per-monitor DPI aware, so CreateWindowExW takes physical pixels.
	// Window options are logical; scale them by the DPI the window will open on.
	// The menu bar is attached after creation, which grows the frame to match.
	createDPI := getSystemDPI()
	physW := LogicalToPhysical(opts.Width, createDPI)
	physH := LogicalToPhysical(opts.Height, createDPI)
	outerW, outerH := computeWindowOuterSize(physW, physH, style, exStyle, chrome.Decorated, false, createDPI)
	if outerW <= 0 {
		outerW = int32(physW)
	}
	if outerH <= 0 {
		outerH = int32(physH)
	}
	_, x, y := ComputeCreateWindowParams(a.smokeTest, int(outerW), int(outerH), int(screenW), int(screenH))

	hInst := getModuleHandle()
	classNamePtr := utf16Ptr(gouriWindowClassName)
	titlePtr := utf16Ptr(opts.Title)
	hwnd, _, lastErr := procCreateWindowExW.Call(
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
	if hwnd == 0 || !isValidWindow(hwnd) {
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
		style:      style,
		exStyle:    exStyle,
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
		chrome:               chrome,
		closable:             true,
		hwnd:                 hwnd,
	}

	hwndRegistryMu.Lock()
	hwndWindows[hwnd] = w
	hwndRegistryMu.Unlock()

	setDwmDarkMode(hwnd, darkVal)
	a.mu.RLock()
	defaultIcon := append([]byte(nil), a.defaultIcon...)
	a.mu.RUnlock()
	if len(defaultIcon) > 0 {
		if err := w.applyIconBytesOnMain(defaultIcon); err != nil {
			a.logger.Warn("window_icon_apply_failed", "window", w.id, "error", err.Error())
		}
	}
	if !chrome.Decorated {
		w.applyDwmChromeOnMain(hwnd, chrome)
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_FRAMECHANGED)
	}

	// GetDpiForSystem can be stale (scale changed since sign-in) or differ from the
	// monitor the window landed on; re-apply the logical size at the window's DPI.
	if winDPI := getWindowDPI(hwnd); winDPI != createDPI {
		ow, oh := computeWindowOuterSize(LogicalToPhysical(opts.Width, winDPI), LogicalToPhysical(opts.Height, winDPI), style, exStyle, chrome.Decorated, false, winDPI)
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(ow), uintptr(oh), SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE)
	}

	// Menu bars (App.SetMenu and plugin menus attached by the created hook) take
	// their height out of the client area; grow the frame so the requested client
	// size still holds, as AdjustWindowRectEx(bMenu=TRUE) would.
	var before RECT
	_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&before)))
	a.applyCoreMenuOnMain(w)
	notifyWindowCreated(hwnd, w.id)
	var after RECT
	_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&after)))
	if dh := (before.Bottom - before.Top) - (after.Bottom - after.Top); dh > 0 {
		var wr RECT
		_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(wr.Right-wr.Left), uintptr(wr.Bottom-wr.Top+dh), SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE)
	}

	if opts.AlwaysOnTop {
		_ = w.SetAlwaysOnTop(true)
	}

	if opts.IsVisible() || a.smokeTest {
		if a.smokeTest {
			_, _, _ = procShowWindow.Call(hwnd, SW_SHOWNOACTIVATE)
		} else {
			_, _, _ = procShowWindow.Call(hwnd, SW_SHOWNORMAL)
		}
		_, _, _ = procUpdateWindow.Call(hwnd)
		if opts.Fullscreen {
			_ = w.SetFullscreen(true)
		}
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
		w.app.dispatchMainAsync(func() {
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

	if !isValidWindow(hwnd) {
		err := fmt.Errorf("windows: parent HWND 0x%x is not a valid window before CreateCoreWebView2Controller", hwnd)
		w.app.logger.Error("webview2_invalid_hwnd", "window", w.id, "hwnd", fmt.Sprintf("0x%x", hwnd))
		if w.app.smokeTest {
			w.app.setRunErr(err)
			w.app.Quit()
		}
		return
	}

	if (wantVis || w.app.smokeTest) && !isWindowVisible(hwnd) {
		_, _, _ = procSetWindowPos.Call(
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

	handler := newControllerCompletedHandler(func(hr uintptr, ctrl *ICoreWebView2Controller) {
		if !SucceededHRESULT(hr) || ctrl == nil {
			w.mu.Lock()
			closed := w.closed
			w.mu.Unlock()
			if IsHarmlessControllerAbort(hr, closed) {
				return
			}
			sessID, hasSess := getCurrentSessionID()
			err := fmt.Errorf("windows: CreateCoreWebView2Controller callback failed: HRESULT 0x%08x (hwnd=0x%x isWindow=%v isVisible=%v hwndTid=%d curTid=%d session=%d)",
				uint32(hr), hwnd, isValidWindow(hwnd), isWindowVisible(hwnd), getWindowThreadID(hwnd), getCurrentThreadID(), sessID)
			w.app.logger.Error("webview2_controller_failed",
				"window", w.id,
				"error", err.Error(),
				"hwnd", fmt.Sprintf("0x%x", hwnd),
				"isWindow", isValidWindow(hwnd),
				"isVisible", isWindowVisible(hwnd),
				"hwndThreadId", getWindowThreadID(hwnd),
				"curThreadId", getCurrentThreadID(),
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
	defer comRelease(ptrFromUintptr(handler))

	if err := env.CreateCoreWebView2Controller(hwnd, handler); err != nil {
		w.app.logger.Error("webview2_create_controller_failed",
			"window", w.id,
			"hwnd", fmt.Sprintf("0x%x", hwnd),
			"isWindow", isValidWindow(hwnd),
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

	dev, err := createDCompositionDevice()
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

	handler := newCompositionControllerCompletedHandler(func(hr uintptr, compCtrl *ICoreWebView2CompositionController) {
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

		cursorHandlerPtr := newCOMHandler(IIDCoreWebView2CursorChangedEventHandler, func(_, _ uintptr) uintptr {
			w.syncCompositionCursorOnMain()
			return HRESULT_S_OK
		})
		cursorTok, curErr := compCtrl.AddCursorChanged(cursorHandlerPtr)
		if curErr != nil {
			comRelease(ptrFromUintptr(cursorHandlerPtr))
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
				comRelease(ptrFromUintptr(cursorHandlerPtr))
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
	defer comRelease(ptrFromUintptr(handler))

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

func (w *Window) getCompositionController() *ICoreWebView2CompositionController {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	return w.compController
}

func (w *Window) handleCompositionMouseMessage(hwnd, msg, wParam, lParam uintptr) (uintptr, bool) {
	compCtrl := w.getCompositionController()
	if compCtrl == nil {
		return 0, false
	}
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
			_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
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
		_, _, _ = procSetCapture.Call(hwnd)
	}
	_ = compCtrl.SendMouseInput(ev.Kind, ev.VirtualKeys, ev.MouseData, ev.Point)
	if ev.IsButtonUp && ev.VirtualKeys&coreWebView2MouseButtonsMask == 0 {
		if captured, _, _ := procGetCapture.Call(); captured == hwnd {
			_, _, _ = procReleaseCapture.Call()
		}
	}
	return ev.RetVal, true
}

func (w *Window) handleCompositionSetCursor(hwnd, lParam uintptr) bool {
	if uint16(lParam&0xFFFF) != HTCLIENT {
		return false
	}
	compCtrl := w.getCompositionController()
	if compCtrl == nil {
		return false
	}
	hCursor, err := compCtrl.GetCursor()
	if err != nil || hCursor == 0 {
		return false
	}
	_, _, _ = procSetCursor.Call(hCursor)
	return true
}

func (w *Window) syncCompositionCursorOnMain() {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 || w.compController == nil {
		w.mu.Unlock()
		return
	}
	hwnd := w.hwnd
	compCtrl := w.compController
	w.mu.Unlock()

	hCursor, err := compCtrl.GetCursor()
	if err != nil || hCursor == 0 {
		return
	}
	var pt POINT
	if ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	if ok, _, _ := procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	var rc RECT
	if ok, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok == 0 {
		return
	}
	if pt.X >= rc.Left && pt.X < rc.Right && pt.Y >= rc.Top && pt.Y < rc.Bottom {
		_, _, _ = procSetCursor.Call(hCursor)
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

	resHandlerPtr := newWebResourceRequestedHandler(func(_ *ICoreWebView2, args *ICoreWebView2WebResourceRequestedEventArgs) {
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
		msgHandlerPtr = newWebMessageReceivedHandler(func(_ *ICoreWebView2, args *ICoreWebView2WebMessageReceivedEventArgs) {
			w.onWebMessageReceived(args)
		})
		var mErr error
		msgTok, mErr = wv.AddWebMessageReceived(msgHandlerPtr)
		if mErr != nil {
			w.app.logger.Error("webview2_add_message_handler_failed", "window", w.id, "error", mErr.Error())
		}
	}

	navStartHandlerPtr := newCOMHandler(IIDCoreWebView2NavigationStartingEventHandler, func(_ uintptr, argsPtr uintptr) uintptr {
		if argsPtr != 0 {
			args := (*ICoreWebView2NavigationStartingEventArgs)(ptrFromUintptr(argsPtr))
			w.onNavigationStarting(args)
		}
		return HRESULT_S_OK
	})
	// ContentLoading is raised when a navigation replaced the document, before
	// any script of the new document runs.
	contentHandlerPtr := newCOMHandler(IIDCoreWebView2ContentLoadingEventHandler, func(_ uintptr, argsPtr uintptr) uintptr {
		if argsPtr != 0 {
			w.htmlDoc.Committed((*ICoreWebView2ContentLoadingEventArgs)(ptrFromUintptr(argsPtr)).GetNavigationId())
			w.pageCommitted(wv.GetSource())
		}
		return HRESULT_S_OK
	})
	contentTok, clErr := wv.AddContentLoading(contentHandlerPtr)
	if clErr != nil {
		w.app.logger.Error("webview2_add_content_loading_handler_failed", "window", w.id, "error", clErr.Error())
	}
	navStartTok, nsErr := wv.AddNavigationStarting(navStartHandlerPtr)
	if nsErr != nil {
		w.app.logger.Error("webview2_add_nav_starting_handler_failed", "window", w.id, "error", nsErr.Error())
	}

	newWinHandlerPtr := newCOMHandler(IIDCoreWebView2NewWindowRequestedEventHandler, func(_ uintptr, argsPtr uintptr) uintptr {
		if argsPtr != 0 {
			args := (*ICoreWebView2NewWindowRequestedEventArgs)(ptrFromUintptr(argsPtr))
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
		dlStartHandlerPtr = newCOMHandler(IIDCoreWebView2DownloadStartingEventHandler, func(_ uintptr, argsPtr uintptr) uintptr {
			if argsPtr != 0 {
				args := (*ICoreWebView2DownloadStartingEventArgs)(ptrFromUintptr(argsPtr))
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

	navHandlerPtr := newNavigationCompletedHandler(func(_ *ICoreWebView2, args *ICoreWebView2NavigationCompletedEventArgs) {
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
	procFailedHandlerPtr := newProcessFailedHandler(func(_ *ICoreWebView2) {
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
	closeReqHandlerPtr := newWindowCloseRequestedHandler(func() {
		if hwnd := w.HWND(); hwnd != 0 {
			_, _, _ = procPostMessageW.Call(hwnd, WM_CLOSE, 0, 0)
		}
	})
	closeReqTok, crErr := wv.AddWindowCloseRequested(closeReqHandlerPtr)
	if crErr != nil {
		w.app.logger.Error("webview2_add_window_close_requested_failed", "window", w.id, "error", crErr.Error())
	}
	fullScreenHandlerPtr := newContainsFullScreenElementChangedHandler(func(sender *ICoreWebView2) {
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
	initScripts := ipc.DocumentStartScripts(w.app.ipcGuard().BootstrapPolicy(), w.id, ipcDisabled, BuildInitScripts(w.id, extraScripts), extraScripts)
	res := windowCOMResources{
		ctrl:          ctrl,
		wv:            wv,
		msgTok:        msgTok,
		resTok:        resTok,
		navTok:        navTok,
		navStartTok:   navStartTok,
		contentTok:    contentTok,
		newWinTok:     newWinTok,
		dlStartTok:    dlStartTok,
		procFailedTok: procFailedTok,
		closeReqTok:   closeReqTok,
		fullScreenTok: fullScreenTok,
		msgH:          msgHandlerPtr,
		resH:          resHandlerPtr,
		navH:          navHandlerPtr,
		navStartH:     navStartHandlerPtr,
		contentH:      contentHandlerPtr,
		newWinH:       newWinHandlerPtr,
		dlStartH:      dlStartHandlerPtr,
		procFailedH:   procFailedHandlerPtr,
		closeReqH:     closeReqHandlerPtr,
		fullScreenH:   fullScreenHandlerPtr,
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		cleanupWin32AndCOM(res, false)
		return
	}
	w.starting = &res
	w.mu.Unlock()

	// The window shows its first page when all scripts are registered: a page that
	// starts to load earlier may run without them, and so without the bridge.
	// Until then the calls of the application wait in the pending fields.
	left := len(initScripts)
	if left == 0 {
		w.showFirstPageOnMain(schemes, 0)
		return
	}
	closed := func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.closed
	}
	registered := func(err error) {
		if err != nil && !closed() {
			w.app.logger.Error("webview2_add_init_script_failed", "window", w.id, "error", err.Error())
		}
		if left--; left == 0 {
			w.showFirstPageOnMain(schemes, len(initScripts))
		}
	}
	wv.AddRef() // closing the window releases the webview, also during the loop
	defer wv.Release()
	for _, script := range initScripts {
		if closed() {
			return
		}
		if err := wv.AddScriptToExecuteOnDocumentCreated(script, registered); err != nil {
			registered(err)
		}
	}
}

// showFirstPageOnMain gives the finished webview to the window and loads what the
// application asked for in the meantime. It does nothing for a closed window.
func (w *Window) showFirstPageOnMain(schemes []string, scripts int) {
	w.mu.Lock()
	if w.closed || w.starting == nil {
		w.mu.Unlock()
		return
	}
	res := *w.starting
	w.starting = nil
	ctrl, wv := res.ctrl, res.wv
	w.controller = ctrl
	w.webView = wv
	w.msgToken = res.msgTok
	w.resToken = res.resTok
	w.navToken = res.navTok
	w.navStartToken = res.navStartTok
	w.contentToken = res.contentTok
	w.newWinToken = res.newWinTok
	w.dlStartToken = res.dlStartTok
	w.procFailedToken = res.procFailedTok
	w.closeReqToken = res.closeReqTok
	w.fullScreenToken = res.fullScreenTok
	w.msgHandlerPtr = res.msgH
	w.resHandlerPtr = res.resH
	w.navHandlerPtr = res.navH
	w.navStartHandlerPtr = res.navStartH
	w.contentHandlerPtr = res.contentH
	w.newWinHandlerPtr = res.newWinH
	w.dlStartHandlerPtr = res.dlStartH
	w.procFailedHandlerPtr = res.procFailedH
	w.closeReqHandlerPtr = res.closeReqH
	w.fullScreenHandlerPtr = res.fullScreenH
	pendingURL := w.pendingURL
	pendingHTML := w.pendingHTML
	hasPendingHTML := w.hasPendingHTML
	pendingEvals := w.pendingEvals
	w.pendingURL = ""
	w.pendingHTML = ""
	w.hasPendingHTML = false
	w.pendingEvals = nil
	wantVis := w.wantVis
	hwnd := w.hwnd
	w.mu.Unlock()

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
	if visErr := ctrl.PutIsVisible(wantVis || w.app.smokeTest); visErr != nil {
		w.app.logger.Error("webview2_put_visible_failed", "window", w.id, "error", visErr.Error())
	}
	// The parent usually received WM_SETFOCUS before the controller existed (the
	// window is shown while the controller is created asynchronously), so forward
	// the focus it already holds now, as wry does for a focused webview.
	if hwnd := w.HWND(); hwnd != 0 {
		if focus, _, _ := procGetFocus.Call(); focus == hwnd {
			w.moveFocusToWebView()
		}
	}

	if w.app.traceLifecycle() {
		w.app.logger.Info("webview2_controller_ready",
			"window", w.id,
			"pendingURL", pendingURL,
			"hasPendingHTML", hasPendingHTML,
			"initScripts", scripts,
			"schemes", schemes,
		)
	}

	if hasPendingHTML {
		if w.app.traceLifecycle() {
			w.app.logger.Info("webview2_navigating", "window", w.id, "mode", "html", "bytes", len(pendingHTML))
		}
		w.htmlDoc.Expect()
		if err := wv.NavigateToString(pendingHTML); err != nil {
			w.htmlDoc.Failed()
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
	w.mu.Lock()
	hwnd := w.hwnd
	ctrl := w.controller
	closed := w.closed
	w.mu.Unlock()
	if closed || hwnd == 0 || ctrl == nil {
		return
	}
	var rc RECT
	_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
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

	// The address of the document that sent the message.
	pageURL := args.GetSource()
	call := ipc.PageCall{Window: w.id, Origin: ipc.OriginFromURL(pageURL), PageURL: pageURL, AppDocument: w.htmlDoc.Current()}

	if w.tryHandleMainThreadWindowIPC(raw, call) {
		return
	}
	go w.handleNativeIPCMessage(raw, call)
}

func (w *Window) onNavigationStarting(args *ICoreWebView2NavigationStartingEventArgs) {
	if args == nil || w.app == nil {
		return
	}
	navURL := args.GetUri()
	// Before the hook: a load it refuses has started too, and never commits.
	w.htmlDoc.Started(args.GetNavigationId(), isHTMLStringURL(navURL))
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
	stateH = newCOMHandler(IIDCoreWebView2StateChangedEventHandler, func(_, _ uintptr) uintptr {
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
			comRelease(ptrFromUintptr(stateH))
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
			comRelease(ptrFromUintptr(stateH))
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

// authorizeNativeIPC decides whether a message is a call the page may make.
func (w *Window) authorizeNativeIPC(raw []byte, call ipc.PageCall) (core.InvokeRequest, error) {
	var req core.InvokeRequest
	_ = json.Unmarshal(raw, &req)
	if err := invokekey.CheckMessage(raw); err != nil {
		return req, fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return req, w.authorizeIPC(call, req.Cmd)
}

// authorizeIPC decides whether the page may call cmd in this window.
func (w *Window) authorizeIPC(call ipc.PageCall, cmd string) error {
	if w.disableIPC {
		return fmt.Errorf("%s: ipc permission denied: ipc disabled for window %q", ipc.ErrCodePermissionDenied, w.id)
	}
	if err := w.app.ipcGuard().Authorize(call, cmd); err != nil {
		return fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return nil
}

func (w *Window) tryHandleMainThreadWindowIPC(raw []byte, call ipc.PageCall) bool {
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
	if _, authErr := w.authorizeNativeIPC(raw, call); authErr != nil {
		w.app.logger.Warn("ipc_permission_denied", "window", w.id, "origin", call.Origin, "cmd", req.Cmd, "error", authErr.Error())
		w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
		return true
	}
	resp, _ := w.app.handleBuiltinWindowCommand(w, req)
	w.resolveIPC(resp)
	return true
}

func (w *Window) handleNativeIPCMessage(raw []byte, call ipc.PageCall) {
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	if evalJS, handled := w.app.ipcResponses.ServeMessage(raw); handled {
		if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
			w.app.logger.Error("ipc_eval_error", "window", w.id, "error", err.Error())
		}
		return
	}
	if req, authErr := w.authorizeNativeIPC(raw, call); authErr != nil {
		w.app.logger.Warn("ipc_permission_denied", "window", w.id, "origin", call.Origin, "cmd", req.Cmd, "error", authErr.Error())
		if req.ID != "" {
			w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
		}
		return
	}

	w.dispatchIPCMessage(w.app.ipcGuard().Context(context.Background(), call), raw)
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
			if inflight, claimed := w.app.directInflight.Claim(w.id, meta.ID, meta.Cmd, ipc.OriginFromContext(ctx)); claimed {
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

func (w *Window) handleDirectIPCEntry(ctx context.Context, rawURL string, reqHeaders map[string]string, reqBody []byte, from ipc.DirectIPCCaller) (entry ipc.ResponseEntry) {
	defer func() {
		if r := recover(); r != nil {
			if w.app != nil {
				w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
			}
			entry = directErrorEntry(fmt.Sprintf("%s: handler panic: %v", ipc.ErrCodeHandlerPanic, r))
		}
	}()

	parsed, _, parseErr := ipc.ParseDirectIPCRequest(rawURL, reqHeaders, reqBody)
	if parseErr != nil {
		return directErrorEntry(parseErr.Error())
	}

	call := ipc.PageCall{Window: w.id, Origin: from.Origin, PageURL: from.PageURL}
	if authErr := w.authorizeIPC(call, parsed.Cmd); authErr != nil {
		if w.app != nil {
			w.app.Logger().Warn("ipc_permission_denied", "window", w.id, "origin", from.Origin, "cmd", parsed.Cmd, "error", authErr.Error())
		}
		return directErrorEntry(authErr.Error())
	}

	if ctx == nil {
		ctx = context.Background()
	}
	return w.app.dispatchDirectIPCEntry(w.app.ipcGuard().Context(ctx, call), w, parsed)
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
	win         *Window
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

func (t *webView2SchemeTask) windowContext(ctx context.Context) context.Context {
	if t.win == nil {
		return ctx
	}
	return ipc.WithSchemeWindow(t.win.app.ipcGuard().SchemeContext(ctx), t.win.shown.Load(), t.win.disableIPC)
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
			stream = shCreateMemStream(payload)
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

	t.app.dispatchMainAsync(complete)
	return nil
}

func (t *webView2SchemeTask) Fail(err error) {
	msg := "scheme task failed"
	if err != nil {
		msg = err.Error()
	}
	_ = t.Respond(500, map[string]string{
		"Content-Type":                "text/plain; charset=utf-8",
	}, []byte(msg))
}

// serveDirectIPC answers a request for /__ipc__/<cmd>. The command runs on its
// own goroutine; exactly one of respond and fail is called.
func (w *Window) serveDirectIPC(method, rawURL string, headers map[string]string, body []byte, bodyErr error, respond func(int, map[string]string, []byte), fail func(error)) {
	if strings.EqualFold(method, http.MethodOptions) {
		respond(ipc.FormatDirectIPCOptions(ipc.RequestHeader(headers, "Origin")))
		return
	}
	if bodyErr != nil {
		respond(ipc.FormatDirectIPCError(method, ipc.RequestHeader(headers, "Origin"), ipc.ErrCodeInvalidArgs+": "+bodyErr.Error()))
		return
	}
	from, refusal := ipc.CheckDirectIPCCaller(method, rawURL, headers, body)
	if refusal != nil {
		w.app.logger.Warn("ipc_request_refused", "window", w.id, "origin", ipc.RequestHeader(headers, "Origin"), "url", rawURL, "error", refusal.Error())
		respond(refusal.Response(method))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	var inflightCall *ipc.DirectInflightCall
	if w.app.directInflight != nil {
		if cmdMeta, reqIDMeta := ipc.ExtractDirectIPCMeta(rawURL, headers); cmdMeta != "" && reqIDMeta != "" {
			inflightCall = w.app.directInflight.Begin(w.id, reqIDMeta, cmdMeta, from.Origin, cancel)
		}
	}
	go func() {
		defer cancel()
		entry := w.handleDirectIPCEntry(ctx, rawURL, headers, body, from)
		if inflightCall != nil && !w.app.directInflight.Complete(inflightCall, entry) {
			fail(context.Canceled)
			return
		}
		respond(ipc.FormatDirectIPCResponse(method, from.Origin, entry))
	}()
}

func requestHeaders(req *ICoreWebView2WebResourceRequest) map[string]string {
	hdrs := req.GetHeaders()
	if hdrs == nil {
		return nil
	}
	defer hdrs.Release()
	return hdrs.ToMap()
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
		status, hdrs, respBody, handled := w.app.ipcResponses.ServeHTTPResponse(method, rawURL, requestHeaders(req))
		if handled {
			deferral, defErr := args.GetDeferral()
			if defErr != nil {
				w.app.logger.Error("webview2_get_deferral_failed", "url", rawURL, "error", defErr.Error())
				return
			}
			args.AddRef()
			task := &webView2SchemeTask{
			win: w,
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
		headers := requestHeaders(req)
		var body []byte
		var bodyErr error
		if !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodHead) && !strings.EqualFold(method, http.MethodOptions) {
			if content := req.GetContent(); content != nil {
				body, bodyErr = content.ReadAll(DefaultMaxRequestBodyBytes)
				content.Release()
			}
		}
		deferral, defErr := args.GetDeferral()
		if defErr != nil {
			w.app.logger.Error("webview2_get_deferral_failed", "url", rawURL, "error", defErr.Error())
			return
		}
		args.AddRef()
		task := &webView2SchemeTask{
			win: w,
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
		respond := func(status int, headers map[string]string, body []byte) { _ = task.respondOwned(status, headers, body) }
		w.serveDirectIPC(method, rawURL, headers, body, bodyErr, respond, task.Fail)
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
	headers := requestHeaders(req)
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
			win: w,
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
		}, []byte(bodyErr.Error()))
		return
	}
	handler.StartURLSchemeTask(task)
}

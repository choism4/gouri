//go:build windows

package windows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"sync"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// ErrWindowClosed is returned when operating on a closed Window.
var ErrWindowClosed = errors.New("windows: window is closed")

var _ core.Window = (*Window)(nil)

// Window implements core.Window backed by a Win32 HWND + WebView2 controller.
type Window struct {
	id        string
	app       *App
	style     uint32
	exStyle   uint32
	minWidth  int
	minHeight int
	wantVis   bool

	mu                sync.Mutex
	closed            bool
	focused           bool
	hasFocusState     bool
	fullscreen        bool
	resizable         bool
	savedStyle        uint32
	savedRect         RECT
	hwnd              uintptr
	controller     *ICoreWebView2Controller
	webView        *ICoreWebView2
	msgToken       EventRegistrationToken
	resToken       EventRegistrationToken
	navToken       EventRegistrationToken
	msgHandlerPtr  uintptr
	resHandlerPtr  uintptr
	navHandlerPtr  uintptr
	pendingURL     string
	pendingHTML    string
	hasPendingHTML bool
	pendingEvals   []string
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

// SetSize resizes the Win32 window client area on the main thread.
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
	w.mu.Unlock()

	w.app.dispatchMainAsync(func() {
		outerW, outerH := computeOuterWindowSize(width, height, style, exStyle)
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

// SetPosition moves the Win32 window frame origin to (x, y) on the main thread.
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
			_, _, _ = procSetForegroundWin.Call(hwnd)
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
		_, _, _ = procReleaseCapture.Call()
		_, _, _ = procSendMessageW.Call(hwnd, WM_NCLBUTTONDOWN, HTCAPTION, 0)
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

			w.mu.Lock()
			w.savedStyle = curStyle
			w.savedRect = curRect
			w.fullscreen = true
			w.mu.Unlock()

			borderless := (curStyle &^ uint32(WS_OVERLAPPEDWINDOW)) | WS_POPUP
			setWindowLongStyle(hwnd, borderless)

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
		} else {
			w.mu.Lock()
			savedStyle := w.savedStyle
			savedRect := w.savedRect
			if savedStyle == 0 {
				savedStyle = w.style
			}
			w.fullscreen = false
			w.mu.Unlock()

			setWindowLongStyle(hwnd, savedStyle)
			_, _, _ = procSetWindowPos.Call(
				hwnd,
				0,
				uintptr(savedRect.Left), uintptr(savedRect.Top),
				uintptr(savedRect.Right-savedRect.Left), uintptr(savedRect.Bottom-savedRect.Top),
				SWP_NOZORDER|SWP_FRAMECHANGED|SWP_NOACTIVATE,
			)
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

// InnerSize returns the client area width and height of the Win32 window.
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

// OuterSize returns the full window frame width and height of the Win32 window.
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

// InnerPosition returns the client area origin in screen coordinates.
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

// OuterPosition returns the outer window frame origin in screen coordinates.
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

// ScaleFactor returns the display DPI scale factor for the Win32 window.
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
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.resizable = resizable
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		curStyle := getWindowLongStyle(hwnd)
		nextStyle := ComputeNextResizableStyle(curStyle, resizable)
		w.mu.Lock()
		w.style = nextStyle
		w.mu.Unlock()
		setWindowLongStyle(hwnd, nextStyle)
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_FRAMECHANGED)
	})
	return nil
}

// SetMinSize updates the minimum track size enforced in WM_GETMINMAXINFO.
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
	w.mu.Unlock()
	return nil
}

// SetTheme configures the Windows DWM dark/light title bar attribute ("dark", "light", or "").
func (w *Window) SetTheme(theme string) error {
	darkVal, _, err := NormalizeWindowTheme(theme)
	if err != nil {
		return err
	}
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		setDwmDarkMode(hwnd, darkVal)
	})
	return nil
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
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	resizable := w.resizable
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		curStyle := getWindowLongStyle(hwnd)
		nextStyle := ComputeNextDecorationsStyle(curStyle, decorations, resizable)
		w.mu.Lock()
		w.style = nextStyle
		w.mu.Unlock()
		setWindowLongStyle(hwnd, nextStyle)
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_FRAMECHANGED)
		w.resizeWebViewToClient()
	})
	return nil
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
}

func (w *Window) notifyControllerMoved() {
	w.mu.Lock()
	ctrl := w.controller
	w.mu.Unlock()
	if ctrl != nil {
		ctrl.NotifyParentWindowPositionChanged()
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
		if err := wv.NavigateToString(html); err != nil {
			w.app.logger.Error("load_html_failed", "window", w.id, "error", err.Error())
		}
	})
	return nil
}

// Close closes the WebView2 controller, destroys the Win32 window, and releases COM objects.
func (w *Window) Close() error {
	hwnd, ctrl, wv, msgTok, resTok, navTok, msgH, resH, navH, shouldCleanup := w.detachResources()
	if !shouldCleanup {
		return nil
	}

	remaining := w.app.removeWindow(w)

	w.app.dispatchMainAsync(func() {
		cleanupWin32AndCOM(hwnd, ctrl, wv, msgTok, resTok, navTok, msgH, resH, navH, true)
	})
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
	return nil
}

func (w *Window) cleanupFromDestroy() {
	hwnd, ctrl, wv, msgTok, resTok, navTok, msgH, resH, navH, shouldCleanup := w.detachResources()
	if !shouldCleanup {
		return
	}
	remaining := w.app.removeWindow(w)
	cleanupWin32AndCOM(hwnd, ctrl, wv, msgTok, resTok, navTok, msgH, resH, navH, false)
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
}

func (w *Window) detachResources() (
	hwnd uintptr,
	ctrl *ICoreWebView2Controller,
	wv *ICoreWebView2,
	msgTok EventRegistrationToken,
	resTok EventRegistrationToken,
	navTok EventRegistrationToken,
	msgH uintptr,
	resH uintptr,
	navH uintptr,
	shouldCleanup bool,
) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, nil, nil, EventRegistrationToken{}, EventRegistrationToken{}, EventRegistrationToken{}, 0, 0, 0, false
	}
	w.closed = true
	hwnd = w.hwnd
	ctrl = w.controller
	wv = w.webView
	msgTok = w.msgToken
	resTok = w.resToken
	navTok = w.navToken
	msgH = w.msgHandlerPtr
	resH = w.resHandlerPtr
	navH = w.navHandlerPtr
	w.hwnd = 0
	w.controller = nil
	w.webView = nil
	w.msgHandlerPtr = 0
	w.resHandlerPtr = 0
	w.navHandlerPtr = 0
	w.pendingURL = ""
	w.pendingHTML = ""
	w.hasPendingHTML = false
	w.pendingEvals = nil
	return hwnd, ctrl, wv, msgTok, resTok, navTok, msgH, resH, navH, true
}

func cleanupWin32AndCOM(
	hwnd uintptr,
	ctrl *ICoreWebView2Controller,
	wv *ICoreWebView2,
	msgTok EventRegistrationToken,
	resTok EventRegistrationToken,
	navTok EventRegistrationToken,
	msgH uintptr,
	resH uintptr,
	navH uintptr,
	destroyHWND bool,
) {
	if wv != nil {
		if msgTok.Value != 0 {
			wv.RemoveWebMessageReceived(msgTok)
		}
		if resTok.Value != 0 {
			wv.RemoveWebResourceRequested(resTok)
		}
		if navTok.Value != 0 {
			wv.RemoveNavigationCompleted(navTok)
		}
		wv.Release()
	}
	if msgH != 0 {
		comRelease(ptrFromUintptr(msgH))
	}
	if resH != 0 {
		comRelease(ptrFromUintptr(resH))
	}
	if navH != 0 {
		comRelease(ptrFromUintptr(navH))
	}
	if ctrl != nil {
		_ = ctrl.Close()
		ctrl.Release()
	}
	if hwnd != 0 {
		hwndRegistryMu.Lock()
		delete(hwndWindows, hwnd)
		hwndRegistryMu.Unlock()
		if destroyHWND {
			_, _, _ = procDestroyWindow.Call(hwnd)
		}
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
	screenW, _, _ := procGetSystemMetrics.Call(SM_CXSCREEN)
	screenH, _, _ := procGetSystemMetrics.Call(SM_CYSCREEN)
	exStyle, _, _ := ComputeCreateWindowParams(a.smokeTest, opts.Width, opts.Height, int(screenW), int(screenH))
	outerW, outerH := computeOuterWindowSize(opts.Width, opts.Height, style, exStyle)
	if outerW <= 0 {
		outerW = int32(opts.Width)
	}
	if outerH <= 0 {
		outerH = int32(opts.Height)
	}
	exStyle, x, y := ComputeCreateWindowParams(a.smokeTest, int(outerW), int(outerH), int(screenW), int(screenH))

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

	w := &Window{
		id:        opts.Label,
		app:       a,
		style:     style,
		exStyle:   exStyle,
		minWidth:  opts.MinWidth,
		minHeight: opts.MinHeight,
		wantVis:   opts.IsVisible(),
		resizable: opts.Resizable,
		hwnd:      hwnd,
	}

	hwndRegistryMu.Lock()
	hwndWindows[hwnd] = w
	hwndRegistryMu.Unlock()

	_, _, _ = procDragAcceptFiles.Call(hwnd, 1)

	if opts.IsVisible() || a.smokeTest {
		if a.smokeTest {
			_, _, _ = procShowWindow.Call(hwnd, SW_SHOWNOACTIVATE)
		} else {
			_, _, _ = procShowWindow.Call(hwnd, SW_SHOWNORMAL)
		}
		_, _, _ = procUpdateWindow.Call(hwnd)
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

	handler := newControllerCompletedHandler(func(hr uintptr, ctrl *ICoreWebView2Controller) {
		if !SucceededHRESULT(hr) || ctrl == nil {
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

func (w *Window) attachControllerOnMain(env *ICoreWebView2Environment, ctrl *ICoreWebView2Controller) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		_ = ctrl.Close()
		ctrl.Release()
		return
	}
	wantVis := w.wantVis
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

	if settings, sErr := wv.GetSettings(); sErr == nil && settings != nil {
		settings.PutIsScriptEnabled(true)
		settings.PutIsWebMessageEnabled(true)
		settings.PutAreDefaultScriptDialogsEnabled(true)
		settings.PutAreDevToolsEnabled(true)
		settings.Release()
	}

	// Register custom scheme filters (gouri://* and any user-registered schemes).
	w.app.mu.RLock()
	extraScripts := append([]string(nil), w.app.initScripts...)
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

	msgHandlerPtr := newWebMessageReceivedHandler(func(_ *ICoreWebView2, args *ICoreWebView2WebMessageReceivedEventArgs) {
		w.onWebMessageReceived(args)
	})
	msgTok, mErr := wv.AddWebMessageReceived(msgHandlerPtr)
	if mErr != nil {
		w.app.logger.Error("webview2_add_message_handler_failed", "window", w.id, "error", mErr.Error())
	}

	navHandlerPtr := newNavigationCompletedHandler(func(_ *ICoreWebView2, args *ICoreWebView2NavigationCompletedEventArgs) {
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
	})
	navTok, nErr := wv.AddNavigationCompleted(navHandlerPtr)
	if nErr != nil {
		w.app.logger.Error("webview2_add_nav_handler_failed", "window", w.id, "error", nErr.Error())
	}

	// Inject window label, window.ipc.postMessage, __GOURI_INTERNALS__, __TAURI_INTERNALS__,
	// and any caller-configured init scripts (such as ipc.BridgeScript()) at document creation.
	initScripts := BuildInitScripts(w.id, extraScripts)
	for _, script := range initScripts {
		if sErr := wv.AddScriptToExecuteOnDocumentCreated(script); sErr != nil {
			w.app.logger.Error("webview2_add_init_script_failed", "window", w.id, "error", sErr.Error())
		}
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		cleanupWin32AndCOM(0, ctrl, wv, msgTok, resTok, navTok, msgHandlerPtr, resHandlerPtr, navHandlerPtr, false)
		return
	}
	w.controller = ctrl
	w.webView = wv
	w.msgToken = msgTok
	w.resToken = resTok
	w.navToken = navTok
	w.msgHandlerPtr = msgHandlerPtr
	w.resHandlerPtr = resHandlerPtr
	w.navHandlerPtr = navHandlerPtr
	pendingURL := w.pendingURL
	pendingHTML := w.pendingHTML
	hasPendingHTML := w.hasPendingHTML
	pendingEvals := w.pendingEvals
	w.pendingURL = ""
	w.pendingHTML = ""
	w.hasPendingHTML = false
	w.pendingEvals = nil
	w.mu.Unlock()

	w.resizeWebViewToClient()
	if visErr := ctrl.PutIsVisible(wantVis || w.app.smokeTest); visErr != nil {
		w.app.logger.Error("webview2_put_visible_failed", "window", w.id, "error", visErr.Error())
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

	if w.tryHandleMainThreadWindowIPC(raw) {
		return
	}
	go w.handleIPCMessage(raw)
}

func (w *Window) tryHandleMainThreadWindowIPC(raw []byte) bool {
	var req core.InvokeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return false
	}
	switch req.Cmd {
	case "plugin:window|start_dragging", "__gouri_internal_start_dragging",
		"plugin:window|toggle_maximize", "__gouri_internal_toggle_maximize":
	default:
		return false
	}
	resp, _ := w.app.handleBuiltinWindowCommand(w, req)
	w.resolveIPC(resp)
	return true
}

func (w *Window) handleIPCMessage(raw []byte) {
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	ctx := ipc.WithWindowLabel(context.Background(), ExtractIPCWindowLabel(raw, w.id))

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

	w.resolveIPC(resp)
}

func (w *Window) resolveIPC(resp core.InvokeResponse) {
	if resp.ID == "" {
		return
	}
	evalJS, err := BuildResolveJS(resp)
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
	app      *App
	env      *ICoreWebView2Environment
	args     *ICoreWebView2WebResourceRequestedEventArgs
	deferral *ICoreWebView2Deferral

	rawURL  string
	method  string
	headers map[string]string
	body    []byte

	mu   sync.Mutex
	done bool
}

func (t *webView2SchemeTask) URL() string    { return t.rawURL }
func (t *webView2SchemeTask) Method() string { return t.method }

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
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return errors.New("scheme task already finished")
	}
	t.done = true
	t.mu.Unlock()

	bodyCopy := append([]byte(nil), body...)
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
		if len(bodyCopy) > 0 {
			stream = shCreateMemStream(bodyCopy)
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
			t.app.logger.Info("webview2_resource_responded", "url", t.rawURL, "status", statusCode, "bytes", len(bodyCopy))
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
	u, parseErr := url.Parse(rawURL)
	if parseErr != nil || u == nil {
		return
	}

	handler := w.app.lookupSchemeHandler(u.Scheme)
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
	if content := req.GetContent(); content != nil {
		body = content.ReadAll(64 * 1024 * 1024)
		content.Release()
	}

	deferral, defErr := args.GetDeferral()
	if defErr != nil {
		w.app.logger.Error("webview2_get_deferral_failed", "url", rawURL, "error", defErr.Error())
		return
	}
	args.AddRef()

	task := &webView2SchemeTask{
		app:      w.app,
		env:      env,
		args:     args,
		deferral: deferral,
		rawURL:   rawURL,
		method:   method,
		headers:  headers,
		body:     body,
	}
	handler.StartURLSchemeTask(task)
}

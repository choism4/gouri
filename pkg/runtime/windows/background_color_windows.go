//go:build windows

package windows

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	wmEraseBkgnd                        = 0x0014
	slotController2PutDefaultBackground = 27
)

var (
	gdi32DLL             = syscall.NewLazyDLL("gdi32.dll")
	procCreateSolidBrush = gdi32DLL.NewProc("CreateSolidBrush")
	procDeleteObject     = gdi32DLL.NewProc("DeleteObject")
	procFillRect         = user32DLL.NewProc("FillRect")
	procInvalidateRect   = user32DLL.NewProc("InvalidateRect")
	iidController2       = MustParseGUID("{C979903E-D4CA-4228-92EB-47EE3FA96EAB}")
)

// SetWindowBackgroundColor sets the colour the window erases its client
// area with (tao: WM_ERASEBKGND with the stored colour); without one the
// class background is used again.
func (a *App) SetWindowBackgroundColor(label string, rgba [4]uint8, set bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.bgColor, w.bgColorSet = rgba, set
	hwnd := w.hwnd
	w.mu.Unlock()
	a.dispatchMainSync(func() {
		_, _, _ = procInvalidateRect.Call(hwnd, 0, 1)
		_, _, _ = procUpdateWindow.Call(hwnd)
	})
	return nil
}

// eraseBackground fills the client area with the set colour on
// WM_ERASEBKGND; false lets DefWindowProc use the class brush.
func (w *Window) eraseBackground(hdc uintptr) bool {
	w.mu.Lock()
	rgba, set, hwnd := w.bgColor, w.bgColorSet, w.hwnd
	w.mu.Unlock()
	if !set || hdc == 0 {
		return false
	}
	var rc RECT
	if ok, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok == 0 {
		return false
	}
	brush, _, _ := procCreateSolidBrush.Call(uintptr(ColorRef(rgba)))
	if brush == 0 {
		return false
	}
	_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), brush)
	_, _, _ = procDeleteObject.Call(brush)
	return true
}

// SetWebviewBackgroundColor sets WebView2's default background through
// ICoreWebView2Controller2::put_DefaultBackgroundColor, as wry does.
func (a *App) SetWebviewBackgroundColor(label string, rgba [4]uint8) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	w.mu.Lock()
	ctrl, closed := w.controller, w.closed
	w.mu.Unlock()
	if closed {
		return ErrWindowClosed
	}
	if ctrl == nil {
		return fmt.Errorf("windows: window %q has no WebView2 controller yet", label)
	}
	var err error
	a.dispatchMainSync(func() {
		var c2 uintptr
		hr, _, _ := comSyscall(ctrl.Vtbl.QueryInterface, uintptr(unsafe.Pointer(ctrl)), uintptr(unsafe.Pointer(&iidController2)), uintptr(unsafe.Pointer(&c2)))
		if !SucceededHRESULT(hr) || c2 == 0 {
			err = fmt.Errorf("QueryInterface(ICoreWebView2Controller2): HRESULT 0x%08x", uint32(hr))
			return
		}
		defer comRelease(ptrFromUintptr(c2))
		if hr := dropComCall(c2, slotController2PutDefaultBackground, uintptr(WebView2Color(rgba))); !SucceededHRESULT(hr) {
			err = fmt.Errorf("put_DefaultBackgroundColor: HRESULT 0x%08x", uint32(hr))
		}
	})
	return err
}

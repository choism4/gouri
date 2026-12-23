//go:build windows

package windows

import (
	"fmt"
	"syscall"
	"unsafe"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

var (
	procGetWindowTextLengthW = syswin32.User32DLL.NewProc("GetWindowTextLengthW")
	procGetWindowTextW       = syswin32.User32DLL.NewProc("GetWindowTextW")
)

// Title returns the native window title (tao Window::title: GetWindowTextW).
func (w *Window) Title() (string, error) {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return "", ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()

	var title string
	err := w.app.dispatchMainSync(func() {
		title = windowText(hwnd)
	})
	return title, err
}

// windowText reads hwnd's text with GetWindowTextLengthW + GetWindowTextW.
func windowText(hwnd uintptr) string {
	n, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if int32(n) <= 0 {
		return ""
	}
	buf := make([]uint16, int(n)+1)
	got, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if int(got) < len(buf) {
		buf = buf[:got]
	}
	return syscall.UTF16ToString(buf)
}

// WindowTitle returns the native title of the window matching label.
func (a *App) WindowTitle(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	return w.Title()
}

// CursorPosition returns the pointer position in physical screen pixels
// (GetCursorPos in a per-monitor DPI aware process), like tao's Windows
// cursor_position.
func (a *App) CursorPosition() (float64, float64, error) {
	var pt POINT
	ok, _, callErr := syswin32.ProcGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if ok == 0 {
		return 0, 0, fmt.Errorf("GetCursorPos: %v", callErr)
	}
	return float64(pt.X), float64(pt.Y), nil
}

//go:build windows

package windows

import (
	"fmt"
	"unsafe"
)

func (w *Window) maxInnerSize() (int, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.maxWidth, w.maxHeight
}

// SetMaxSize sets the maximum inner size in physical pixels (0 clears an
// axis). Like tao's set_max_inner_size it then re-applies the current size so
// Windows clamps a window that is now too large.
func (w *Window) SetMaxSize(width, height int) error {
	if width < 0 || height < 0 {
		return fmt.Errorf("windows: max size must be non-negative (%d, %d)", width, height)
	}
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.maxWidth, w.maxHeight = width, height
	hwnd := w.hwnd
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		var r RECT
		if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
			return
		}
		// SetWindowPos runs WM_WINDOWPOSCHANGING, which clamps to the track size.
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top),
			SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE)
	})
	return nil
}

// SetWindowMaxSize implements plugin.WindowMaxSizeController.
func (a *App) SetWindowMaxSize(label string, width, height int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetMaxSize(width, height)
}

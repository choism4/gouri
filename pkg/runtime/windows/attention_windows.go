//go:build windows

package windows

import (
	"fmt"
	"unsafe"
)

var procFlashWindowEx = user32DLL.NewProc("FlashWindowEx")

// flashWInfo is FLASHWINFO.
type flashWInfo struct {
	cbSize    uint32
	hwnd      uintptr
	dwFlags   uint32
	uCount    uint32
	dwTimeout uint32
}

// RequestWindowAttention implements plugin.WindowAttentionController with
// FlashWindowEx, as tao does.
func (a *App) RequestWindowAttention(label, kind string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	flags, count, err := ComputeFlashInfo(kind)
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
	// FlashWindowEx returns the previous caption state, not a status, so
	// only a missing entry point is an error.
	if err := procFlashWindowEx.Find(); err != nil {
		return fmt.Errorf("windows: FlashWindowEx: %w", err)
	}
	w.app.dispatchMainSync(func() {
		info := flashWInfo{hwnd: hwnd, dwFlags: flags, uCount: count}
		info.cbSize = uint32(unsafe.Sizeof(info))
		_, _, _ = procFlashWindowEx.Call(uintptr(unsafe.Pointer(&info)))
	})
	return nil
}

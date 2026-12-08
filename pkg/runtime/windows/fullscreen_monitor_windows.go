//go:build windows

package windows

import (
	"fmt"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
)

// SetWindowFullscreenOnMonitor implements
// plugin.WindowFullscreenOnMonitorController: borderless fullscreen sized to
// the monitor containing the physical point, as tao does for
// Fullscreen::Borderless(Some(monitor)). A window already fullscreen moves to
// that monitor. No monitor containing the point is not an error, as in Tauri.
func (a *App) SetWindowFullscreenOnMonitor(label string, x, y float64) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	monitors, err := a.AvailableMonitors()
	if err != nil {
		return err
	}
	i := core.MonitorAt(monitors, x, y)
	if i < 0 {
		return nil
	}
	m := monitors[i]
	target := RECT{
		Left: m.Position.X, Top: m.Position.Y,
		Right: m.Position.X + int32(m.Size.Width), Bottom: m.Position.Y + int32(m.Size.Height),
	}
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	w.mu.Unlock()
	w.app.dispatchMainSync(func() {
		w.mu.Lock()
		if !w.fullscreen {
			curStyle := getWindowLongStyle(hwnd)
			var curRect RECT
			_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&curRect)))
			w.savedStyle = curStyle
			w.savedRect = curRect
			w.fullscreen = true
			w.mu.Unlock()
			setWindowLongStyle(hwnd, (curStyle&^uint32(WS_OVERLAPPEDWINDOW))|WS_POPUP)
		} else {
			w.mu.Unlock()
		}
		_, _, _ = procSetWindowPos.Call(
			hwnd,
			HWND_TOP,
			uintptr(target.Left), uintptr(target.Top),
			uintptr(target.Right-target.Left), uintptr(target.Bottom-target.Top),
			SWP_FRAMECHANGED|SWP_NOACTIVATE,
		)
		w.resizeWebViewToClient()
	})
	return nil
}

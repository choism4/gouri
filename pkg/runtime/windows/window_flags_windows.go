//go:build windows

package windows

import (
	"fmt"
	"log/slog"
)

// Window flag names of plugin.WindowFlagsController.
const (
	windowFlagResizable   = "resizable"
	windowFlagDecorated   = "decorated"
	windowFlagAlwaysOnTop = "alwaysOnTop"
	windowFlagMaximizable = "maximizable"
	windowFlagMinimizable = "minimizable"
	windowFlagClosable    = "closable"
)

const (
	gwlExStyle    = ^uintptr(19) // int32(-20)
	wsExTopmost   = 0x00000008
	scClose       = 0xF060
	mfEnabled     = 0x00000000
	enableMenuErr = ^uintptr(0) // EnableMenuItem returns -1 when the item does not exist
)

var (
	procGetSystemMenu  = user32DLL.NewProc("GetSystemMenu")
	procEnableMenuItem = user32DLL.NewProc("EnableMenuItem")
)

// setChrome updates the frame flags and applies the resulting style. While the
// window is fullscreen the style is stored for the restore instead, so leaving
// fullscreen brings back the new frame.
func (w *Window) setChrome(update func(c *WindowChrome)) error {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	hwnd := w.hwnd
	update(&w.chrome)
	w.mu.Unlock()

	w.app.dispatchMainSync(func() {
		w.mu.Lock()
		chrome, fullscreen, closable := w.chrome, w.fullscreen, w.closable
		if fullscreen {
			base := w.savedStyle
			if base == 0 {
				base = w.style
			}
			w.savedStyle = ComputeChromeStyle(base, chrome)
			w.style = w.savedStyle
			w.mu.Unlock()
			return
		}
		next := ComputeChromeStyle(getWindowLongStyle(hwnd), chrome)
		w.style = next
		w.mu.Unlock()
		setWindowLongStyle(hwnd, next)
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_FRAMECHANGED)
		applyClosable(hwnd, closable)
		// Decorations decide whether setShadow's DWM shadow applies.
		if err := w.applyUndecoratedShadowOnMain(); err != nil {
			slog.Warn("window shadow not applied", "window", w.id, "error", err)
		}
		w.resizeWebViewToClient()
	})
	return nil
}

// applyClosable enables or grays the system menu Close item, which also
// enables or disables the title bar close button and Alt+F4 (tao CLOSABLE).
// UI thread.
func applyClosable(hwnd uintptr, closable bool) bool {
	menu, _, _ := procGetSystemMenu.Call(hwnd, 0)
	if menu == 0 {
		return false
	}
	state := uintptr(mfByCommand | mfGrayed)
	if closable {
		state = mfByCommand | mfEnabled
	}
	r, _, _ := procEnableMenuItem.Call(menu, scClose, state)
	return r != enableMenuErr
}

func getWindowExStyle(hwnd uintptr) uint32 {
	if procGetWindowLongPtrW.Find() == nil {
		r1, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
		return uint32(r1)
	}
	r1, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyle)
	return uint32(r1)
}

// Flag reads a boolean window flag. Frame flags come from the tracked state
// tao also reads; always-on-top is read from the live WS_EX_TOPMOST bit.
func (w *Window) Flag(flag string) (bool, error) {
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return false, ErrWindowClosed
	}
	hwnd, chrome, closable := w.hwnd, w.chrome, w.closable
	w.mu.Unlock()
	switch flag {
	case windowFlagResizable:
		return chrome.Resizable, nil
	case windowFlagDecorated:
		return chrome.Decorated, nil
	case windowFlagMaximizable:
		return chrome.Maximizable, nil
	case windowFlagMinimizable:
		return chrome.Minimizable, nil
	case windowFlagClosable:
		return closable, nil
	case windowFlagEnabled:
		return w.enabled(hwnd), nil
	case windowFlagAlwaysOnTop:
		var top bool
		w.app.dispatchMainSync(func() {
			top = getWindowExStyle(hwnd)&wsExTopmost != 0
		})
		return top, nil
	default:
		return false, fmt.Errorf("windows: unknown window flag %q", flag)
	}
}

// SetFlag writes a boolean window flag.
func (w *Window) SetFlag(flag string, value bool) error {
	switch flag {
	case windowFlagMaximizable:
		return w.setChrome(func(c *WindowChrome) { c.Maximizable = value })
	case windowFlagMinimizable:
		return w.setChrome(func(c *WindowChrome) { c.Minimizable = value })
	case windowFlagClosable:
		w.mu.Lock()
		if w.closed || w.hwnd == 0 {
			w.mu.Unlock()
			return ErrWindowClosed
		}
		hwnd := w.hwnd
		w.closable = value
		w.mu.Unlock()
		ok := false
		w.app.dispatchMainSync(func() { ok = applyClosable(hwnd, value) })
		if !ok {
			return fmt.Errorf("windows: window has no system menu Close item")
		}
		return nil
	default:
		if isBehaviourFlag(flag) {
			return w.setBehaviourFlag(flag, value)
		}
		return fmt.Errorf("windows: window flag %q has no setter", flag)
	}
}

// WindowFlag implements plugin.WindowFlagsController.
func (a *App) WindowFlag(label string, flag string) (bool, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return false, fmt.Errorf("window %q not found", label)
	}
	return w.Flag(flag)
}

// SetWindowFlag implements plugin.WindowFlagsController.
func (a *App) SetWindowFlag(label string, flag string, value bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetFlag(flag, value)
}

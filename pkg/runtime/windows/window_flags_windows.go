//go:build windows

package windows

import (
	"fmt"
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

// setFrameFlag runs set, which changes one of the frame flags, and refreshes what
// depends on the frame.
func (w *Window) setFrameFlag(set func()) error {
	hwnd, err := w.open()
	if err != nil {
		return err
	}
	w.app.dispatchMainSync(func() {
		set()
		w.applyDwmChromeOnMain(hwnd)
		w.resizeWebViewToClient()
	})
	return nil
}

// Flag reads a boolean window flag. As in tao, all but "enabled" come from the
// tracked state.
func (w *Window) Flag(flag string) (bool, error) {
	hwnd, err := w.open()
	if err != nil {
		return false, err
	}
	switch flag {
	case windowFlagResizable:
		return w.native.IsResizable(), nil
	case windowFlagDecorated:
		return w.native.IsDecorated(), nil
	case windowFlagMaximizable:
		return w.native.IsMaximizable(), nil
	case windowFlagMinimizable:
		return w.native.IsMinimizable(), nil
	case windowFlagClosable:
		return w.native.IsClosable(), nil
	case windowFlagAlwaysOnTop:
		return w.native.IsAlwaysOnTop(), nil
	case windowFlagEnabled:
		return w.enabled(hwnd), nil
	default:
		return false, fmt.Errorf("windows: unknown window flag %q", flag)
	}
}

// SetFlag writes a boolean window flag.
func (w *Window) SetFlag(flag string, value bool) error {
	switch flag {
	case windowFlagMaximizable:
		return w.setFrameFlag(func() { w.native.SetMaximizable(value) })
	case windowFlagMinimizable:
		return w.setFrameFlag(func() { w.native.SetMinimizable(value) })
	case windowFlagClosable:
		return w.setFrameFlag(func() { w.native.SetClosable(value) })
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

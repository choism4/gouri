//go:build darwin && !ios

package darwin

import (
	"fmt"

	pureobjc "github.com/ebitengine/purego/objc"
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

// Flag reads a boolean window flag the way tao does on macOS.
func (w *Window) Flag(flag string) (bool, error) {
	var (
		v       bool
		flagErr error
	)
	err := w.onMainSync(func(nsWin, _ pureobjc.ID) {
		switch flag {
		case windowFlagResizable:
			v = w.tao.IsResizable()
		case windowFlagDecorated:
			v = w.tao.IsDecorated()
		case windowFlagMinimizable:
			v = w.tao.IsMinimizable()
		case windowFlagClosable:
			v = w.tao.IsClosable()
		case windowFlagAlwaysOnTop:
			v = w.tao.IsAlwaysOnTop()
		case windowFlagMaximizable:
			v = w.tao.IsMaximizable()
		case windowFlagEnabled:
			v = enabledOnMain(nsWin)
		default:
			flagErr = fmt.Errorf("darwin: unknown window flag %q", flag)
		}
	})
	if err != nil {
		return false, err
	}
	return v, flagErr
}

// SetFlag writes a boolean window flag the way tao does on macOS.
func (w *Window) SetFlag(flag string, value bool) error {
	switch flag {
	case windowFlagMaximizable:
		return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetMaximizable(value) })
	case windowFlagMinimizable:
		return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetMinimizable(value) })
	case windowFlagClosable:
		return w.onMainSync(func(_, _ pureobjc.ID) { w.tao.SetClosable(value) })
	default:
		if isBehaviourFlag(flag) {
			return w.onMainSync(func(nsWin, _ pureobjc.ID) {
				w.setBehaviourFlagOnMain(nsWin, flag, value)
			})
		}
		return fmt.Errorf("darwin: window flag %q has no setter", flag)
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

//go:build darwin && !ios

package darwin

import (
	"fmt"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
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

// effectiveStyleMaskOnMain is the style mask the window has outside
// fullscreen: the deferred mask while fullscreen or animating, else the live
// mask. Main thread.
func (w *Window) effectiveStyleMaskOnMain(nsWin pureobjc.ID) uintptr {
	mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fsHasSaved {
		return w.fsSavedMask &^ nsWindowStyleMaskFullScreen
	}
	return mask &^ nsWindowStyleMaskFullScreen
}

// effectiveLevelOnMain is the window level outside fullscreen. Main thread.
func (w *Window) effectiveLevelOnMain(nsWin pureobjc.ID) uintptr {
	level := objc.SendUintptr(nsWin, objc.Sel("level"))
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fsLevelSaved {
		return w.fsSavedLevel
	}
	return level
}

// Flag reads a boolean window flag the way tao does on macOS.
func (w *Window) Flag(flag string) (bool, error) {
	var (
		v       bool
		flagErr error
	)
	err := w.onMainSync(func(nsWin, _ pureobjc.ID) {
		switch flag {
		case windowFlagResizable:
			v = w.effectiveStyleMaskOnMain(nsWin)&nsWindowStyleMaskResizable != 0
		case windowFlagDecorated:
			v = w.effectiveStyleMaskOnMain(nsWin)&nsWindowStyleMaskTitled != 0
		case windowFlagMinimizable:
			v = w.effectiveStyleMaskOnMain(nsWin)&nsWindowStyleMaskMiniaturizable != 0
		case windowFlagClosable:
			v = w.effectiveStyleMaskOnMain(nsWin)&nsWindowStyleMaskClosable != 0
		case windowFlagAlwaysOnTop:
			v = w.effectiveLevelOnMain(nsWin) == nsFloatingWindowLevel
		case windowFlagMaximizable:
			if btn := nsWin.Send(objc.Sel("standardWindowButton:"), nsWindowZoomButton); btn != 0 {
				v = objc.SendBool(btn, objc.Sel("isEnabled"))
				return
			}
			w.mu.Lock()
			v = !w.notMaximizable
			w.mu.Unlock()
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
		return w.onMainSync(func(nsWin, _ pureobjc.ID) {
			w.mu.Lock()
			w.notMaximizable = !value
			w.mu.Unlock()
			if btn := nsWin.Send(objc.Sel("standardWindowButton:"), nsWindowZoomButton); btn != 0 {
				btn.Send(objc.Sel("setEnabled:"), value)
			}
		})
	case windowFlagMinimizable:
		return w.setStyleMaskBit(nsWindowStyleMaskMiniaturizable, value)
	case windowFlagClosable:
		return w.setStyleMaskBit(nsWindowStyleMaskClosable, value)
	default:
		if isBehaviourFlag(flag) {
			return w.onMainSync(func(nsWin, _ pureobjc.ID) {
				w.setBehaviourFlagOnMain(nsWin, flag, value)
			})
		}
		return fmt.Errorf("darwin: window flag %q has no setter", flag)
	}
}

// setStyleMaskBit sets or clears one style mask bit, deferring the change
// until fullscreen ends like SetResizable.
func (w *Window) setStyleMaskBit(bit uintptr, on bool) error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		w.mu.Lock()
		if w.fullscreenDeferLocked(mask) {
			if on {
				w.deferMaskChangeLocked(mask, bit, 0)
			} else {
				w.deferMaskChangeLocked(mask, 0, bit)
			}
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		if on {
			mask |= bit
		} else {
			mask &^= bit
		}
		nsWin.Send(objc.Sel("setStyleMask:"), mask)
	})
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

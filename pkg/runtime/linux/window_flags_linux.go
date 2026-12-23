//go:build linux && (!android || !gouri_port)

package linux

import (
	"errors"
	"fmt"
	"sync"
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

// GdkWMFunction bits. With gdkFuncAll set, the other bits name the functions
// to disable.
const (
	gdkFuncAll      = 1 << 0
	gdkFuncMinimize = 1 << 3
	gdkFuncMaximize = 1 << 4
	gdkFuncClose    = 1 << 5
)

// windowFlagLibs holds the optional GTK/GDK symbols used by the window flag
// getters and setters, bound lazily from the already loaded libraries.
type windowFlagLibs struct {
	gtkWindowGetResizable func(window uintptr) int32
	gtkWindowGetDecorated func(window uintptr) int32
	gtkWindowGetDeletable func(window uintptr) int32
	gtkWindowSetDeletable func(window uintptr, setting int32)
	gtkWidgetRealize      func(widget uintptr)
	gdkWindowSetFunctions func(window uintptr, functions int32)
	gdkWindowGetDisplay   func(window uintptr) uintptr
}

var (
	windowFlagOnce sync.Once
	windowFlagSyms windowFlagLibs
)

func (l *nativeLibs) windowFlags() *windowFlagLibs {
	windowFlagOnce.Do(func() {
		r := l.resolved
		if r == nil {
			return
		}
		bindOptional(&windowFlagSyms.gtkWindowGetResizable, r.GTK, "gtk_window_get_resizable")
		bindOptional(&windowFlagSyms.gtkWindowGetDecorated, r.GTK, "gtk_window_get_decorated")
		bindOptional(&windowFlagSyms.gtkWindowGetDeletable, r.GTK, "gtk_window_get_deletable")
		bindOptional(&windowFlagSyms.gtkWindowSetDeletable, r.GTK, "gtk_window_set_deletable")
		bindOptional(&windowFlagSyms.gtkWidgetRealize, r.GTK, "gtk_widget_realize")
		bindOptional(&windowFlagSyms.gdkWindowSetFunctions, r.GDK, "gdk_window_set_functions")
		bindOptional(&windowFlagSyms.gdkWindowGetDisplay, r.GDK, "gdk_window_get_display")
	})
	return &windowFlagSyms
}

// wmFunctions returns the gdk_window_set_functions argument for the given
// state. GTK's own gtk_window_set_deletable writes the same hint with only the
// close bit, so the closable state is folded in to keep both.
func wmFunctions(maximizable, minimizable, closable bool) int32 {
	f := int32(gdkFuncAll)
	if !closable {
		f |= gdkFuncClose
	}
	if !maximizable {
		f |= gdkFuncMaximize
	}
	if !minimizable {
		f |= gdkFuncMinimize
	}
	return f
}

// applyWMFunctionsOnMain asks the window manager to enable or disable the
// maximize and minimize functions. tao leaves these as no-ops on Linux; on
// X11 the window manager honours them through _MOTIF_WM_HINTS. Wayland has no
// such protocol, so disabling either returns errors.ErrUnsupported. Main
// thread.
func (w *Window) applyWMFunctionsOnMain(gtkWin uintptr, maximizable, minimizable bool) error {
	syms := w.libs.windowFlags()
	if syms.gtkWidgetRealize == nil || syms.gdkWindowSetFunctions == nil || w.libs.gtkWidgetGetWindow == nil {
		if maximizable && minimizable {
			return nil
		}
		return fmt.Errorf("linux: gdk_window_set_functions is unavailable: %w", errors.ErrUnsupported)
	}
	syms.gtkWidgetRealize(gtkWin)
	gdkWin := w.libs.gtkWidgetGetWindow(gtkWin)
	if gdkWin == 0 {
		return errors.New("linux: window has no GdkWindow")
	}
	if syms.gdkWindowGetDisplay != nil && isWaylandDisplay(w.libs.titleCursor(), syms.gdkWindowGetDisplay(gdkWin)) {
		if maximizable && minimizable {
			return nil
		}
		return fmt.Errorf("linux: Wayland has no window manager hint to disable maximize or minimize: %w", errors.ErrUnsupported)
	}
	closable := syms.gtkWindowGetDeletable == nil || syms.gtkWindowGetDeletable(gtkWin) != 0
	syms.gdkWindowSetFunctions(gdkWin, wmFunctions(maximizable, minimizable, closable))
	return nil
}

// Flag reads a boolean window flag. Resizable, decorated and closable come from
// GTK; always-on-top, maximizable and minimizable are tracked like tao, since
// GTK has no getter for them.
func (w *Window) Flag(flag string) (bool, error) {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return false, ErrWindowClosed
	}
	alwaysOnTop, maximizable, minimizable := w.alwaysOnTop, !w.notMaximizable, !w.notMinimizable
	w.mu.Unlock()

	switch flag {
	case windowFlagAlwaysOnTop:
		return alwaysOnTop, nil
	case windowFlagMaximizable:
		return maximizable, nil
	case windowFlagMinimizable:
		return minimizable, nil
	case windowFlagEnabled:
		return w.enabled()
	}
	syms := w.libs.windowFlags()
	var get func(uintptr) int32
	switch flag {
	case windowFlagResizable:
		get = syms.gtkWindowGetResizable
	case windowFlagDecorated:
		get = syms.gtkWindowGetDecorated
	case windowFlagClosable:
		get = syms.gtkWindowGetDeletable
	default:
		return false, fmt.Errorf("linux: unknown window flag %q", flag)
	}
	if get == nil {
		return false, fmt.Errorf("linux: GTK getter for %q is unavailable", flag)
	}
	var v bool
	err := ErrWindowClosed
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		err = nil
		v = get(gtkWin) != 0
	})
	return v, err
}

// SetFlag writes a boolean window flag.
func (w *Window) SetFlag(flag string, value bool) error {
	if _, _, ok := w.liveHandles(); !ok {
		return ErrWindowClosed
	}
	switch flag {
	case windowFlagClosable:
		syms := w.libs.windowFlags()
		if syms.gtkWindowSetDeletable == nil {
			return errors.New("linux: gtk_window_set_deletable is unavailable")
		}
		err := ErrWindowClosed
		DispatchMainSync(func() {
			gtkWin, _, ok := w.liveHandles()
			if !ok {
				return
			}
			err = nil
			// gtk_window_set_deletable resets the window manager functions to
			// "all but close"/"all"; put maximize and minimize back.
			syms.gtkWindowSetDeletable(gtkWin, gbool(value))
			w.mu.Lock()
			maximizable, minimizable := !w.notMaximizable, !w.notMinimizable
			w.mu.Unlock()
			if !maximizable || !minimizable {
				err = w.applyWMFunctionsOnMain(gtkWin, maximizable, minimizable)
			}
		})
		return err
	case windowFlagMaximizable, windowFlagMinimizable:
		err := ErrWindowClosed
		DispatchMainSync(func() {
			gtkWin, _, ok := w.liveHandles()
			if !ok {
				return
			}
			w.mu.Lock()
			maximizable, minimizable := !w.notMaximizable, !w.notMinimizable
			w.mu.Unlock()
			if flag == windowFlagMaximizable {
				maximizable = value
			} else {
				minimizable = value
			}
			if err = w.applyWMFunctionsOnMain(gtkWin, maximizable, minimizable); err != nil {
				return
			}
			w.mu.Lock()
			w.notMaximizable, w.notMinimizable = !maximizable, !minimizable
			w.mu.Unlock()
		})
		return err
	default:
		if isBehaviourFlag(flag) {
			return w.setBehaviourFlag(flag, value)
		}
		return fmt.Errorf("linux: window flag %q has no setter", flag)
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

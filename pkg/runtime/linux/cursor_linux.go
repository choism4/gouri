//go:build linux

package linux

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
)

const (
	gdkBlankCursor = -2 // GDK_BLANK_CURSOR

	xGrabModeAsync     = 1
	xGrabSuccess       = 0
	xButtonPressMask   = 1 << 2
	xButtonReleaseMask = 1 << 3
	xPointerMotionMask = 1 << 6
)

// cursorLibs holds the optional GDK and Xlib symbols for the cursor setters.
type cursorLibs struct {
	gdkCursorNewFromName    func(display uintptr, name string) uintptr
	gdkCursorNewForDisplay  func(display uintptr, cursorType int32) uintptr
	gdkWindowSetCursor      func(window, cursor uintptr)
	gdkWindowGetScreen      func(window uintptr) uintptr
	gdkWindowGetScaleFactor func(window uintptr) int32
	gdkDeviceWarp           func(device, screen uintptr, x, y int32)
	gdkX11DisplayGetXdisp   func(display uintptr) uintptr
	gdkX11WindowGetXid      func(window uintptr) uintptr
	xGrabPointer            func(dpy, grabWindow uintptr, ownerEvents int32, eventMask uint32, pointerMode, keyboardMode int32, confineTo, cursor, time uintptr) int32
	xUngrabPointer          func(dpy, time uintptr) int32
	xFlush                  func(dpy uintptr) int32
}

var (
	cursorOnce sync.Once
	cursorSyms cursorLibs
)

func (l *nativeLibs) cursor() *cursorLibs {
	cursorOnce.Do(func() {
		r := l.resolved
		if r == nil {
			return
		}
		bindOptional(&cursorSyms.gdkCursorNewFromName, r.GDK, "gdk_cursor_new_from_name")
		bindOptional(&cursorSyms.gdkCursorNewForDisplay, r.GDK, "gdk_cursor_new_for_display")
		bindOptional(&cursorSyms.gdkWindowSetCursor, r.GDK, "gdk_window_set_cursor")
		bindOptional(&cursorSyms.gdkWindowGetScreen, r.GDK, "gdk_window_get_screen")
		bindOptional(&cursorSyms.gdkWindowGetScaleFactor, r.GDK, "gdk_window_get_scale_factor")
		bindOptional(&cursorSyms.gdkDeviceWarp, r.GDK, "gdk_device_warp")
		bindOptional(&cursorSyms.gdkX11DisplayGetXdisp, r.GDK, "gdk_x11_display_get_xdisplay")
		bindOptional(&cursorSyms.gdkX11WindowGetXid, r.GDK, "gdk_x11_window_get_xid")
		// GDK's X11 backend links libX11, so it is already loaded there.
		if x11, err := purego.Dlopen("libX11.so.6", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err == nil {
			bindOptional(&cursorSyms.xGrabPointer, x11, "XGrabPointer")
			bindOptional(&cursorSyms.xUngrabPointer, x11, "XUngrabPointer")
			bindOptional(&cursorSyms.xFlush, x11, "XFlush")
		}
	})
	return &cursorSyms
}

// cssCursorName maps a Tauri CursorIcon to the CSS cursor name tao asks GDK
// for (tao linux CursorIcon::to_str).
func cssCursorName(icon string) (string, bool) {
	switch icon {
	case "hand":
		return "pointer", true
	case "notAllowed":
		return "not-allowed", true
	case "contextMenu":
		return "context-menu", true
	case "verticalText":
		return "vertical-text", true
	case "noDrop":
		return "no-drop", true
	case "allScroll":
		return "all-scroll", true
	case "zoomIn":
		return "zoom-in", true
	case "zoomOut":
		return "zoom-out", true
	case "eResize", "nResize", "sResize", "wResize", "neResize", "nwResize", "seResize", "swResize",
		"ewResize", "nsResize", "neswResize", "nwseResize", "colResize", "rowResize":
		return strings.TrimSuffix(icon, "Resize") + "-resize", true
	case "default", "crosshair", "arrow", "move", "text", "wait", "help", "progress",
		"cell", "alias", "copy", "grab", "grabbing":
		return icon, true
	}
	return "", false
}

// cursorWindowOnMain returns the realized GdkWindow and its display. Main
// thread.
func (w *Window) cursorWindowOnMain(gtkWin uintptr) (gdkWin, display uintptr, err error) {
	flags := w.libs.windowFlags()
	if w.libs.gtkWidgetGetWindow == nil || flags.gdkWindowGetDisplay == nil {
		return 0, 0, errors.New("linux: gtk_widget_get_window/gdk_window_get_display are unavailable")
	}
	if flags.gtkWidgetRealize != nil {
		flags.gtkWidgetRealize(gtkWin)
	}
	gdkWin = w.libs.gtkWidgetGetWindow(gtkWin)
	if gdkWin == 0 {
		return 0, 0, errors.New("linux: window has no GdkWindow")
	}
	return gdkWin, flags.gdkWindowGetDisplay(gdkWin), nil
}

// onCursorWindow runs fn on the main thread with the window's GdkWindow.
func (w *Window) onCursorWindow(fn func(gdkWin, display uintptr) error) error {
	err := ErrWindowClosed
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		var gdkWin, display uintptr
		if gdkWin, display, err = w.cursorWindowOnMain(gtkWin); err != nil {
			return
		}
		err = fn(gdkWin, display)
	})
	return err
}

// applyCursorOnMain sets the GdkWindow cursor from the tracked icon and
// visibility, as tao does with gdk_window_set_cursor. Main thread.
func (w *Window) applyCursorOnMain(gdkWin, display uintptr) error {
	syms := w.libs.cursor()
	if syms.gdkWindowSetCursor == nil || syms.gdkCursorNewFromName == nil || syms.gdkCursorNewForDisplay == nil {
		return errors.New("linux: GDK cursor API is unavailable")
	}
	w.mu.Lock()
	name, hidden := w.cursorIcon, w.cursorHidden
	w.mu.Unlock()
	if name == "" {
		name = "default"
	}
	var cursor uintptr
	if hidden {
		cursor = syms.gdkCursorNewForDisplay(display, gdkBlankCursor)
	} else {
		cursor = syms.gdkCursorNewFromName(display, name)
	}
	if cursor == 0 {
		return fmt.Errorf("linux: the cursor theme has no %q cursor", name)
	}
	syms.gdkWindowSetCursor(gdkWin, cursor)
	w.libs.gObjectUnref(cursor)
	return nil
}

// SetCursorIcon sets the window's cursor to a Tauri CursorIcon. Web content
// sets its own CSS cursor over the page, as in Tauri.
func (a *App) SetCursorIcon(label, icon string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	name, ok := cssCursorName(icon)
	if !ok {
		return fmt.Errorf("linux: unknown cursor icon %q", icon)
	}
	w.mu.Lock()
	w.cursorIcon = name
	w.mu.Unlock()
	return w.onCursorWindow(w.applyCursorOnMain)
}

// SetCursorVisible switches the window to GDK's blank cursor and back to
// its icon, like tao.
func (a *App) SetCursorVisible(label string, visible bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	w.mu.Lock()
	w.cursorHidden = !visible
	w.mu.Unlock()
	return w.onCursorWindow(w.applyCursorOnMain)
}

// SetCursorPosition warps the pointer to (x, y) physical pixels from the
// window's client top-left with gdk_device_warp, like tao. Wayland does not
// let clients move the pointer.
func (a *App) SetCursorPosition(label string, x, y int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	l := w.libs
	syms := l.cursor()
	if syms.gdkDeviceWarp == nil || syms.gdkWindowGetScreen == nil || syms.gdkWindowGetScaleFactor == nil ||
		l.gdkWindowGetOrigin == nil || l.gdkDisplayGetDefaultSeat == nil || l.gdkSeatGetPointer == nil {
		return errors.New("linux: GDK pointer warp API is unavailable")
	}
	return w.onCursorWindow(func(gdkWin, display uintptr) error {
		if isWaylandDisplay(l.titleCursor(), display) {
			return fmt.Errorf("linux: Wayland clients cannot move the pointer: %w", errors.ErrUnsupported)
		}
		seat := l.gdkDisplayGetDefaultSeat(display)
		if seat == 0 {
			return errors.New("linux: no default GDK seat")
		}
		pointer := l.gdkSeatGetPointer(seat)
		if pointer == 0 {
			return errors.New("linux: no GDK pointer device")
		}
		scale := syms.gdkWindowGetScaleFactor(gdkWin)
		if scale <= 0 {
			scale = 1
		}
		var ox, oy int32
		l.gdkWindowGetOrigin(gdkWin, &ox, &oy)
		syms.gdkDeviceWarp(pointer, syms.gdkWindowGetScreen(gdkWin), ox+int32(x)/scale, oy+int32(y)/scale)
		return nil
	})
}

// SetCursorGrab confines the pointer to the window with an X11 pointer grab
// (confine_to the window). tao accepts and ignores grabs on Linux; Gouri
// applies them on X11 and reports Wayland as unsupported.
func (a *App) SetCursorGrab(label string, grab bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	syms := w.libs.cursor()
	return w.onCursorWindow(func(gdkWin, display uintptr) error {
		if isWaylandDisplay(w.libs.titleCursor(), display) {
			if !grab {
				return nil
			}
			return fmt.Errorf("linux: pointer confinement is not available to GTK3 Wayland clients: %w", errors.ErrUnsupported)
		}
		if syms.gdkX11DisplayGetXdisp == nil || syms.gdkX11WindowGetXid == nil || syms.xGrabPointer == nil || syms.xUngrabPointer == nil || syms.xFlush == nil {
			return errors.New("linux: Xlib pointer grab API is unavailable")
		}
		dpy := syms.gdkX11DisplayGetXdisp(display)
		if !grab {
			syms.xUngrabPointer(dpy, 0)
			syms.xFlush(dpy)
			return nil
		}
		xid := syms.gdkX11WindowGetXid(gdkWin)
		status := syms.xGrabPointer(dpy, xid, 1, xButtonPressMask|xButtonReleaseMask|xPointerMotionMask,
			xGrabModeAsync, xGrabModeAsync, xid, 0, 0)
		syms.xFlush(dpy)
		if status != xGrabSuccess {
			return fmt.Errorf("linux: XGrabPointer failed with status %d", status)
		}
		return nil
	})
}

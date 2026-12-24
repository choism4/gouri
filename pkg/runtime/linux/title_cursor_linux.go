//go:build linux && (!android || !gouri_port)

package linux

import (
	"errors"
	"fmt"
	"sync"
)

// titleCursorLibs holds the optional GTK/GDK/GObject symbols used by Title and
// CursorPosition, bound lazily from the already loaded libraries.
type titleCursorLibs struct {
	gtkWindowGetTitle         func(window uintptr) *byte
	gdkDevicePositionDouble   func(device uintptr, screen *uintptr, x, y *float64)
	gdkDisplayGetDefaultGroup func(display uintptr) uintptr
	gdkWindowGetScaleFactor   func(window uintptr) int32
	gdkWaylandDisplayGetType  func() uintptr
	gTypeCheckInstanceIsA     func(instance, gtype uintptr) int32
}

var (
	titleCursorOnce sync.Once
	titleCursorSyms titleCursorLibs
)

func (l *nativeLibs) titleCursor() *titleCursorLibs {
	titleCursorOnce.Do(func() {
		r := l.resolved
		if r == nil {
			return
		}
		bindOptional(&titleCursorSyms.gtkWindowGetTitle, r.GTK, "gtk_window_get_title")
		bindOptional(&titleCursorSyms.gdkDevicePositionDouble, r.GDK, "gdk_device_get_position_double")
		bindOptional(&titleCursorSyms.gdkDisplayGetDefaultGroup, r.GDK, "gdk_display_get_default_group")
		bindOptional(&titleCursorSyms.gdkWindowGetScaleFactor, r.GDK, "gdk_window_get_scale_factor")
		bindOptional(&titleCursorSyms.gdkWaylandDisplayGetType, r.GDK, "gdk_wayland_display_get_type")
		bindOptional(&titleCursorSyms.gTypeCheckInstanceIsA, r.GObject, "g_type_check_instance_is_a")
	})
	return &titleCursorSyms
}

// Title returns the native GtkWindow title (tao Window::title:
// gtk_window_get_title, "" when unset).
func (w *Window) Title() (string, error) {
	if _, _, ok := w.liveHandles(); !ok {
		return "", ErrWindowClosed
	}
	syms := w.libs.titleCursor()
	if syms.gtkWindowGetTitle == nil {
		return "", errors.New("gtk_window_get_title is unavailable")
	}
	var title string
	err := ErrWindowClosed
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		err = nil
		title = cStringToGo(syms.gtkWindowGetTitle(gtkWin))
	})
	return title, err
}

// WindowTitle returns the native title of the window matching label.
func (a *App) WindowTitle(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	return w.Title()
}

// CursorPosition returns the pointer position in physical pixels like tao's
// Linux cursor_position: the default seat's pointer position (logical, root
// window coordinates) scaled by the default group window's scale factor. On
// Wayland, where clients cannot read the global pointer, tao returns (0, 0) and
// so does this.
func (a *App) CursorPosition() (float64, float64, error) {
	l := a.libs
	if l == nil || l.gdkDisplayGetDefault == nil || l.gdkDisplayGetDefaultSeat == nil || l.gdkSeatGetPointer == nil {
		return 0, 0, errors.New("GDK pointer API is unavailable")
	}
	syms := l.titleCursor()
	if syms.gdkDevicePositionDouble == nil || syms.gdkDisplayGetDefaultGroup == nil || syms.gdkWindowGetScaleFactor == nil {
		return 0, 0, errors.New("GDK pointer position API is unavailable")
	}
	var x, y float64
	err := errors.New("no default GDK display")
	DispatchMainSync(func() {
		display := l.gdkDisplayGetDefault()
		if display == 0 {
			return
		}
		if isWaylandDisplay(syms, display) {
			x, y, err = 0, 0, nil
			return
		}
		seat := l.gdkDisplayGetDefaultSeat(display)
		if seat == 0 {
			err = errors.New("no default GDK seat")
			return
		}
		pointer := l.gdkSeatGetPointer(seat)
		if pointer == 0 {
			err = errors.New("no GDK pointer device")
			return
		}
		group := syms.gdkDisplayGetDefaultGroup(display)
		if group == 0 {
			err = errors.New("no GDK default group window")
			return
		}
		var screen uintptr
		var lx, ly float64
		syms.gdkDevicePositionDouble(pointer, &screen, &lx, &ly)
		scale := float64(syms.gdkWindowGetScaleFactor(group))
		if scale <= 0 {
			scale = 1
		}
		x, y, err = lx*scale, ly*scale, nil
	})
	return x, y, err
}

// isWaylandDisplay reports whether display is a GdkWaylandDisplay (tao's
// is_wayland). Without the Wayland backend symbol the display cannot be one.
func isWaylandDisplay(syms *titleCursorLibs, display uintptr) bool {
	if syms.gdkWaylandDisplayGetType == nil || syms.gTypeCheckInstanceIsA == nil {
		return false
	}
	return syms.gTypeCheckInstanceIsA(display, syms.gdkWaylandDisplayGetType()) != 0
}

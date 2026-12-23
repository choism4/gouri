//go:build linux && (!android || !gouri_port)

package linux

import (
	"errors"
	"fmt"
	"sync"
)

// Window flag names of plugin.WindowFlagsController handled here.
const (
	windowFlagEnabled                = "enabled"
	windowFlagFocusable              = "focusable"
	windowFlagAlwaysOnBottom         = "alwaysOnBottom"
	windowFlagIgnoreCursorEvents     = "ignoreCursorEvents"
	windowFlagContentProtected       = "contentProtected"
	windowFlagSkipTaskbar            = "skipTaskbar"
	windowFlagVisibleOnAllWorkspaces = "visibleOnAllWorkspaces"
)

// cairoRectangleInt is cairo_rectangle_int_t.
type cairoRectangleInt struct {
	x, y, width, height int32
}

// behaviourLibs holds the optional GTK and cairo symbols for the behaviour
// flags. cairo is a dependency of GDK, so its symbols resolve from the GDK
// handle.
type behaviourLibs struct {
	gtkWidgetSetSensitive            func(widget uintptr, sensitive int32)
	gtkWidgetGetSensitive            func(widget uintptr) int32
	gtkWindowSetAcceptFocus          func(window uintptr, setting int32)
	gtkWindowSetKeepBelow            func(window uintptr, setting int32)
	gtkWindowStick                   func(window uintptr)
	gtkWindowUnstick                 func(window uintptr)
	gtkWidgetInputShapeCombineRegion func(widget, region uintptr)
	cairoRegionCreateRectangle       func(rect *cairoRectangleInt) uintptr
	cairoRegionDestroy               func(region uintptr)
}

var (
	behaviourOnce sync.Once
	behaviourSyms behaviourLibs
)

func (l *nativeLibs) behaviour() *behaviourLibs {
	behaviourOnce.Do(func() {
		r := l.resolved
		if r == nil {
			return
		}
		bindOptional(&behaviourSyms.gtkWidgetSetSensitive, r.GTK, "gtk_widget_set_sensitive")
		bindOptional(&behaviourSyms.gtkWidgetGetSensitive, r.GTK, "gtk_widget_get_sensitive")
		bindOptional(&behaviourSyms.gtkWindowSetAcceptFocus, r.GTK, "gtk_window_set_accept_focus")
		bindOptional(&behaviourSyms.gtkWindowSetKeepBelow, r.GTK, "gtk_window_set_keep_below")
		bindOptional(&behaviourSyms.gtkWindowStick, r.GTK, "gtk_window_stick")
		bindOptional(&behaviourSyms.gtkWindowUnstick, r.GTK, "gtk_window_unstick")
		bindOptional(&behaviourSyms.gtkWidgetInputShapeCombineRegion, r.GTK, "gtk_widget_input_shape_combine_region")
		bindOptional(&behaviourSyms.cairoRegionCreateRectangle, r.GDK, "cairo_region_create_rectangle")
		bindOptional(&behaviourSyms.cairoRegionDestroy, r.GDK, "cairo_region_destroy")
	})
	return &behaviourSyms
}

func isBehaviourFlag(flag string) bool {
	switch flag {
	case windowFlagEnabled, windowFlagFocusable, windowFlagAlwaysOnBottom, windowFlagIgnoreCursorEvents,
		windowFlagContentProtected, windowFlagSkipTaskbar, windowFlagVisibleOnAllWorkspaces:
		return true
	}
	return false
}

// setBehaviourFlag applies a behaviour flag the way tao and Tauri do on Linux.
func (w *Window) setBehaviourFlag(flag string, value bool) error {
	if flag == windowFlagContentProtected {
		// Neither X11 nor Wayland lets a client keep its window out of screen
		// capture (tao: unsupported). Off is what every window already is.
		if value {
			return fmt.Errorf("linux: no display server API excludes a window from capture: %w", errors.ErrUnsupported)
		}
		return nil
	}
	syms := w.libs.behaviour()
	var missing string
	switch flag {
	case windowFlagEnabled:
		if syms.gtkWidgetSetSensitive == nil {
			missing = "gtk_widget_set_sensitive"
		}
	case windowFlagFocusable:
		if syms.gtkWindowSetAcceptFocus == nil {
			missing = "gtk_window_set_accept_focus"
		}
	case windowFlagAlwaysOnBottom:
		if syms.gtkWindowSetKeepBelow == nil {
			missing = "gtk_window_set_keep_below"
		}
	case windowFlagIgnoreCursorEvents:
		if syms.gtkWidgetInputShapeCombineRegion == nil || syms.cairoRegionCreateRectangle == nil || syms.cairoRegionDestroy == nil {
			missing = "gtk_widget_input_shape_combine_region"
		}
	case windowFlagSkipTaskbar:
		if w.libs.gtkWindowSetSkipTaskbarHint == nil {
			missing = "gtk_window_set_skip_taskbar_hint"
		}
	case windowFlagVisibleOnAllWorkspaces:
		if syms.gtkWindowStick == nil || syms.gtkWindowUnstick == nil {
			missing = "gtk_window_stick"
		}
	}
	if missing != "" {
		return fmt.Errorf("linux: %s is unavailable", missing)
	}

	err := ErrWindowClosed
	DispatchMainSync(func() {
		gtkWin, wv, ok := w.liveHandles()
		if !ok {
			return
		}
		err = nil
		switch flag {
		case windowFlagEnabled:
			syms.gtkWidgetSetSensitive(gtkWin, gbool(value))
			// GTK clears the toplevel's focus widget when a window becomes
			// insensitive and does not restore it automatically on re-enable.
			// Restore WebView widget focus when re-enabling an active window.
			if value && wv != 0 && w.libs.gtkWidgetGrabFocus != nil &&
				w.libs.gtkWindowIsActive != nil && w.libs.gtkWindowIsActive(gtkWin) != 0 {
				w.libs.gtkWidgetGrabFocus(wv)
			}
		case windowFlagFocusable:
			syms.gtkWindowSetAcceptFocus(gtkWin, gbool(value))
		case windowFlagAlwaysOnBottom:
			syms.gtkWindowSetKeepBelow(gtkWin, gbool(value))
		case windowFlagIgnoreCursorEvents:
			if !value {
				syms.gtkWidgetInputShapeCombineRegion(gtkWin, 0)
				return
			}
			// tao's input shape: a 1x1 region, so pointer events pass through.
			region := syms.cairoRegionCreateRectangle(&cairoRectangleInt{width: 1, height: 1})
			if region == 0 {
				err = errors.New("linux: cairo_region_create_rectangle failed")
				return
			}
			syms.gtkWidgetInputShapeCombineRegion(gtkWin, region)
			syms.cairoRegionDestroy(region)
		case windowFlagSkipTaskbar:
			w.libs.gtkWindowSetSkipTaskbarHint(gtkWin, gbool(value))
			if w.libs.gtkWindowSetSkipPagerHint != nil {
				w.libs.gtkWindowSetSkipPagerHint(gtkWin, gbool(value))
			}
		case windowFlagVisibleOnAllWorkspaces:
			if value {
				syms.gtkWindowStick(gtkWin)
			} else {
				syms.gtkWindowUnstick(gtkWin)
			}
		}
	})
	return err
}

// enabled reports gtk_widget_get_sensitive, Tauri's is_enabled on Linux.
func (w *Window) enabled() (bool, error) {
	syms := w.libs.behaviour()
	if syms.gtkWidgetGetSensitive == nil {
		return false, errors.New("linux: gtk_widget_get_sensitive is unavailable")
	}
	var on bool
	err := ErrWindowClosed
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		err = nil
		on = syms.gtkWidgetGetSensitive(gtkWin) != 0
	})
	return on, err
}

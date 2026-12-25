// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package linux

import (
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

func TestWindowRequests(t *testing.T) {
	f, l := fixture(t)
	w := makeWindow(t, l, tao.DefaultWindowAttributes())
	f.drain(t)
	f.calls = nil
	f.NativeGdkDisplayGetDefaultSeat = func(uintptr) uintptr { return 9 }
	f.NativeGdkSeatGetPointer = func(uintptr) uintptr { return 10 }
	f.GtkWindowGetScreen = func(uintptr) uintptr { return 11 }
	f.GtkWidgetGetVisible = func(uintptr) int32 { return 1 }
	var warp dpi.LogicalPositionI32
	f.GdkDeviceWarp = func(_, _ uintptr, x, y int32) { warp = dpi.LogicalPositionI32{X: x, Y: y} }
	var hints []GDKWindowHints
	f.GtkWindowSetGeometryHints = func(_, _ uintptr, g *GDKGeometry, m uint32) {
		hints = append(hints, GDKWindowHints(m))
		if m&2 != 0 && g.MinWidth != 31 {
			t.Error(g)
		}
	}
	var titles []string
	f.GtkWindowSetTitle = func(_ uintptr, s string) {
		titles = append(titles, s)
		if s == "one" {
			w.SetTitle("nested")
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.SetTitle("one")
		w.SetTitle("two")
		w.SetOuterPosition(dpi.PhysicalPosition{X: 10, Y: 12})
		w.SetInnerSize(dpi.PhysicalSize{Width: 20, Height: 24})
		w.SetMinInnerSize(dpi.PhysicalSize{Width: 62, Height: 60})
		w.SetMaxInnerSize(dpi.LogicalSize{Width: 120, Height: 160})
		w.SetMinInnerSize(nil)
		w.SetInnerSizeConstraints(tao.WindowSizeConstraints{})
		w.SetVisible(false)
		w.SetVisible(true)
		w.SetResizable(true)
		w.SetClosable(true)
		w.SetMinimized(true)
		w.SetMinimized(false)
		w.SetDecorations(false)
		w.SetAlwaysOnTop(true)
		w.SetAlwaysOnBottom(false)
		w.SetVisibleOnAllWorkspaces(true)
		w.SetVisibleOnAllWorkspaces(false)
		w.RequestUserAttention(nil)
		w.SetIgnoreCursorEvents(true)
		w.SetIgnoreCursorEvents(false)
		w.SetCursorIcon(tao.CursorIconHand)
		w.SetCursorVisible(false)
		w.SetCursorVisible(true)
		w.SetCursorPosition(dpi.PhysicalPosition{X: 26, Y: 28})
		w.DragWindow()
		w.DragResizeWindow(tao.ResizeDirectionWest)
		w.SetProgressBar(tao.ProgressBarState{})
		w.SetBadgeCount(nil, nil)
	}()
	<-done
	if len(f.calls) != 0 || len(f.sources) != 1 {
		t.Fatal(f.calls, f.sources)
	}
	w.SetFocus()
	w.SetFocusable(true)
	f.drain(t)
	if !slices.Equal(titles, []string{"one", "two", "nested"}) || !slices.Equal(hints, []GDKWindowHints{2, 6, 4, 0}) || warp.X != 13 || warp.Y != 14 {
		t.Fatal(titles, hints, warp)
	}
	ordered(t, f.calls, "gtk_window_set_accept_focus", "gtk_window_move", "gtk_window_resize", "gtk_widget_hide", "gtk_widget_show_all", "gtk_window_set_resizable", "gtk_window_set_deletable", "gtk_window_iconify", "gtk_window_deiconify", "gtk_window_set_decorated", "gtk_window_set_keep_above", "gtk_window_set_keep_below", "gtk_window_stick", "gtk_window_unstick", "gtk_window_set_urgency_hint", "gdk_window_input_shape_combine_region", "gtk_widget_input_shape_combine_region", "gdk_cursor_new_from_name", "gdk_cursor_new_for_display", "gdk_cursor_new_from_name", "gtk_window_begin_move_drag", "gtk_window_begin_resize_drag", "gtk_window_present_with_time")
	w.SetMinimizable(false)
	w.SetMaximizable(false)
	w.SetImePosition(dpi.LogicalPosition{})
	if w.SetCursorGrab(true) != nil || !w.IsMinimizable() || !w.IsMaximizable() || len(f.sources) != 0 {
		t.Fatal("unsupported operation changed state")
	}
}

func TestWaylandAndResize(t *testing.T) {
	for _, wayland := range []bool{false, true} {
		f, l := fixture(t)
		l.wayland = wayland
		l.x11 = !wayland
		a := tao.DefaultWindowAttributes()
		a.Decorations = false
		opts := DefaultWindowBuilderAttributes()
		opts.DoubleBuffered = false
		win, e := (Backend{}).NewWindow(l.WindowTarget(), a, opts)
		if e != nil {
			t.Fatal(e)
		}
		w := win.(*Window)
		f.drain(t)
		if slices.Contains(f.calls, "gtk_widget_set_double_buffered") == wayland || slices.Contains(f.calls, "gtk_window_set_titlebar") != wayland {
			t.Fatal(f.calls)
		}
		f.GdkWindowGetWidth = func(uintptr) int32 { return 200 }
		f.GdkWindowGetHeight = func(uintptr) int32 { return 120 }
		f.GdkWindowGetScaleFactor = func(uintptr) int32 { return 2 }
		var cursors []string
		f.GdkCursorNewFromName = func(_ uintptr, name string) uintptr { cursors = append(cursors, name); return 0 }
		f.data = signalEvent{x: 8, y: 60, time: 1, button: 1, device: 11, rootOK: true, touchBegin: true, state: 16, changed: 16}
		f.emit(3, "motion-notify-event")
		f.emit(3, "window-state-event")
		f.emit(3, "motion-notify-event")
		f.emit(3, "touch-event")
		f.GtkWindowGetDecorated = func(uintptr) int32 { return 1 }
		f.emit(3, "button-press-event")
		if !slices.Equal(cursors, []string{"w-resize", "default"}) || !slices.Contains(f.calls, "gdk_window_begin_resize_drag_for_device") || slices.Contains(f.calls, "gtk_window_begin_resize_drag") != wayland {
			t.Fatal(cursors, f.calls)
		}
		f.waylandSurface = func(uintptr) uintptr { return 78 }
		f.xid = func(uintptr) uintptr { return 12 }
		h, err := w.RawWindowHandle06()
		if err != nil || h.Wayland != wayland || wayland != (h.Value == 78) {
			t.Fatal(h, err)
		}
		w.Close()
		l.Close()
	}
}

func TestFullscreenThemeAndAdopted(t *testing.T) {
	f, l := fixture(t)
	w := makeWindow(t, l, tao.DefaultWindowAttributes())
	f.drain(t)
	m, ok := w.CurrentMonitor()
	if !ok {
		t.Fatal("missing primary fallback")
	}
	if err := w.SetFullscreen(&tao.Fullscreen{Monitor: &m}); err != nil {
		t.Fatal(err)
	}
	mode := w.Fullscreen()
	releaseMode(mode)
	mode.Monitor = nil
	snapshot := w.Fullscreen()
	defer releaseMode(snapshot)
	m.Inner().(*MonitorHandle).Close()
	if snapshot.Monitor == nil || snapshot.Monitor.Inner().(*MonitorHandle).Ptr() == 0 {
		t.Fatal("shared mode")
	}
	w.SetFullscreen(&tao.Fullscreen{})
	w.SetFullscreen(nil)
	theme := tao.ThemeDark
	w.SetTheme(&theme)
	theme = tao.ThemeLight
	if w.Theme() != tao.ThemeDark {
		t.Fatal("shared theme")
	}
	f.drain(t)
	ordered(t, f.calls, "gtk_window_fullscreen_on_monitor", "gtk_window_fullscreen", "gtk_window_unfullscreen", "g_object_set")
	if len(l.events) != 2 {
		t.Fatal(l.events)
	}
	for i, e := range l.events {
		x := e.(tao.EventWindow)
		if x.WindowId.Inner() != WindowId(i+3) || x.Event.(tao.WindowEventThemeChanged).Theme != tao.ThemeDark {
			t.Fatal(x)
		}
	}
	w.Close()
	f.calls = nil
	adopted, e := l.target.NewFromGTKWindow(12)
	if e != nil || adopted.DefaultVBox() != 0 || adopted.GTKWindow() != 12 || len(f.sources) != 0 || slices.Contains(f.calls, "+delete-event") {
		t.Fatal(e, f.calls)
	}
	adopted.Close()
}

func TestRemoteAndWrongThread(t *testing.T) {
	f, l := fixture(t)
	f.GApplicationGetIsRemote = func(uintptr) int32 { return 1 }
	if l.RunReturn(func(tao.Event, *tao.EventLoopWindowTarget, *tao.ControlFlow) { t.Fatal("remote callback") }) != 0 {
		t.Fatal("remote status")
	}
	f.owner++
	if assertMainThread(f.gtkAPI) == nil {
		t.Fatal("wrong thread accepted")
	}
	if _, e := (Backend{}).NewWindow(l.WindowTarget(), tao.DefaultWindowAttributes(), nil); e == nil {
		t.Fatal("created on wrong thread")
	}
	f.owner--
}

// Use a distinct simulated thread id. A second post from the dispatcher
// would put the original request after the title change.
func TestWorkerFIFO(t *testing.T) {
	f, l := fixture(t)
	w := makeWindow(t, l, tao.DefaultWindowAttributes())
	f.drain(t)
	f.calls = nil
	f.GtkWidgetGetVisible = func(uintptr) int32 { return 1 }
	f.owner++
	done := make(chan error, 1)
	go func() {
		w.SetFocus()
		w.SetMaximized(false)
		err := w.SetFullscreen(&tao.Fullscreen{})
		w.SetTitle("after")
		done <- err
	}()
	err := <-done
	f.owner--
	if err != nil || len(f.calls) != 0 || w.Fullscreen() == nil {
		t.Fatal(err, f.calls)
	}
	f.drain(t)
	ordered(t, f.calls, "gtk_window_present_with_time", "gtk_window_unmaximize", "gtk_window_fullscreen", "gtk_window_set_title")
}

func TestCrossingAndScale(t *testing.T) {
	f, l := fixture(t)
	w := makeWindow(t, l, tao.DefaultWindowAttributes())
	f.drain(t)
	f.GtkWidgetGetScaleFactor = func(uintptr) int32 { return 3 }
	for _, name := range []string{"notify::scale-factor", "focus-in-event", "enter-notify-event", "leave-notify-event", "focus-out-event"} {
		if f.emit(3, name) {
			t.Fatalf("%s stopped", name)
		}
	}
	if w.ScaleFactor() != 3 || len(l.events) != 5 {
		t.Fatal(w.ScaleFactor(), l.events)
	}
	if e, ok := l.events[0].(tao.EventWindow).Event.(tao.WindowEventScaleFactorChanged); !ok || e.ScaleFactor != 3 {
		t.Fatal(l.events)
	}
	l.events = l.events[1:]
	if !l.events[0].(tao.EventWindow).Event.(tao.WindowEventFocused).Focused || l.events[3].(tao.EventWindow).Event.(tao.WindowEventFocused).Focused {
		t.Fatal(l.events)
	}
	if _, ok := l.events[1].(tao.EventWindow).Event.(tao.WindowEventCursorEntered); !ok {
		t.Fatal(l.events)
	}
	if _, ok := l.events[2].(tao.EventWindow).Event.(tao.WindowEventCursorLeft); !ok {
		t.Fatal(l.events)
	}
}

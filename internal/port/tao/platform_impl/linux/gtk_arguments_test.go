// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package linux

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// Record argument values while preserving the fixture's return values and
// side effects. Only use for scalar inputs, never for borrowed pointers.
func capture(t *testing.T, target any, want ...[]any) func() {
	t.Helper()
	field := reflect.ValueOf(target).Elem()
	original := reflect.ValueOf(field.Interface())
	var calls [][]any
	field.Set(reflect.MakeFunc(field.Type(), func(in []reflect.Value) []reflect.Value {
		var args []any
		for _, v := range in {
			args = append(args, v.Interface())
		}
		calls = append(calls, args)
		return original.Call(in)
	}))
	return func() {
		t.Helper()
		if !reflect.DeepEqual(calls, want) {
			t.Errorf("calls %v, want %v", calls, want)
		}
	}
}

func TestContextLifetime(t *testing.T) {
	f, l := fixture(t)
	for range 2 {
		if f.holds != 1 {
			t.Errorf("between runs: %d holds", f.holds)
		}
		l.RunReturn(func(_ tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
			if f.holds != 2 {
				t.Errorf("inside run: %d holds", f.holds)
			}
			*flow = tao.ControlFlowExitWithCode{}
		})
	}
	g := *f.gtkAPI
	g.GtkInitCheck = func(uintptr, uintptr) int32 { return 0 }
	if _, err := newLoop(&g, PlatformSpecificEventLoopAttributes{}); err == nil || f.holds != 1 {
		t.Fatal("failed init leaked the context", err, f.holds)
	}
	l.Close()
	if f.holds != 0 {
		t.Fatal(f.holds)
	}
}

func TestParentLifetime(t *testing.T) {
	for _, name := range []string{"build", "abandon", "failed", "destroyed", "during"} {
		t.Run(name, func(t *testing.T) {
			f, l := fixture(t)
			parent, err := l.target.RetainTransientParent(81)
			if err != nil || f.refs[81] != 1 {
				t.Fatal(err, f.refs)
			}
			f.GtkWidgetDestroy = func(h uintptr) {
				if h == 81 {
					t.Error("owned by caller")
				}
				f.emit(h, "destroy")
			}
			a := DefaultWindowBuilderAttributes()
			a.RawParent = parent
			switch name {
			case "abandon":
				l.Close()
				if f.refs[81] != 0 {
					t.Error("leaked")
				}
				return
			case "failed":
				f.GtkApplicationWindowNew = func(uintptr) uintptr { return 0 }
			case "destroyed":
				f.emit(81, "destroy")
			case "during":
				f.GtkWindowSetAcceptFocus = func(uintptr, int32) { f.emit(81, "destroy") }
			}
			var called bool
			f.GtkWindowSetTransientFor = func(child, p uintptr) {
				called = true
				if child != 3 || p != 81 || f.refs[p] != 1 {
					t.Error(child, p, f.refs)
				}
			}
			_, err = (Backend{}).NewWindow(l.WindowTarget(), tao.DefaultWindowAttributes(), a)
			if called != (name == "build") || (err == nil) != called || f.refs[81] != 0 {
				t.Error(called, err, f.refs)
			}
			if _, err = (Backend{}).NewWindow(l.WindowTarget(), tao.DefaultWindowAttributes(), a); err == nil {
				t.Error("reused parent")
			}
		})
	}
}

func TestQueueAfterPanic(t *testing.T) {
	f, l := fixture(t)
	var got []int
	l.post(func() { panic("bad request") })
	l.post(func() { got = append(got, 1) })
	id := l.source
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic at callback boundary")
			}
		}()
		f.sources[id]()
	}()
	delete(f.sources, id)
	l.post(func() { got = append(got, 2) })
	f.drain(t)
	if !slices.Equal(got, []int{1, 2}) {
		t.Fatal(got)
	}
}

func TestLoopArguments(t *testing.T) {
	f, l := fixture(t)
	defer capture(t, &f.GMainContextWakeup, []any{uintptr(90)})()
	if err := l.CreateProxy().SendEvent(1); err != nil {
		t.Fatal(err)
	}
	l.events = nil
	w := makeWindow(t, l, tao.DefaultWindowAttributes())
	f.drain(t)
	var priorities []int32
	idle := f.idle
	f.idle = func(p int32, fn func() bool) uint32 { priorities = append(priorities, p); return idle(p, fn) }
	defer capture(t, &f.GtkWindowSetResizable, []any{uintptr(3), int32(1)}, []any{uintptr(3), int32(0)})()
	f.GtkWindowGetResizable = func(uintptr) int32 { return 0 }
	w.SetMaximized(true)
	f.GtkWindowGetResizable = func(uintptr) int32 { return 1 }
	w.SetTheme(nil)
	f.drain(t)
	if !slices.Equal(priorities, []int32{0, 200}) {
		t.Error(priorities)
	}
	if len(l.events) != 2 {
		t.Fatalf("theme events %v", l.events)
	}
	for i, e := range l.events {
		ev := e.(tao.EventWindow)
		if ev.Event != (tao.WindowEventThemeChanged{Theme: tao.ThemeLight}) || ev.WindowId != tao.NewWindowId(WindowId(3+i)) {
			t.Error(ev)
		}
	}
}

func TestSignalArguments(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			f, l := fixture(t)
			defer capture(t, &f.GtkWidgetAddEvents, []any{uintptr(3), int32(1<<2 | 1<<5 | 1<<8 | 1<<22 | 1<<15 | 1<<14 | 1<<21)})()
			a := DefaultWindowBuilderAttributes()
			a.CursorMoved = enabled
			if _, err := (Backend{}).NewWindow(l.WindowTarget(), tao.DefaultWindowAttributes(), a); err != nil {
				t.Fatal(err)
			}
			f.drain(t)
			f.GdkDeviceGetWindowAtPosition = func(d uintptr, x, y *int32) uintptr { *x, *y = 13, -9; return 7 }
			f.GdkWindowGetWidth = func(uintptr) int32 { return 200 }
			f.GdkWindowGetHeight = func(uintptr) int32 { return 120 }
			f.GdkWindowGetScaleFactor = func(uintptr) int32 { return 2 }
			f.data = signalEvent{button: 2, time: 31, x: 6.9, y: 51.8, rootOK: true, device: 19}
			f.emit(3, "motion-notify-event")
			if len(l.events) != int(flag(enabled)) {
				t.Error(l.events)
			}
			if enabled && len(l.events) > 0 {
				got := l.events[0].(tao.EventWindow).Event.(tao.WindowEventCursorMoved)
				if got.Position != (dpi.PhysicalPositionF64{X: 26, Y: -18}) {
					t.Error(got)
				}
			}
			defer capture(t, &f.GtkWindowBeginResizeDrag, []any{uintptr(3), int32(3), int32(1), int32(6), int32(51), uint32(32)})()
			defer capture(t, &f.GdkWindowBeginResizeDragForDevice, []any{uintptr(7), int32(3), uintptr(19), int32(0), int32(6), int32(51), uint32(32)})()
			l.events = nil
			f.emit(3, "button-press-event")
			if l.events[0].(tao.EventWindow).Event.(tao.WindowEventMouseInput).Button != (tao.MouseButtonMiddle{}) {
				t.Error(l.events)
			}
			f.emit(3, "touch-event")
			f.data.touchBegin = true
			f.data.button = 1
			f.data.time++
			f.emit(3, "button-press-event")
			f.emit(3, "touch-event")
		})
	}
}

func TestCreationArguments(t *testing.T) {
	f, l := fixture(t)
	installFakeLinuxSys(t, &fakeLinuxSys{nextPixbuf: 71})
	icon, problem := FromRGBA([]byte{9, 8, 7, 255}, 1, 1)
	if problem != nil {
		t.Fatal(problem)
	}
	image := tao.NewIcon(icon)
	a := tao.DefaultWindowAttributes()
	a.WindowIcon = &image
	theme := tao.ThemeDark
	a.PreferredTheme = &theme
	p := DefaultWindowBuilderAttributes()
	p.RGBAVisual = true
	f.GtkWindowGetScreen = func(uintptr) uintptr { return 11 }
	f.GdkScreenGetRgbaVisual = func(screen uintptr) uintptr { return screen + 1 }
	defer capture(t, &f.GtkWidgetSetVisual, []any{uintptr(3), uintptr(12)})()
	defer capture(t, &f.GtkWindowSetIcon, []any{uintptr(3), uintptr(71)})()
	defer capture(t, &f.GObjectSet, []any{uintptr(8), "gtk-application-prefer-dark-theme", int32(1), uintptr(0)})()
	parent, err := l.target.NewFromGTKWindow(39)
	if err != nil {
		t.Fatal(err)
	}
	p.Parent = parent
	defer capture(t, &f.GtkWindowSetTransientFor, []any{uintptr(3), uintptr(39)})()
	if _, err := (Backend{}).NewWindow(l.WindowTarget(), a, p); err != nil {
		t.Fatal(err)
	}
}

func TestGeometryArguments(t *testing.T) {
	f, l := fixture(t)
	w := makeWindow(t, l, tao.DefaultWindowAttributes())
	f.drain(t)
	f.data = signalEvent{state: 2}
	f.emit(3, "window-state-event")
	if !w.IsMinimized() || w.IsMaximized() {
		t.Error("iconified")
	}
	f.data = signalEvent{state: 4}
	f.emit(3, "window-state-event")
	if w.IsMinimized() || !w.IsMaximized() {
		t.Error("maximized")
	}
	f.GdkWindowGetFrameExtents = func(h uintptr, r *GdkRectangle) { *r = GdkRectangle{X: 23, Y: 31, Width: 131, Height: 90} }
	f.data = signalEvent{rect: GdkRectangle{X: 29, Y: 37, Width: 123, Height: 80}}
	f.emit(3, "configure-event")
	if w.OuterSize() != (dpi.PhysicalSize{Width: 262, Height: 180}) {
		t.Error(w.OuterSize())
	}
	f.NativeGdkDisplayGetDefaultSeat = func(uintptr) uintptr { return 9 }
	f.NativeGdkSeatGetPointer = func(uintptr) uintptr { return 10 }
	f.GtkWindowGetScreen = func(uintptr) uintptr { return 11 }
	f.GdkDeviceGetPosition = func(_, _ uintptr, x, y *int32) { *x, *y = -12, 23 }
	defer capture(t, &f.GtkWindowResize, []any{uintptr(3), int32(37), int32(51)})()
	defer capture(t, &f.GtkWindowBeginResizeDrag, []any{uintptr(3), int32(3), int32(1), int32(-12), int32(23), uint32(0)})()
	defer capture(t, &f.GdkDeviceWarp, []any{uintptr(10), uintptr(11), int32(61), int32(79)})()
	defer capture(t, &f.GdkCursorNewForDisplay, []any{uintptr(1), int32(-2)})()
	w.SetInnerSize(dpi.PhysicalSize{Width: 74, Height: 102})
	w.DragResizeWindow(tao.ResizeDirectionWest)
	w.SetCursorPosition(dpi.PhysicalPosition{X: 6, Y: 10})
	w.SetCursorVisible(false)
	f.monitors.(*fakeDispSys).mons = []fakeMon{{ptr: 17}, {ptr: 10}, {ptr: 13}}
	f.GdkDisplayGetDefaultScreen = func(uintptr) uintptr { return 35 }
	defer capture(t, &f.GtkWindowFullscreenOnMonitor, []any{uintptr(3), uintptr(35), int32(1)})()
	m, ok := w.PrimaryMonitor()
	if !ok {
		t.Fatal("missing monitor")
	}
	defer m.Inner().(*MonitorHandle).Close()
	if err := w.SetFullscreen(&tao.Fullscreen{Monitor: &m}); err != nil {
		t.Fatal(err)
	}
	f.drain(t)
}

func TestPaintArguments(t *testing.T) {
	f, l := fixture(t)
	a := tao.DefaultWindowAttributes()
	a.Transparent = true
	a.BackgroundColor = &tao.RGBA{R: 10, G: 31, B: 202, A: 51}
	f.GtkWidgetGetStyleContext = func(uintptr) uintptr { return 81 }
	css := "window { background-color: rgba(10,31,202,0.2); }"
	defer capture(t, &f.GtkCssProviderLoadFromData, []any{uintptr(5), css, len(css), uintptr(0)})()
	defer capture(t, &f.GtkStyleContextRemoveProvider, []any{uintptr(81), uintptr(5)}, []any{uintptr(81), uintptr(5)})()
	defer capture(t, &f.GtkStyleContextAddProvider, []any{uintptr(81), uintptr(5), uint32(600)})()
	defer capture(t, &f.CairoSetSourceRgba, []any{uintptr(0), float64(10), float64(31), float64(202), 0.2})()
	defer capture(t, &f.CairoSetOperator, []any{uintptr(0), int32(1)}, []any{uintptr(0), int32(2)})()
	w := makeWindow(t, l, a)
	f.drain(t)
	f.emit(3, "draw")
	w.SetBackgroundColor(nil)
	f.drain(t)
	ordered(t, f.calls, "gtk_style_context_remove_provider", "gtk_css_provider_load_from_data", "gtk_style_context_add_provider", "cairo_set_source_rgba", "cairo_set_operator", "cairo_fill", "cairo_set_operator", "gtk_style_context_remove_provider")
}

func TestTransientParentClone(t *testing.T) {
	f, l := fixture(t)
	p, err := l.target.RetainTransientParent(81)
	if err != nil {
		t.Fatal(err)
	}
	q, err := p.Clone()
	if err != nil || f.refs[81] != 2 {
		t.Fatal(err, f.refs)
	}
	p.Close()
	if _, err = p.Clone(); err == nil {
		t.Fatal("cloned retired parent")
	}
	a := DefaultWindowBuilderAttributes()
	a.RawParent = q
	if _, err = (Backend{}).NewWindow(l.WindowTarget(), tao.DefaultWindowAttributes(), a); err != nil || f.refs[81] != 0 {
		t.Fatal(err, f.refs)
	}
}

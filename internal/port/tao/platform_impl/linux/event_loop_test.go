// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package linux

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type handler struct {
	id, object uintptr
	name       string
	fn         func(signalPtr) bool
}

type gtkFake struct {
	*gtkAPI
	calls    []string
	handlers []handler
	sources  map[uint32]func() bool
	next     uint32
	data     signalEvent
	refs     map[uintptr]int
	owner    int
	holds    int
}

func (f *gtkFake) emit(obj uintptr, name string) bool {
	for _, h := range slices.Clone(f.handlers) {
		if h.object == obj && h.name == name && h.fn != nil && h.fn(nil) {
			return true
		}
	}
	return false
}

func (f *gtkFake) drain(t *testing.T) {
	t.Helper()
	for n := 0; len(f.sources) > 0; n++ {
		if n > 100 {
			t.Fatal("idle never ended")
		}
		for id, fn := range f.sources {
			if !fn() {
				delete(f.sources, id)
			}
		}
	}
}

func fixture(t *testing.T) (*gtkFake, *EventLoop) {
	t.Helper()
	installFakeLinuxSys(t, &fakeLinuxSys{})
	g := new(gtkAPI)
	f := &gtkFake{gtkAPI: g, sources: map[uint32]func() bool{}, refs: map[uintptr]int{}, owner: os.Getpid()}
	v := reflect.ValueOf(g).Elem()
	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)
		name := v.Type().Field(i).Tag.Get("sym")
		if name == "" {
			continue
		}
		typ := field.Type()
		field.Set(reflect.MakeFunc(typ, func(in []reflect.Value) []reflect.Value {
			f.calls = append(f.calls, name)
			if typ.NumOut() == 0 {
				return nil
			}
			return []reflect.Value{reflect.Zero(typ.Out(0))}
		}))
	}
	g.thread = func() int { return f.owner }
	g.monitors = &fakeDispSys{display: 1, primary: 10, mons: []fakeMon{{ptr: 10, scale: 2}}}
	g.GMainContextDefault = func() uintptr { return 90 }
	g.GMainContextAcquire = func(uintptr) int32 { f.holds++; return 1 }
	g.GMainContextRelease = func(uintptr) { f.holds-- }
	g.GMainContextPushThreadDefault = func(uintptr) { f.holds++ }
	g.GMainContextPopThreadDefault = func(uintptr) { f.holds-- }
	g.GtkInitCheck = func(uintptr, uintptr) int32 { return 1 }
	g.GtkApplicationNew = func(*byte, uint32) uintptr { f.refs[2]++; return 2 }
	g.GApplicationRegister = func(uintptr, uintptr, *uintptr) int32 { return 1 }
	g.GApplicationActivate = func(p uintptr) { f.emit(p, "activate") }
	g.GtkApplicationWindowNew = func(uintptr) uintptr { return 3 }
	g.GtkApplicationWindowGetId = func(h uintptr) uint32 { return uint32(h) }
	g.GtkBoxNew = func(int32, int32) uintptr { return 4 }
	g.GtkCssProviderNew = func() uintptr { f.refs[5]++; return 5 }
	g.GtkImContextSimpleNew = func() uintptr { f.refs[6]++; return 6 }
	g.GtkWidgetGetWindow = func(uintptr) uintptr { return 7 }
	g.GtkWidgetGetScaleFactor = func(uintptr) int32 { return 2 }
	g.GtkWindowGetResizable = func(uintptr) int32 { return 1 }
	g.GtkWindowGetSize = func(_ uintptr, x, y *int32) { *x, *y = 200, 120 }
	g.GdkWindowGetRootOrigin = func(_ uintptr, x, y *int32) { *x, *y = 20, 10 }
	g.GtkWidgetDestroy = func(h uintptr) { f.emit(h, "destroy") }
	g.GObjectRef = func(h uintptr) uintptr { f.refs[h]++; return h }
	g.GObjectRefSink = g.GObjectRef
	g.GObjectUnref = func(h uintptr) {
		f.refs[h]--
		if f.refs[h] < 0 {
			t.Errorf("over-release %d", h)
		}
	}
	g.connect = func(o uintptr, s string, fn func(signalPtr) bool) uintptr {
		id := uintptr(len(f.handlers) + 1)
		f.calls = append(f.calls, "+"+s)
		f.handlers = append(f.handlers, handler{id, o, s, fn})
		return id
	}
	g.GSignalHandlerDisconnect = func(_, id uintptr) { f.handlers[id-1].fn = nil }
	g.idle = func(priority int32, fn func() bool) uint32 { f.next++; f.sources[f.next] = fn; return f.next }
	g.GSourceRemove = func(id uint32) int32 { delete(f.sources, id); return 1 }
	g.decode = func(string, signalPtr) signalEvent { return f.data }
	g.text = func(signalPtr) string { return "한" }
	g.windows = func(uintptr) []WindowId { return []WindowId{3, 4} }
	g.GtkSettingsGetDefault = func() uintptr { return 8 }
	l, err := newLoop(g, PlatformSpecificEventLoopAttributes{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		l.Close()
		if f.holds != 0 {
			t.Errorf("context holds after close: %d", f.holds)
		}
		for obj, n := range f.refs {
			if n != 0 {
				t.Errorf("object %d refs=%d", obj, n)
			}
		}
		if len(f.sources) != 0 {
			t.Errorf("pending sources %v", f.sources)
		}
	})
	return f, l
}

func makeWindow(t *testing.T, l *EventLoop, a tao.WindowAttributes) *Window {
	t.Helper()
	x, err := (Backend{}).NewWindow(l.WindowTarget(), a, nil)
	if err != nil {
		t.Fatal(err)
	}
	return x.(*Window)
}

func ordered(t *testing.T, calls []string, want ...string) {
	t.Helper()
	rest := calls
	for _, name := range want {
		i := slices.Index(rest, name)
		if i < 0 {
			t.Fatalf("missing or misplaced %s in %v", name, calls)
		}
		rest = rest[i+1:]
	}
}

func TestEventLoopOrder(t *testing.T) {
	f, l := fixture(t)
	proxy := l.CreateProxy().Clone()
	done := make(chan error)
	go func() { done <- proxy.SendEvent(123) }()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	l.draws = []WindowId{8, 9}
	var trace []string
	f.GtkMainIterationDo = func(block int32) int32 {
		if block != 0 {
			t.Fatal("poll blocked")
		}
		trace = append(trace, "iter")
		return 0
	}
	code := l.RunReturn(func(e tao.Event, target *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if target.Platform() != l.WindowTarget() {
			t.Fatal("target")
		}
		switch x := e.(type) {
		case tao.EventNewEvents:
			trace = append(trace, fmt.Sprintf("%T", x.Cause))
		case tao.EventRedrawRequested:
			trace = append(trace, x.WindowId.Inner().String())
			*flow = tao.ControlFlowExitWithCode{Code: 42}
		case tao.EventLoopDestroyed:
			trace = append(trace, "exit")
			*flow = tao.ControlFlowExitWithCode{Code: 3}
		default:
			trace = append(trace, fmt.Sprintf("%T", e))
		}
	})
	want := "tao.StartCausePoll iter tao.EventUser iter tao.StartCauseInit iter tao.EventMainEventsCleared iter 8 tao.EventRedrawEventsCleared iter exit"
	if code != 42 || strings.Join(trace, " ") != want || len(l.draws) != 1 {
		t.Fatal(code, trace, l.draws)
	}
	l.Close()
	if err := proxy.SendEvent("late"); err == nil {
		t.Fatal("late proxy")
	}
}

func TestWaitUntil(t *testing.T) {
	for _, expire := range []bool{false, true} {
		t.Run(fmt.Sprint(expire), func(t *testing.T) {
			f, l := fixture(t)
			start := tao.InstantNow()
			deadline := start.Add(time.Second)
			now := start
			l.now = func() tao.Instant { return now }
			steps, blocks := 0, 0
			f.GtkMainIterationDo = func(block int32) int32 {
				steps++
				if steps > 12 {
					t.Fatal("loop stalled")
				}
				if block != 0 {
					blocks++
					if expire {
						now = deadline
					}
					l.enqueue(tao.EventUser{})
				}
				return 0
			}
			code := l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
				switch x := e.(type) {
				case tao.EventRedrawEventsCleared:
					*flow = tao.ControlFlowWaitUntil{Instant: deadline}
				case tao.EventNewEvents:
					switch c := x.Cause.(type) {
					case tao.StartCauseWaitCancelled:
						if expire || c.RequestedResume == nil || !deadline.Equal(*c.RequestedResume) {
							t.Fatal(c)
						}
						*flow = tao.ControlFlowExitWithCode{Code: 9}
					case tao.StartCauseResumeTimeReached:
						if !expire || !c.Start.Equal(deadline) {
							t.Fatal(c)
						}
						*flow = tao.ControlFlowExitWithCode{Code: 9}
					}
				}
			})
			if code != 9 || blocks != 1 {
				t.Fatal(code, blocks)
			}
		})
	}
}

func TestWindowSignals(t *testing.T) {
	f, l := fixture(t)
	a := tao.DefaultWindowAttributes()
	a.Maximized = true
	a.Focused = false
	a.Transparent = true
	a.Decorations = false
	w := makeWindow(t, l, a)
	if w.OuterSize() != (dpi.PhysicalSize{Width: 40, Height: 20}) {
		t.Fatal(w.OuterSize())
	}
	f.drain(t)
	ordered(t, f.calls, "gtk_window_set_accept_focus", "gtk_window_set_default_size", "+configure-event", "gtk_window_set_deletable", "gtk_window_set_geometry_hints", "gtk_widget_set_app_paintable", "gtk_container_add", "gtk_window_set_title", "gtk_widget_set_visible", "gtk_window_set_decorated", "gtk_widget_show_all", "+draw", "+configure-event", "+window-state-event", "+notify::scale-factor", "gtk_widget_add_events", "+window-state-event", "+motion-notify-event", "+button-press-event", "+touch-event", "+delete-event", "+configure-event", "+focus-in-event", "+focus-out-event", "+enter-notify-event", "+motion-notify-event", "+leave-notify-event", "+button-press-event", "+button-release-event", "+scroll-event", "gtk_im_context_set_client_window", "gtk_im_context_focus_in", "+commit", "+key-press-event", "+key-release-event", "+window-state-event", "+draw", "gtk_window_set_skip_taskbar_hint", "gtk_window_set_skip_pager_hint")
	f.calls = nil
	f.data = signalEvent{rect: GdkRectangle{X: 5, Y: 6, Width: 201, Height: 100}}
	for range 2 {
		if f.emit(3, "configure-event") {
			t.Fatal("stopped configure")
		}
	}
	if !slices.Equal(f.calls, []string{"gtk_window_maximize", "gtk_window_set_resizable", "gdk_window_get_frame_extents", "gdk_window_get_frame_extents"}) {
		t.Fatal(f.calls)
	}
	if w.InnerSize().Width != 402 || len(l.events) != 4 {
		t.Fatal(w.InnerSize(), l.events)
	}
	if l.events[0].(tao.EventWindow).Event.(tao.WindowEventMoved).Position.X != 40 || l.events[1].(tao.EventWindow).Event.(tao.WindowEventResized).Size.Height != 200 {
		t.Fatal(l.events)
	}
	l.events = nil
	f.data = signalEvent{state: 38, changed: 6}
	f.emit(3, "window-state-event")
	if !w.IsAlwaysOnTop() || !w.IsMaximized() || !w.IsMinimized() || len(l.events) != 2 {
		t.Fatal("state")
	}
	f.emit(3, "draw")
	f.emit(3, "draw")
	if len(l.draws) != 2 {
		t.Fatal(l.draws)
	}
	ordered(t, f.calls, "gtk_window_set_accept_focus", "cairo_rectangle", "cairo_set_source_rgba", "cairo_set_operator", "cairo_fill", "cairo_set_operator")
	if !f.emit(3, "delete-event") {
		t.Fatal("delete propagated")
	}
	w.Close()
	w.Close()
	f.emit(3, "draw")
	f.emit(3, "focus-in-event")
	if len(l.events) != 4 || len(l.draws) != 2 {
		t.Fatal(l.events, l.draws)
	}
	if _, ok := l.events[3].(tao.EventWindow).Event.(tao.WindowEventDestroyed); !ok {
		t.Fatal(l.events)
	}
}

func TestKeyboardAndMouseOrder(t *testing.T) {
	f, l := fixture(t)
	makeWindow(t, l, tao.DefaultWindowAttributes())
	f.drain(t)
	f.GtkImContextFilterKeypress = func(uintptr, uintptr) int32 { f.emit(6, "commit"); return 1 }
	for _, key := range []uint32{'a', 0xffe1} {
		f.data = signalEvent{key: key, hardware: 38}
		if f.emit(3, "key-press-event") || f.emit(3, "key-release-event") {
			t.Fatal("key stopped")
		}
	}
	f.data = signalEvent{time: 8, device: 8, button: 3, x: 1, y: -2, smooth: true}
	for _, s := range []string{"motion-notify-event", "button-press-event", "button-release-event"} {
		f.emit(3, s)
		f.emit(3, s)
	}
	f.emit(3, "scroll-event")
	var got []string
	for _, e := range l.events {
		got = append(got, strings.TrimPrefix(fmt.Sprintf("%T", e.(tao.EventWindow).Event), "tao.WindowEvent"))
	}
	if strings.Join(got, " ") != "KeyboardInput ReceivedImeText KeyboardInput ModifiersChanged ReceivedImeText ModifiersChanged CursorMoved MouseInput MouseInput MouseWheel" {
		t.Fatal(got)
	}
	if l.events[5].(tao.EventWindow).Event.(tao.WindowEventModifiersChanged).Modifiers != 0 {
		t.Fatal("modifiers not cleared")
	}
	wheel := l.events[9].(tao.EventWindow).Event.(tao.WindowEventMouseWheel)
	if wheel.Phase != tao.TouchPhaseMoved || wheel.Delta != (tao.MouseScrollDeltaLineDelta{X: -1, Y: 2}) {
		t.Fatal(wheel)
	}
}

func TestReentrantDestroy(t *testing.T) {
	for _, point := range []string{"show", "configure", "skip", "ime", "maximize"} {
		t.Run(point, func(t *testing.T) {
			f, l := fixture(t)
			a := tao.DefaultWindowAttributes()
			a.Maximized = true
			kill := func(h uintptr) { f.emit(3, "destroy") }
			if point == "show" {
				f.GtkWidgetShowAll = kill
				if _, err := (Backend{}).NewWindow(l.WindowTarget(), a, nil); err == nil || slices.Contains(f.calls, "+notify::scale-factor") {
					t.Fatal("continued after show")
				}
				f.drain(t)
				return
			}
			w := makeWindow(t, l, a)
			f.drain(t)
			f.calls = nil
			switch point {
			case "configure":
				f.GtkWindowMaximize = kill
				f.emit(3, "configure-event")
			case "skip":
				f.GtkWindowSetSkipTaskbarHint = func(h uintptr, _ int32) { kill(h) }
				w.SetSkipTaskbar(true)
				w.SetTitle("stale")
			case "ime":
				f.GtkImContextFilterKeypress = func(h, ptr uintptr) int32 {
					kill(h)
					if f.refs[h] != 1 {
						t.Fatal("freed IME during call")
					}
					f.emit(h, "commit")
					return 1
				}
				f.emit(3, "key-press-event")
			case "maximize":
				f.GtkWindowMaximize = kill
				w.SetMaximized(true)
			}
			f.drain(t)
			if !w.dead.Load() || len(l.windows) != 0 || slices.Contains(f.calls, "gtk_window_set_skip_pager_hint") || slices.Contains(f.calls, "gtk_window_set_title") {
				t.Fatal(f.calls)
			}
			if _, ok := l.events[len(l.events)-1].(tao.EventWindow).Event.(tao.WindowEventDestroyed); !ok {
				t.Fatal(l.events)
			}
		})
	}
}

func TestRustLoopRecording(t *testing.T) {
	raw, err := os.ReadFile("testdata/loop/answers.txt")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")), "\n")
	if len(lines) != 426 {
		t.Fatal("incomplete recording", len(lines))
	}
	for c := tao.CursorIconDefault; c <= tao.CursorIconRowResize; c++ {
		if lines[c] != "cursor "+cursorName(c) {
			t.Fatal(c, lines[c])
		}
	}
	for _, line := range lines[35:425] {
		var scale, x, y, edge int32
		var name string
		if _, err := fmt.Sscanf(line, "edge %d %d %d %s %d", &scale, &x, &y, &name, &edge); err != nil {
			t.Fatal(err)
		}
		d, hit := hitEdge(GdkRectangle{Width: 100, Height: 50}, signalEvent{x: float64(x), y: float64(y)}, scale)
		if hit != (edge != -1) || hit && (gtkEdge(d) != edge || edgeCursor(d) != name) {
			t.Fatal(line, d, hit)
		}
	}
	f, l := fixture(t)
	if err := l.CreateProxy().SendEvent(123); err != nil {
		t.Fatal(err)
	}
	l.draws = []WindowId{8, 9}
	var out strings.Builder
	out.WriteString("loop")
	f.GtkMainIterationDo = func(block int32) int32 {
		if block != 0 || out.Len() > 300 {
			t.Fatal(out.String())
		}
		out.WriteString(" iter")
		return 0
	}
	code := l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		switch x := e.(type) {
		case tao.EventNewEvents:
			switch x.Cause.(type) {
			case tao.StartCausePoll:
				out.WriteString(" poll")
			case tao.StartCauseInit:
				out.WriteString(" init")
			}
		case tao.EventUser:
			fmt.Fprintf(&out, " user%v", x.Event)
		case tao.EventMainEventsCleared:
			out.WriteString(" main")
		case tao.EventRedrawRequested:
			fmt.Fprintf(&out, " draw%s", x.WindowId.Inner())
			*flow = tao.ControlFlowExitWithCode{Code: 42}
		case tao.EventRedrawEventsCleared:
			out.WriteString(" cleared")
		case tao.EventLoopDestroyed:
			out.WriteString(" end")
			*flow = tao.ControlFlowExitWithCode{Code: 3}
		}
	})
	fmt.Fprintf(&out, " %d", code)
	if out.String() != lines[425] {
		t.Fatal(out.String(), lines[425])
	}
}

func TestCloseDuringRun(t *testing.T) {
	f, l := fixture(t)
	w := makeWindow(t, l, tao.DefaultWindowAttributes())
	n := 0
	code := l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		n++
		if n > 8 {
			t.Fatal("close did not stop the loop")
		}
		if n == 1 {
			l.Close()
			if l.app == 0 {
				t.Fatal("released inside callback")
			}
		}
	})
	if code != 1 || l.app != 0 || !w.dead.Load() || len(f.sources) != 0 {
		t.Fatal(code, l.app, w.dead.Load(), len(f.sources))
	}
}

func TestWaitingLoopConsumesGTKDraws(t *testing.T) {
	f, l := fixture(t)
	makeWindow(t, l, tao.DefaultWindowAttributes())
	f.drain(t)
	blocks, redraws := 0, 0
	f.GtkMainIterationDo = func(block int32) int32 {
		if block != 0 {
			blocks++
			if blocks > 8 {
				t.Fatalf("%d redraws delivered, %d queued", redraws, len(l.draws))
			}
			f.emit(3, "draw")
		}
		return 0
	}
	l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if _, ok := e.(tao.EventRedrawRequested); ok {
			redraws++
		}
		*flow = tao.ControlFlowWait{}
		if redraws == 4 {
			*flow = tao.ControlFlowExit
		}
	})
	if redraws != 4 || len(l.draws) != 0 {
		t.Fatalf("redraws %d, queued %d", redraws, len(l.draws))
	}
}

func TestWorkerRedrawWakesGTK(t *testing.T) {
	f, l := fixture(t)
	w := makeWindow(t, l, tao.DefaultWindowAttributes())
	f.drain(t)
	f.calls = nil
	f.owner++
	w.RequestRedraw()
	f.owner--
	ordered(t, f.calls, "g_main_context_wakeup")
}

func TestGTKScaleChangeIsDeliveredOnce(t *testing.T) {
	f, l := fixture(t)
	w := makeWindow(t, l, tao.DefaultWindowAttributes())
	f.drain(t)
	l.events = nil
	f.GtkWidgetGetScaleFactor = func(uintptr) int32 { return 3 }
	f.emit(3, "notify::scale-factor")
	f.emit(3, "notify::scale-factor")
	if w.ScaleFactor() != 3 {
		t.Fatal(w.ScaleFactor())
	}
	if len(l.events) != 1 {
		t.Fatalf("events: %v", l.events)
	}
	e, ok := l.events[0].(tao.EventWindow).Event.(tao.WindowEventScaleFactorChanged)
	if !ok || e.ScaleFactor != 3 || e.NewInnerSize == nil || *e.NewInnerSize != w.InnerSize() {
		t.Fatalf("scale event: %+v", e)
	}
}

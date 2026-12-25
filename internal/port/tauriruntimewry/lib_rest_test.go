// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
)

func TestDevtools(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	for _, on := range []bool{true, false} {
		s := newFakeSystem(OSMacOS)
		r, w := openWindow(t, s)
		r.context.devtools = on
		d := w.Webview.Webview.Dispatcher
		check := func(want bool) {
			t.Helper()
			if s.webviews[0].devtools != want {
				t.Errorf("devtools %t: open %t", on, !want)
			}
			if open, err := d.IsDevtoolsOpen(); on && (open != want || err != nil) || !on && err != (tauriruntime.UnsupportedError{}) {
				t.Errorf("devtools %t: %t, %v", on, open, err)
			}
		}
		d.OpenDevtools()
		check(on)
		s.webviews[0].devtools = true
		d.CloseDevtools()
		if s.webviews[0].devtools == on {
			t.Errorf("devtools %t: CloseDevtools", on)
		}
	}
}

func TestDebugTexts(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	r, _ := openWindow(t, newFakeSystem(OSMacOS))
	c := r.context
	for _, tc := range []struct {
		value fmt.Stringer
		want  []string
	}{
		{c, []string{"Context {", fmt.Sprintf("main_thread_id: %d", c.mainThreadID)}},
		{r, []string{"Wry {", "event_loop"}},
		{r.Handle().(WryHandle), []string{"WryHandle {", "Context {"}},
		{c.mainThread.windows.get(0), []string{"WindowWrapper {", `label: "main"`}},
		{newWindowBuilder(newFakeSystem(OSMacOS)).(WindowBuilderWrapper), []string{"WindowBuilderWrapper {", "Tauri App"}},
	} {
		for _, want := range tc.want {
			if text := tc.value.String(); !strings.Contains(text, want) {
				t.Errorf("%q does not contain %q", text, want)
			}
		}
	}
	if label := c.mainThread.windows.get(0).Label(); label != "main" {
		t.Errorf("label %q", label)
	}
}

// The ways to the main thread that no other test takes.
func TestProxiesAndTasks(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r, w := openWindow(t, s)
	h := r.Handle().(WryHandle)
	r.context.RunThreaded(func(main *DispatcherMainThreadContext) { s.add("here %t", main == &r.context.mainThread) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.context.RunThreaded(func(main *DispatcherMainThreadContext) { s.add("elsewhere %t", main == nil) })
		r.SetDeviceEventFilter(tauriruntime.DeviceEventFilterAlways) // not on the main thread: nothing
	}()
	<-done
	r.SetDeviceEventFilter(tauriruntime.DeviceEventFilterNever)
	s.want(t, "here true", "elsewhere true", fmt.Sprintf("device filter %d", tao.DeviceEventFilterNever))

	if err := errors.Join(
		h.CreateProxy().SendEvent("by a proxy"),
		h.SendEvent(MessageTask{func() { s.add("a message") }}),
		r.context.Proxy.SendEvent(MessageTask{func() { s.add("by the message proxy") }}),
		w.Webview.Webview.Dispatcher.RunOnMainThread(func() { s.add("at once") }),
	); err != nil {
		t.Error(err)
	}
	turn(t, r, s)
	s.want(t, "at once", "event tauriruntime.RunEventUserEvent{by a proxy}", "a message", "by the message proxy",
		"event tauriruntime.RunEventExit{}")
}

// Upstream panics for these messages, as only the event loop may get them.
func TestMessagesForTheLoopOnly(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r, w := openWindow(t, s)
	for _, message := range []Message{
		MessageRequestExit{1}, MessageUserEvent{"x"},
		MessageWindow{w.ID, WindowMessageClose{}}, MessageWindow{w.ID, WindowMessageDestroy{}},
	} {
		if err := r.context.sendUserMessage(message); err != nil {
			t.Errorf("%T: %v", message, err)
		}
	}
	s.want(t)
	before := s.windows[0].redraws
	if err := r.context.sendUserMessage(MessageWindow{w.ID, WindowMessageRequestRedraw{}}); err != nil || s.windows[0].redraws != before+1 {
		t.Errorf("%d redraws, %v", s.windows[0].redraws-before, err)
	}
}

func TestOpenedURLs(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r, _ := openWindow(t, s)
		urls := []*url.URL{mustURL(t, "https://example.com/a"), mustURL(t, "app://b")}
		_ = s.loop.push(tao.EventOpened{URLs: urls})
		var got []string
		s.loop.run(r.context.eventHandler(func(event tauriruntime.RunEvent) {
			if e, ok := event.(tauriruntime.RunEventOpened); ok {
				got = append(got, "opened")
				for _, u := range e.URLs {
					got = append(got, u.String())
				}
			}
		}, true))
		want := []string{"opened", "https://example.com/a", "app://b"}
		if s.os == OSWindows || s.os == OSLinux {
			want = nil
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func TestDragDropEvents(t *testing.T) {
	at, paths := dpi.PhysicalPositionF64{X: 3, Y: -4}, []string{"a", "b"}
	for _, tc := range []struct {
		event wry.DragDropEvent
		want  tauriruntime.DragDropEvent
	}{
		{wry.DragDropEnter{Paths: paths, Position: [2]int32{3, -4}}, tauriruntime.DragDropEventEnter{Paths: paths, Position: at}},
		{wry.DragDropOver{Position: [2]int32{3, -4}}, tauriruntime.DragDropEventOver{Position: at}},
		{wry.DragDropDrop{Paths: paths, Position: [2]int32{3, -4}}, tauriruntime.DragDropEventDrop{Paths: paths, Position: at}},
		{wry.DragDropLeave{}, tauriruntime.DragDropEventLeave{}},
	} {
		if got := dragDropEvent(tc.event); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%#v: got %#v", tc.event, got)
		}
	}
}

// WindowEventWrapper::map_from_tao takes the size of the event, which parse does not on its way there.
func TestMapResized(t *testing.T) {
	size := dpi.PhysicalSize{Width: 7, Height: 8}
	r := newRuntime(t, newFakeSystem(OSMacOS))
	defer r.Close()
	got, ok := r.context.mapWindowEvent(&windowWrapper{}, tao.WindowEventResized{Size: size})
	if !ok || got != tauriruntime.WindowEvent(tauriruntime.WindowEventResized{Size: size}) {
		t.Errorf("%v, %t", got, ok)
	}
}

// Every copy of a builder releases the icon it has.
func TestBuilderCloneHasItsOwnIcon(t *testing.T) {
	s := newFakeSystem(OSMacOS)
	plain := newWindowBuilder(s)
	plain.(WindowBuilderWrapper).Clone().Close() // without an icon
	b, err := plain.Icon(tauriruntime.Icon{RGBA: make([]byte, 4), Width: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	other := b.(WindowBuilderWrapper).Clone()
	b.Close()
	b.Close()
	s.want(t, "icon new")
	if !other.HasIcon() {
		t.Error("the copy has no icon")
	}
	other.Close()
	s.want(t, "icon close")
}

// What a call does not accept is released all the same.
func TestPendingIsReleasedOnErrors(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r := newRuntime(t, s)
	s.take()
	pending := func(label string, builder tauriruntime.WindowBuilder) *tauriruntime.PendingWindow {
		p := pendingWindow(t, s, label, true)
		if builder != nil {
			p.WindowBuilder = builder
		}
		p.Webview.WebviewAttributes.Environment = tauriruntime.NewNativeRef(label, r.Handle().ReleaseOnMainThread, func() { s.add("release %s", label) })
		return p
	}
	s.windowErr = errors.New("no")
	if _, err := r.CreateWindow(pending("no-window", nil), nil); err == nil {
		t.Error("no error")
	}
	s.windowErr = nil
	s.want(t, "release no-window")
	if _, err := r.CreateWindow(pending("foreign-builder", foreignBuilder{newWindowBuilder(s)}), nil); !errors.As(err, new(tauriruntime.InvalidArgumentError)) {
		t.Error(err)
	}
	s.want(t, "release foreign-builder")
	r.Close()
	s.take()
	if _, err := r.CreateWindow(pending("too-late", nil), nil); err == nil {
		t.Error("no error")
	}
	s.want(t, "release too-late")
}

type foreignBuilder struct{ tauriruntime.WindowBuilder }

func TestPathComponents(t *testing.T) {
	cases := map[string]string{
		"a/b": "a/b", "a//b/": "a/b", "a/./b/.": "a/b", "./a": "./a", ".": ".", "a/../b": "a/../b", "/a": "/a", "//a/": "/a",
		"/": "/", "": "", "/./a": "/a",
	}
	if runtime.GOOS == "windows" {
		cases = map[string]string{`C:\a\\b\`: "C:/a/b", `C:a`: "C:a", `C:.\a`: "C:a", `\a`: "/a", `a/b`: "a/b", `.\a`: "./a"}
	}
	for path, want := range cases {
		if got := pathComponents(path); got != want {
			t.Errorf("%q: %q, want %q", path, got, want)
		}
	}
}

func TestWindowBuilderOfTheType(t *testing.T) {
	s := newFakeSystem(OSMacOS)
	config, err := tauriutils.ParseJSON(`{"identifier":"a.b","app":{"windows":[{"title":"T"}]}}`, "tauri.conf.json")
	if err != nil {
		t.Fatal(err)
	}
	if b := (Type{System: s}).NewWindowBuilderWithConfig(&config.App.Windows[0]); b.(WindowBuilderWrapper).inner.Window.Title != "T" {
		t.Error("not the title of the configuration")
	}
}

// Bounds that are set, or that a webview has when it begins to resize with its window, are kept in parts of
// the window, with the position.
func TestAutoResizeKeepsThePosition(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSWindows)
	r, w := openWindow(t, s)
	child, err := r.CreateWebview(w.ID, pendingWebview(t, "child"))
	if err != nil {
		t.Fatal(err)
	}
	window, d := s.windows[0], child.Dispatcher
	resized := func(width, height uint32, want string) {
		t.Helper()
		s.take()
		window.size = dpi.PhysicalSize{Width: width, Height: height}
		window.event(tao.WindowEventResized{Size: window.size})
		turn(t, r, s)
		if log := s.take(); len(log) != 3 || log[1] != "webview child bounds "+want {
			t.Errorf("got %q, want %s", log, want)
		}
	}
	turn(t, r, s)
	window.size = dpi.PhysicalSize{Width: 1000, Height: 1000}
	bounds := func(x, y int32, side uint32) tauriruntime.Rect {
		return tauriruntime.Rect{Position: dpi.PhysicalPosition{X: x, Y: y}, Size: dpi.PhysicalSize{Width: side, Height: side}}
	}
	if err := errors.Join(d.SetBounds(bounds(100, 200, 500)), d.SetAutoResize(true)); err != nil {
		t.Fatal(err)
	}
	resized(2000, 1000, "{{100 100} {500 250}}") // logical, with a scale factor of 2
	if err := d.SetBounds(bounds(400, 1000, 200)); err != nil {
		t.Fatal(err)
	}
	resized(1000, 3000, "{{100 1500} {50 300}}")
}

func TestMainEventsCleared(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	r, _ := openWindow(t, newFakeSystem(OSMacOS))
	cleared := 0
	if err := r.RunIteration(func(event tauriruntime.RunEvent) {
		if _, ok := event.(tauriruntime.RunEventMainEventsCleared); ok {
			cleared++
		}
	}); err != nil || cleared == 0 {
		t.Errorf("%d times, %v", cleared, err)
	}
}

func TestPluginAfterTheEnd(t *testing.T) {
	r := newRuntime(t, newFakeSystem(OSMacOS))
	r.Close()
	r.Handle().(WryHandle).Plugin(pluginFunc(func(tao.Event) bool { return false }))
}

// The webviews get the theme of the window on Windows only.
func TestThemeOfTheWebviews(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r, _ := openWindow(t, s)
		s.windows[0].event(tao.WindowEventThemeChanged{Theme: tao.ThemeDark})
		turn(t, r, s)
		want := []string{"event main tauriruntime.WindowEventThemeChanged{dark}"}
		if s.os == OSWindows {
			want = append(want, fmt.Sprintf("webview main theme %d", wry.ThemeDark))
		}
		s.want(t, append(want, "event tauriruntime.RunEventExit{}")...)
	})
}

// A message can also come from another package, which cannot name the cell of a dispatcher.
func TestReparentMessage(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r, a := openWindow(t, s)
	b, err := r.CreateWindow(pendingWindow(t, s, "b", false), nil)
	if err != nil {
		t.Fatal(err)
	}
	reply := NewReply[error]()
	if err := r.Handle().(WryHandle).SendEvent(MessageWebview{WindowID: a.ID, WebviewID: 0, Message: WebviewMessageReparent{WindowID: b.ID, Reply: reply}}); err != nil {
		t.Fatal(err)
	}
	turn(t, r, s)
	if n := len(r.context.mainThread.windows.get(b.ID).webviews); n != 1 {
		t.Errorf("%d webviews", n)
	}
}

// Without the attribute a webview has devtools if the runtime has them.
func TestDevtoolsByDefault(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	for _, on := range []bool{true, false} {
		s := newFakeSystem(OSWindows)
		r := newRuntime(t, s)
		r.context.devtools = on
		if _, err := r.CreateWindow(pendingWindow(t, s, "a", true), nil); err != nil {
			t.Fatal(err)
		}
		if on && !s.webviews[0].attributes.Devtools {
			t.Error("no devtools")
		}
	}
}

// On macOS the size of the only webview counts, but not once the window has children.
func TestInnerSizeWithChildren(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r, w := openWindow(t, s)
	if _, err := r.CreateWebview(w.ID, pendingWebview(t, "child")); err != nil {
		t.Fatal(err)
	}
	if size, err := w.Dispatcher.InnerSize(); size != s.windows[0].size || err != nil {
		t.Errorf("%v, %v", size, err)
	}
}

// Unlike other messages, a new listener goes through the queue on the main thread too.
func TestListenersAreQueued(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSWindows)
	r, w := openWindow(t, s)
	w.Dispatcher.OnWindowEvent(func(tauriruntime.WindowEvent) {})
	w.Webview.Webview.Dispatcher.OnWebviewEvent(func(tauriruntime.WebviewEvent) {})
	window := r.context.mainThread.windows.get(w.ID)
	count := func() [2]int {
		return [2]int{len(window.windowEventListeners), len(window.webviews[0].webviewEventListeners)}
	}
	if n := count(); n != [2]int{} {
		t.Errorf("%v listeners before the loop runs", n)
	}
	if err := r.Handle().RequestExit(0); err != nil {
		t.Fatal(err)
	}
	var during [2]int
	if _, err := r.RunReturn(func(event tauriruntime.RunEvent) {
		if _, ok := event.(tauriruntime.RunEventExitRequested); ok {
			during = count()
		}
	}); err != nil {
		t.Fatal(err)
	}
	if during != [2]int{1, 1} {
		t.Errorf("%v listeners in the loop", during)
	}
}

// Every control flow but Exit, which is the code 0, becomes Wait at the next event.
func TestControlFlowOfAPlugin(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	c := newRuntime(t, newFakeSystem(OSLinux)).context
	for _, tc := range []struct{ before, after tao.ControlFlow }{
		{tao.ControlFlowPoll{}, tao.ControlFlowWait{}},
		{tao.ControlFlowExitWithCode{Code: 7}, tao.ControlFlowWait{}},
		{tao.ControlFlowExit, tao.ControlFlowExit},
	} {
		flow := tc.before
		c.handleEventLoop(tao.EventMainEventsCleared{}, &c.mainThread.WindowTarget, &flow,
			EventLoopIterationContext{func(tauriruntime.RunEvent) {}, c.WindowIDMap, c.mainThread.windows})
		if !flow.Equal(tc.after) {
			t.Errorf("%v becomes %v", tc.before, flow)
		}
	}
}

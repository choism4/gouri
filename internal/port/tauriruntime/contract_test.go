// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntime

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

var errTest = errors.New("cause")

// native is a native reference that counts its releases.
func native(released *int) NativeRef { return NewNativeRef("object", nil, func() { *released++ }) }

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func pendingWebview(label string) *PendingWebview {
	return must(NewPendingWebview(NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), label))
}

func newFake(t *testing.T) (fakeType, *fakeRuntime) {
	t.Helper()
	kind := fakeType{&fakeLog{}}
	return kind, must(RuntimeType(kind).New(RuntimeInitArgs{})).(*fakeRuntime)
}

func pendingWindow(kind RuntimeType, label string) *PendingWindow {
	return must(NewPendingWindow(kind.NewWindowBuilder().Title(label), label))
}

func wantErr(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func wantLines(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got\n\t%q\nwant\n\t%q", got, want)
	}
}

// app uses the runtime as tauri does: it knows only RuntimeType and what comes out of it, keeps the
// window listeners in a registry of its own, and turns the events of the runtime into its own.
type app struct {
	kind    RuntimeType
	handle  RuntimeHandle
	log     *fakeLog
	windows map[string]DetachedWindow
	// prevent keeps the window with this label open.
	prevent string
	// listeners can remove themselves, which the runtime does not offer.
	listeners []func(WindowEvent) (keep bool)
}

func (a *app) attach(w DetachedWindow) {
	a.windows[w.Label] = w
	w.Dispatcher.OnWindowEvent(func(event WindowEvent) {
		a.log.add(fmt.Sprintf("listener of %s: %s", w.Label, describe(event)))
		if e, ok := event.(WindowEventCloseRequested); ok && a.prevent == w.Label {
			if err := e.SignalTx.Send(true); err != nil {
				a.log.add(err.Error())
			}
		}
		a.listeners = slices.DeleteFunc(a.listeners, func(f func(WindowEvent) bool) bool { return !f(event) })
	})
}

func describe(event any) string {
	switch e := event.(type) {
	case WindowEventMoved:
		return fmt.Sprintf("moved to %d,%d", e.Position.X, e.Position.Y)
	case WindowEventCloseRequested:
		return "close requested"
	case WindowEventDestroyed:
		return "destroyed"
	case RunEventReady:
		return "ready"
	case RunEventExit:
		return "exit"
	case RunEventExitRequested:
		if e.Code == nil {
			return "exit requested"
		}
		return fmt.Sprintf("exit requested with %d", *e.Code)
	case RunEventUserEvent:
		return fmt.Sprintf("user event %v", e.Event)
	case RunEventWindowEvent:
		return "window " + e.Label + " " + describe(e.Event)
	case RunEventWebviewEvent:
		return "webview " + e.Label
	}
	return fmt.Sprintf("%T", event)
}

// TestContract opens a window, adds two webviews, sends events, prevents a close and ends the loop,
// with the calls coming from another goroutine as well as from the main thread.
func TestContract(t *testing.T) {
	kind, rt := newFake(t)
	a := &app{kind: kind, handle: rt.Handle(), log: kind.log, windows: map[string]DetachedWindow{}}
	proxy := rt.CreateProxy()

	// As tauri's window builder: from the config, with a menu made on the raw window.
	config := tauriutils.DefaultWindowConfig()
	pending := must(NewPendingWindow(a.kind.NewWindowBuilderWithConfig(&config), "main"))
	first := must(NewPendingWebview(must(WebviewAttributesFromConfig(&config)), "main"))
	pending.SetWebview(first)
	window := must(rt.CreateWindow(pending, func(raw RawWindow) {
		a.log.add(fmt.Sprintf("menu on %d", raw.HWND))
	}))
	a.attach(window)
	if window.Webview == nil || window.Webview.Webview.Label != "main" || window.Webview.UseHTTPSScheme {
		t.Fatalf("webview of the window: %+v", window.Webview)
	}
	wantErr(t, "window used again", second(rt.CreateWindow(pending, nil)), AlreadyUsedError{"pending window"})

	done := make(chan struct{})
	script := func() {
		defer close(done)
		// Two more webviews, one through the window and one through the handle.
		left := must(window.Dispatcher.CreateWebview(pendingWebview("left")))
		p := pendingWebview("right")
		p.NavigationHandler = func(u *url.URL) bool {
			a.log.add("navigation to " + u.AsStr())
			return u.Scheme() == "https"
		}
		p.OnPageLoadHandler = func(u *url.URL, e PageLoadEvent) { a.log.add(fmt.Sprintf("page load %d", e)) }
		right := must(a.handle.CreateWebview(window.ID, p))
		wantErr(t, "webview in no window", second(a.handle.CreateWebview(99, pendingWebview("x"))), WindowNotFoundError{})

		left.Dispatcher.OnWebviewEvent(func(WebviewEvent) { a.log.add("listener of left") })
		_ = a.handle.RunOnMainThread(func() {
			rt.c.webviewEvent(left.Dispatcher.(fakeWebviewDispatch), WebviewEventDragDrop{DragDropEventLeave{}})
		})
		for _, to := range []string{"https://a.example/", "http://b.example/"} {
			if err := right.Dispatcher.Navigate(must(url.Parse(to))); err != nil {
				t.Error(err)
			}
		}
		if got := must(right.Dispatcher.URL()); got != "https://a.example/" {
			t.Errorf("url %q", got)
		}
		if err := window.Dispatcher.SetTitle("changed"); err != nil {
			t.Error(err)
		}
		if got := must(window.Dispatcher.Title()); got != "changed" {
			t.Errorf("title %q", got)
		}
		// A listener that removes itself while it is called: in the registry of the app.
		_ = a.handle.RunOnMainThread(func() {
			a.listeners = append(a.listeners, func(e WindowEvent) bool { a.log.add("once"); return false })
		})
		_ = window.Dispatcher.SetPosition(dpi.PhysicalPosition{X: 1, Y: 2})
		_ = window.Dispatcher.SetPosition(dpi.PhysicalPosition{X: 3, Y: 4})
		if err := proxy.SendEvent("hello"); err != nil {
			t.Error(err)
		}
		// A close that is prevented, and one that is not.
		_ = a.handle.RunOnMainThread(func() { a.prevent = "main" })
		_ = window.Dispatcher.Close()
		if _, err := window.Dispatcher.Title(); err != nil {
			t.Errorf("the prevented close closed the window: %v", err)
		}
		_ = right.Dispatcher.Close()
		wantErr(t, "url of a closed webview", second(right.Dispatcher.URL()), FailedToReceiveMessageError{})
		_ = a.handle.RunOnMainThread(func() { a.prevent = "" })
		_ = window.Dispatcher.Close()
	}

	var late Sender[ExitRequestedEventAction]
	exits := 0
	code, err := rt.RunReturn(func(event RunEvent) {
		if _, ok := event.(RunEventMainEventsCleared); ok {
			return
		}
		a.log.add(describe(event))
		switch e := event.(type) {
		case RunEventReady:
			go script()
		case RunEventExitRequested:
			exits++
			late = e.Tx
			if e.Code == nil {
				// The last window is gone, but the app goes on until it asks for the end itself.
				_ = e.Tx.Send(ExitRequestedEventActionPrevent)
				_ = a.handle.RequestExit(7)
			}
		}
	})
	if err != nil || code != 7 || exits != 2 {
		t.Errorf("code %d, %v, %d exits", code, err, exits)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the calls from the other goroutine hang")
	}
	wantErr(t, "answer after the decision", late.Send(ExitRequestedEventActionPrevent), SendError{})
	wantLines(t, kind.log.take(), []string{
		"menu on 1",
		"ready",
		"webview left",
		"listener of left",
		"navigation to https://a.example/",
		"page load 0",
		"navigation to http://b.example/",
		"window main moved to 1,2",
		"listener of main: moved to 1,2",
		"once",
		"window main moved to 3,4",
		"listener of main: moved to 3,4",
		"user event hello",
		"listener of main: close requested",
		"window main close requested",
		"listener of main: close requested",
		"window main close requested",
		"builder of Tauri App released",
		"window main destroyed",
		"listener of main: destroyed",
		"exit requested",
		"exit requested with 7",
		"exit",
	})
	afterEnd(t, kind, rt, window)
}

func second[T any](_ T, err error) error { return err }

// afterEnd checks that everything fails once the loop has ended, on the main thread and elsewhere,
// and that what is given to a runtime then is released.
func afterEnd(t *testing.T, kind fakeType, rt *fakeRuntime, window DetachedWindow) {
	t.Helper()
	proxy, handle := rt.CreateProxy(), rt.Handle()
	check := func() {
		released := 0
		p := pendingWebview("late")
		p.WebviewAttributes.Environment = native(&released)
		w := pendingWindow(kind, "late").SetWebview(p)
		wantErr(t, "create window", second(handle.CreateWindow(w, nil)), FailedToSendMessageError{})
		if released != 1 {
			t.Errorf("released %d times", released)
		}
		wantLines(t, kind.log.take(), []string{"builder of late released"})
		wantErr(t, "create webview", second(handle.CreateWebview(window.ID, pendingWebview("x"))), FailedToSendMessageError{})
		wantErr(t, "run on main thread", handle.RunOnMainThread(func() { t.Error("it ran") }), FailedToSendMessageError{})
		wantErr(t, "request exit", handle.RequestExit(1), FailedToSendMessageError{})
		wantErr(t, "getter", second(window.Dispatcher.Title()), FailedToSendMessageError{})
		wantErr(t, "setter", window.Dispatcher.SetTitle("x"), FailedToSendMessageError{})
		wantErr(t, "close", window.Dispatcher.Close(), FailedToSendMessageError{})
		wantErr(t, "destroy", window.Dispatcher.Destroy(), FailedToSendMessageError{})
		wantErr(t, "proxy", proxy.SendEvent(1), EventLoopClosedError{})
		if a, b := window.Dispatcher.OnWindowEvent(func(WindowEvent) {}), window.Dispatcher.OnWindowEvent(nil); a == b {
			t.Error("listeners have the same id")
		}
	}
	check()
	elsewhere(check)
	wantErr(t, "run again", second(rt.RunReturn(func(RunEvent) {})), AlreadyUsedError{"runtime"})
	rt.Close()
}

func elsewhere(f func()) {
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	<-done
}

// TestLoopEndsWhileWaiting: a getter that was queued gets an error when the loop ends before its
// turn, and a window that was queued is released.
func TestLoopEndsWhileWaiting(t *testing.T) {
	kind, rt := newFake(t)
	window := must(rt.CreateWindow(pendingWindow(kind, "main"), nil))
	errs := make(chan error, 2)
	code, err := rt.RunReturn(func(event RunEvent) {
		switch event.(type) {
		case RunEventReady:
			_ = rt.Handle().RequestExit(3)
			go func() { errs <- second(window.Dispatcher.Title()) }()
			go func() { errs <- second(rt.Handle().CreateWindow(pendingWindow(kind, "late"), nil)) }()
			for queued := 0; queued < 3; time.Sleep(time.Millisecond) {
				rt.c.mu.Lock()
				queued = len(rt.c.queue)
				rt.c.mu.Unlock()
			}
		case RunEventExit:
			// The windows are still there, and the main thread can use them.
			if title, err := window.Dispatcher.Title(); title != "main" || err != nil {
				t.Errorf("title at the exit: %q, %v", title, err)
			}
		}
	})
	if code != 3 || err != nil {
		t.Errorf("code %d, %v", code, err)
	}
	for range 2 {
		wantErr(t, "queued", <-errs, FailedToReceiveMessageError{})
	}
	wantLines(t, kind.log.take(), []string{"builder of late released", "builder of main released"})
}

// TestListeners: every listener gets the event, in no particular order. One that is added meanwhile
// only gets the next, and a listener may destroy the window.
func TestListeners(t *testing.T) {
	kind, rt := newFake(t)
	window := must(rt.CreateWindow(pendingWindow(kind, "main"), nil))
	d := window.Dispatcher
	added := false
	d.OnWindowEvent(func(e WindowEvent) {
		kind.log.add("1 " + describe(e))
		if !added {
			added = true
			d.OnWindowEvent(func(e WindowEvent) { kind.log.add("3 " + describe(e)) })
		}
	})
	d.OnWindowEvent(func(e WindowEvent) {
		kind.log.add("2 " + describe(e))
		if m, ok := e.(WindowEventMoved); ok && m.Position.X == 2 {
			_ = d.Destroy()
		}
	})
	turn := func() {
		if err := rt.RunIteration(func(RunEvent) {}); err != nil {
			t.Fatal(err)
		}
	}
	sorted := func() []string { return slices.Sorted(slices.Values(kind.log.take())) }
	turn()
	_ = d.SetPosition(dpi.PhysicalPosition{X: 1}) // on the main thread: before it returns
	wantLines(t, sorted(), []string{"1 moved to 1,0", "2 moved to 1,0"})
	turn()
	_ = d.SetPosition(dpi.PhysicalPosition{X: 2})
	wantLines(t, sorted(), []string{"1 moved to 2,0", "2 moved to 2,0", "3 moved to 2,0"})
	turn()
	wantLines(t, sorted(), []string{"builder of main released"})
	turn()
	wantLines(t, sorted(), []string{"1 destroyed", "2 destroyed", "3 destroyed"})
	wantErr(t, "title", second(d.Title()), FailedToReceiveMessageError{})
	if err := d.SetTitle("x"); err != nil {
		t.Errorf("a setter on a window that is gone: %v", err)
	}
	rt.Close()
	rt.Close()
	wantErr(t, "iteration after Close", rt.RunIteration(func(RunEvent) {}), AlreadyUsedError{"runtime"})
}

// TestClosedWindow: from the approved close on the window cannot be used, also not in the handlers of
// its last event, and it is the last window that counts for the exit.
func TestClosedWindow(t *testing.T) {
	kind, rt := newFake(t)
	window := must(rt.CreateWindow(pendingWindow(kind, "main").SetWebview(pendingWebview("view")), nil))
	view := window.Webview.Webview.Dispatcher
	gone := func(when string) {
		wantErr(t, "title "+when, second(window.Dispatcher.Title()), FailedToReceiveMessageError{})
		wantErr(t, "url "+when, second(view.URL()), FailedToReceiveMessageError{})
		wantErr(t, "webview "+when, second(rt.Handle().CreateWebview(window.ID, pendingWebview("x"))), WindowNotFoundError{})
		if err := window.Dispatcher.SetTitle("x"); err != nil {
			t.Errorf("a setter %s: %v", when, err)
		}
	}
	events := 0
	window.Dispatcher.OnWindowEvent(func(e WindowEvent) {
		events++
		switch e.(type) {
		case WindowEventCloseRequested:
			// Not closed yet. A second close, asked for from here, finds the window closed.
			if title, err := window.Dispatcher.Title(); title != "main" || err != nil {
				t.Errorf("title while closing: %q, %v", title, err)
			}
			_ = window.Dispatcher.Destroy()
		case WindowEventDestroyed:
			gone("in the listener")
		}
	})
	_ = window.Dispatcher.Close()
	code, err := rt.RunReturn(func(e RunEvent) {
		if e, ok := e.(RunEventWindowEvent); ok && e.Event == WindowEvent(WindowEventDestroyed{}) {
			gone("in the callback")
		}
	})
	if code != 0 || err != nil || events != 2 {
		t.Errorf("code %d, %v, %d events", code, err, events)
	}
}

// TestIterationExit: as upstream, an iteration ends with RunEventExit, and the runtime goes on.
func TestIterationExit(t *testing.T) {
	kind, rt := newFake(t)
	window := must(rt.CreateWindow(pendingWindow(kind, "main"), nil))
	for range 2 {
		exits := 0
		if err := rt.RunIteration(func(e RunEvent) {
			if e == RunEvent(RunEventExit{}) {
				exits++
			}
		}); err != nil || exits != 1 {
			t.Errorf("%d exits, %v", exits, err)
		}
	}
	if _, err := window.Dispatcher.Title(); err != nil {
		t.Error(err)
	}
	rt.Close()
}

func TestMisuse(t *testing.T) {
	kind, rt := newFake(t)
	elsewhere(func() {
		wantErr(t, "run", second(rt.RunReturn(func(RunEvent) {})), WrongThreadError{})
		wantErr(t, "iteration", rt.RunIteration(func(RunEvent) {}), WrongThreadError{})
		wantErr(t, "window", second(rt.CreateWindow(pendingWindow(kind, "a"), nil)), WrongThreadError{})
		rt.Close() // does nothing
	})
	wantLines(t, kind.log.take(), []string{"builder of a released"})
	foreign := &foreignBuilder{}
	wantErr(t, "foreign builder", second(rt.CreateWindow(must(NewPendingWindow(foreign, "a")), nil)),
		InvalidArgumentError{"the window builder belongs to another runtime"})
	if foreign.closed != 1 {
		t.Errorf("closed %d times", foreign.closed)
	}
	wantErr(t, "nil window", second(rt.CreateWindow(nil, nil)), InvalidArgumentError{"the pending window is nil"})
	wantErr(t, "nil webview", second(rt.Handle().CreateWebview(1, nil)), InvalidArgumentError{"the pending webview is nil"})
	wantErr(t, "nil builder", second(NewPendingWindow(nil, "a")), InvalidArgumentError{"the window builder is nil"})
	window := must(rt.CreateWindow(pendingWindow(kind, "main"), nil))
	wantErr(t, "nil position", window.Dispatcher.SetPosition(nil), InvalidArgumentError{"the position is nil"})

	// Methods that other systems have.
	if err := rt.Handle().SetDockVisibility(true); err != nil {
		t.Error(err)
	}
	wantErr(t, "data store", rt.Handle().RemoveDataStore([16]byte{}, nil), errors.ErrUnsupported)
	defer func(old string) { goos = old }(goos)
	goos = "darwin"
	wantErr(t, "any thread", second(kind.NewAnyThread(RuntimeInitArgs{})), UnsupportedError{})
	goos = "linux"
	elsewhere(func() {
		if other := must(kind.NewAnyThread(RuntimeInitArgs{})); other.RunIteration(func(RunEvent) {}) != nil {
			t.Error("the thread that made the runtime cannot use it")
		}
	})
	wantErr(t, "icon", second(kind.NewWindowBuilder().Icon(Icon{Width: 1, Height: 1})), errTest)
}

type foreignBuilder struct {
	WindowBuilder
	closed int
}

func (b *foreignBuilder) Close() { b.closed++ }

func TestPendingOwnership(t *testing.T) {
	kind := fakeType{&fakeLog{}}
	refs := func() (*PendingWebview, *int) {
		released := new(int)
		a := NewWebviewAttributes(tauriutils.DefaultWebviewUrl())
		a.Environment, a.RelatedView, a.WebviewConfiguration = native(released), native(released), native(released)
		return must(NewPendingWebview(a, "w")), released
	}

	p, released := refs()
	p.Close()
	p.Close()
	if *released != 3 {
		t.Errorf("released %d times", *released)
	}
	wantErr(t, "take after close", second(p.Take()), AlreadyUsedError{"pending webview"})

	p, released = refs()
	p.NavigationHandler = func(*url.URL) bool { return true }
	p.RegisterUriSchemeProtocol("a", nil)
	p.URL = "a://b"
	taken := must(p.Take())
	p.Close()
	if *released != 0 || taken.NavigationHandler == nil || len(taken.UriSchemeProtocols) != 1 || taken.URL != "a://b" || taken.Label != "w" {
		t.Errorf("released %d, %+v", *released, taken)
	}
	if p.WebviewAttributes.Environment.Get() != nil || p.UriSchemeProtocols != nil {
		t.Errorf("the taken value is still in %+v", p)
	}
	wantErr(t, "take twice", second(p.Take()), AlreadyUsedError{"pending webview"})
	taken.Close()
	if *released != 3 {
		t.Errorf("released %d times", *released)
	}

	// SetWebview drops the one before, but not the same one.
	one, releasedOne := refs()
	two, releasedTwo := refs()
	w := pendingWindow(kind, "w").SetWebview(one).SetWebview(one)
	if *releasedOne != 0 {
		t.Errorf("the same webview was released")
	}
	w.SetWebview(two)
	if *releasedOne != 3 || *releasedTwo != 0 {
		t.Errorf("released %d and %d", *releasedOne, *releasedTwo)
	}
	inner := must(w.Take())
	if w.WindowBuilder != nil || w.Webview != nil {
		t.Errorf("the taken value is still in %+v", w)
	}
	w.Close()
	inner.Close()
	inner.Close()
	if *releasedTwo != 3 {
		t.Errorf("released %d times", *releasedTwo)
	}
	wantLines(t, kind.log.take(), []string{"builder of w released"})

	// A label that is not valid drops what was given.
	*releasedOne = 0
	a := WebviewAttributes{Environment: native(releasedOne)}
	wantErr(t, "webview label", second(NewPendingWebview(a, "a b")), InvalidWindowLabelError{})
	wantErr(t, "window label", second(NewPendingWindow(kind.NewWindowBuilder(), "a b")), InvalidWindowLabelError{})
	if *releasedOne != 1 {
		t.Errorf("released %d times", *releasedOne)
	}
	wantLines(t, kind.log.take(), []string{"builder of default released"})
	(*PendingWindow)(nil).Close()
	(*PendingWebview)(nil).Close()
}

// TestPendingWebviewTakesEverything fails when a field is added that Take forgets.
func TestPendingWebviewTakesEverything(t *testing.T) {
	p := pendingWebview("w")
	v := reflect.ValueOf(p).Elem()
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.Func {
			f.Set(reflect.MakeFunc(f.Type(), nil))
		}
	}
	taken := reflect.ValueOf(must(p.Take())).Elem()
	for i := range taken.NumField() {
		if taken.Type().Field(i).IsExported() && taken.Field(i).IsZero() {
			t.Errorf("%s is lost", taken.Type().Field(i).Name)
		}
	}
}

func TestChannel(t *testing.T) {
	tx, rx := NewChannel[bool]()
	if _, ok := rx.TryRecv(); ok {
		t.Error("a value in an empty channel")
	}
	elsewhere(func() { _ = tx.Send(false) })
	_ = tx.Send(true)
	for _, want := range []bool{false, true} {
		if v, ok := rx.TryRecv(); v != want || !ok {
			t.Errorf("%v, %v", v, ok)
		}
	}
	_ = tx.Send(true)
	rx.Close()
	rx.Close()
	if _, ok := rx.TryRecv(); ok {
		t.Error("a value after Close")
	}
	wantErr(t, "closed", tx.Send(true), SendError{})
	wantErr(t, "zero", Sender[bool]{}.Send(true), SendError{})
	Receiver[bool]{}.Close()
	if _, ok := (Receiver[bool]{}).TryRecv(); ok {
		t.Error("a value in no channel")
	}
}

func TestDetached(t *testing.T) {
	a := DetachedWindow{ID: 1, Label: "a", Webview: &DetachedWindowWebview{DetachedWebview{Label: "v"}, true}}
	b := a.Clone()
	b.Webview.UseHTTPSScheme = false
	b.ID = 2
	if !a.Webview.UseHTTPSScheme || !a.Equal(b) || a.Equal(DetachedWindow{ID: 1}) {
		t.Errorf("%+v, %+v", a, b)
	}
	if c := (DetachedWindow{Label: "c"}).Clone(); c.Webview != nil || c.Label != "c" {
		t.Errorf("%+v", c)
	}
	v := a.Webview.Clone().Webview.Clone()
	if !v.Equal(DetachedWebview{Label: "v"}) || v.Equal(DetachedWebview{}) {
		t.Errorf("%+v", v)
	}
}

func TestNewWindowFeatures(t *testing.T) {
	size, position := &dpi.LogicalSize{Width: 1}, &dpi.LogicalPosition{X: 2}
	f := NewNewWindowFeatures(size, position, NewWindowOpener{WebView: 3})
	size.Width = 9
	f.Position().X = 9
	if f.Size().Width != 1 || f.Position().X != 2 || f.Opener().WebView != 3 {
		t.Errorf("%+v", f)
	}
	if f = NewNewWindowFeatures(nil, nil, NewWindowOpener{}); f.Size() != nil || f.Position() != nil {
		t.Errorf("%+v", f)
	}
}

func TestAttributesDoNotShare(t *testing.T) {
	base := NewWebviewAttributes(tauriutils.DefaultWebviewUrl()).WithInitializationScript("0")
	base.InitializationScripts = append(make([]InitializationScript, 0, 8), base.InitializationScripts...)
	a, b := base.WithInitializationScript("a"), base.WithInitializationScriptOnAllFrames("b")
	if len(base.InitializationScripts) != 1 || a.InitializationScripts[1].Script != "a" || b.InitializationScripts[1].Script != "b" {
		t.Errorf("%v, %v, %v", base.InitializationScripts, a.InitializationScripts, b.InitializationScripts)
	}
	effects := tauriutils.WindowEffectsConfig{Effects: []tauriutils.WindowEffect{"mica"}, Radius: new(float64)}
	a = base.WithWindowEffects(effects)
	effects.Effects[0], *effects.Radius = "blur", 1
	if a.WindowEffects.Effects[0] != "mica" || *a.WindowEffects.Radius != 0 {
		t.Errorf("%+v", a.WindowEffects)
	}
}

// TestFromConfigPerSystem has the parts of From<&WindowConfig> that the recording, made on macOS,
// does not have.
func TestFromConfigPerSystem(t *testing.T) {
	defer func(old string) { goos = old }(goos)
	config := tauriutils.DefaultWindowConfig()
	config.ScrollBarStyle = tauriutils.ScrollBarStyleFluentOverlay
	config.TrafficLightPosition = &tauriutils.LogicalPosition{X: 1, Y: 2}
	config.LimitNavigationsToAppBoundDomain = true
	config.DisableInputAccessoryView = true
	for _, system := range []string{"windows", "darwin", "linux", "ios", "android"} {
		goos = system
		a := must(WebviewAttributesFromConfig(&config))
		if got := a.ScrollBarStyle == ScrollBarStyleFluentOverlay; got != (system == "windows") {
			t.Errorf("%s: scrollbar %v", system, a.ScrollBarStyle)
		}
		if got := a.TrafficLightPosition == dpi.Position(dpi.LogicalPosition{X: 1, Y: 2}); got != (system == "darwin") {
			t.Errorf("%s: position %v", system, a.TrafficLightPosition)
		}
		if a.LimitNavigationsToAppBoundDomains != (system == "ios") || (a.InputAccessoryViewBuilder != nil) != (system == "ios") {
			t.Errorf("%s: %+v", system, a)
		}
		if a.InputAccessoryViewBuilder != nil && a.InputAccessoryViewBuilder(1) != nil {
			t.Error("there is an accessory view")
		}
	}
	proxy := "no url"
	config.ProxyURL = &proxy
	wantErr(t, "proxy", second(WebviewAttributesFromConfig(&config)), InvalidProxyURLError{})
	wantErr(t, "nil", second(WebviewAttributesFromConfig(nil)), InvalidArgumentError{"the window config is nil"})
}

func TestOnWebviewCreated(t *testing.T) {
	p := pendingWebview("w")
	p.WithOnWebviewCreated(func(c CreationContext) error { return c.Env.(error) })
	wantErr(t, "handler", p.OnWebviewCreated(CreationContext{Env: errTest}), errTest)
}

// TestWebviewIdentity: closing a webview does not wait for a turn of the loop, unlike closing a
// window. Moving one is seen by every copy of its dispatcher, and a dispatcher never finds another
// webview with the same label.
func TestWebviewIdentity(t *testing.T) {
	kind, rt := newFake(t)
	a := must(rt.CreateWindow(pendingWindow(kind, "a").SetWebview(pendingWebview("view")), nil))
	b := must(rt.CreateWindow(pendingWindow(kind, "b"), nil))
	view := a.Webview.Webview.Dispatcher
	copied := a.Webview.Webview.Clone().Dispatcher
	turn := func() {
		if err := rt.RunIteration(func(RunEvent) {}); err != nil {
			t.Fatal(err)
		}
	}

	if err := view.Reparent(b.ID); err != nil {
		t.Fatal(err)
	}
	_ = a.Dispatcher.Destroy()
	turn()
	turn()
	if rt.c.windows[a.ID] != nil {
		t.Error("window a is still there")
	}
	if _, err := copied.URL(); err != nil {
		t.Error("a copy of the dispatcher has lost the webview:", err)
	}

	if err := view.Close(); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "url right after Close", second(view.URL()), FailedToReceiveMessageError{})
	wantErr(t, "move of a closed webview", view.Reparent(b.ID), FailedToSendMessageError{})
	again := must(rt.CreateWebview(b.ID, pendingWebview("view")))
	wantErr(t, "url of the old one", second(copied.URL()), FailedToReceiveMessageError{})
	if _, err := again.Dispatcher.URL(); err != nil {
		t.Error(err)
	}

	// From elsewhere the call waits for the result, also for a failure, which costs the webview.
	result := make(chan error, 1)
	go func() { result <- again.Dispatcher.Reparent(99) }()
	for len(result) == 0 {
		turn()
	}
	wantErr(t, "no such window", <-result, FailedToReceiveMessageError{})
	wantErr(t, "url after the failed move", second(again.Dispatcher.URL()), FailedToReceiveMessageError{})

	if err := b.Dispatcher.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Dispatcher.Title(); err != nil {
		t.Error("the window is closed when Close returns, not in the next turn")
	}
	rt.Close()
}

// TestNilCallbacks: a nil listener gets an ID and is never called, a method that can return an error
// does, and the others do nothing. The callback for the raw window is optional.
func TestNilCallbacks(t *testing.T) {
	kind, rt := newFake(t)
	w := must(rt.CreateWindow(pendingWindow(kind, "main").SetWebview(pendingWebview("main")), nil))
	view := w.Webview.Webview.Dispatcher
	invalid := InvalidArgumentError{"the callback is nil"}
	if a, b := w.Dispatcher.OnWindowEvent(nil), w.Dispatcher.OnWindowEvent(nil); a == b {
		t.Error("two listeners with one ID")
	}
	view.OnWebviewEvent(nil)
	wantErr(t, "RunIteration", rt.RunIteration(nil), invalid)
	_, err := rt.RunReturn(nil)
	wantErr(t, "RunReturn", err, invalid)
	wantErr(t, "RunOnMainThread", rt.Handle().RunOnMainThread(nil), InvalidArgumentError{"the function is nil"})
	rt.Handle().RunOnAndroidContext(nil)
	if err := rt.RunIteration(func(RunEvent) {}); err != nil { // registers the listeners
		t.Fatal(err)
	}
	rt.c.windowEvent(w.ID, WindowEventFocused{true})
	rt.c.webviewEvent(view.(fakeWebviewDispatch), WebviewEventDragDrop{DragDropEventLeave{}})
	rt.Close()
}

// TestNativeRef: however many copies are closed, and wherever, an object is released once, on its
// thread, and not at all if that is gone.
func TestNativeRef(t *testing.T) {
	kind, rt := newFake(t)
	main := thread()
	released := 0
	attributes := func() WebviewAttributes {
		released = 0
		ref := func() NativeRef {
			return NewNativeRef("object", rt.Handle().RunOnMainThread, func() {
				released++
				if thread() != main {
					t.Error("released on another thread")
				}
			})
		}
		a := NewWebviewAttributes(tauriutils.DefaultWebviewUrl())
		a.Environment, a.RelatedView, a.WebviewConfiguration = ref(), ref(), ref()
		return a
	}
	want := func(what string, n int) {
		t.Helper()
		if released != n {
			t.Errorf("%s: released %d times, want %d", what, released, n)
		}
	}

	a := attributes()
	b := a.WithUserAgent("x")
	b.Close()
	a.Close()
	b.Close()
	want("a copy by a setter", 3)
	if a.Environment.Get() != nil {
		t.Error("the released object is still there")
	}

	a = attributes()
	if got := a.WithIncognito(true).Environment.Take(); got != "object" || a.Environment.Take() != nil {
		t.Errorf("took %v", got)
	}
	a.Close()
	want("the taken one is the taker's", 2)

	a = attributes()
	elsewhere(func() { _, _ = NewPendingWebview(a, "a b") })
	want("a label that is not valid, not yet", 0)
	if err := rt.RunIteration(func(RunEvent) {}); err != nil {
		t.Fatal(err)
	}
	want("a label that is not valid", 3)

	a = attributes()
	handle := rt.Handle()
	rt.Close()
	elsewhere(func() {
		p := must(NewPendingWebview(a, "late"))
		wantErr(t, "webview after the end", second(handle.CreateWebview(1, p)), FailedToSendMessageError{})
	})
	want("the thread is gone", 0)
	NativeRef{}.Release()
	if (NativeRef{}).Get() != nil || (NativeRef{}).Take() != nil {
		t.Error("an object in the zero value")
	}
	_ = kind
}

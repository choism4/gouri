// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"fmt"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

var allSystems = map[string]OS{"macos": OSMacOS, "windows": OSWindows, "linux": OSLinux, "ios": OSIOS, "android": OSAndroid}

func onEverySystem(t *testing.T, f func(t *testing.T, s *fakeSystem)) {
	for name, os := range allSystems {
		t.Run(name, func(t *testing.T) { f(t, newFakeSystem(os)) })
	}
}

// closes is how often each window and webview has to be closed when the runtime has ended.
func (s *fakeSystem) closes() int {
	if s.stay && s.os == OSMacOS {
		return 0
	}
	return 1
}

// newRuntime makes a runtime. When the test is over, it has closed every window and webview once.
func newRuntime(t *testing.T, s *fakeSystem) *Wry {
	t.Helper()
	r, err := Type{System: s}.New(tauriruntime.RuntimeInitArgs{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		r.Close()
		for _, w := range s.windows {
			if w.closes != s.closes() {
				t.Errorf("window %d is closed %d times", w.id, w.closes)
			}
		}
		for _, v := range s.webviews {
			if v.closes != s.closes() {
				t.Errorf("webview %s is closed %d times", v.id, v.closes)
			}
		}
	})
	return r.(*Wry)
}

func pendingWebview(t *testing.T, label string) *tauriruntime.PendingWebview {
	t.Helper()
	p, err := tauriruntime.NewPendingWebview(tauriruntime.NewWebviewAttributes(tauriutils.WebviewUrl{}), label)
	if err != nil {
		t.Fatal(err)
	}
	p.URL = "https://example.com/"
	return p
}

func pendingWindow(t *testing.T, s *fakeSystem, label string, webview bool) *tauriruntime.PendingWindow {
	t.Helper()
	p, err := tauriruntime.NewPendingWindow(newWindowBuilder(s), label)
	if err != nil {
		t.Fatal(err)
	}
	if webview {
		p.SetWebview(pendingWebview(t, label))
	}
	return p
}

// name describes an event in the log.
func name(event tauriruntime.RunEvent) string {
	switch e := event.(type) {
	case tauriruntime.RunEventWindowEvent:
		if _, ok := e.Event.(tauriruntime.WindowEventCloseRequested); ok {
			return "event " + e.Label + " CloseRequested"
		}
		return fmt.Sprintf("event %s %T%v", e.Label, e.Event, e.Event)[0:]
	case tauriruntime.RunEventExitRequested:
		if e.Code == nil {
			return "event ExitRequested none"
		}
		return fmt.Sprintf("event ExitRequested %d", *e.Code)
	default:
		return fmt.Sprintf("event %T%v", e, e)
	}
}

// logged gives f every event after its name is in the log. MainEventsCleared is left out of the log, as
// how many there are depends on when other goroutines run.
func (s *fakeSystem) logged(f func(event tauriruntime.RunEvent)) func(tauriruntime.RunEvent) {
	return func(event tauriruntime.RunEvent) {
		if _, ok := event.(tauriruntime.RunEventMainEventsCleared); !ok {
			s.add("%s", name(event))
		}
		if f != nil {
			f(event)
		}
	}
}

// One window with one webview from Init to Exit: the user closes the window, and the runtime ends.
func TestOneWindowFromInitToExit(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r := newRuntime(t, s)
		window, err := r.CreateWindow(pendingWindow(t, s, "main", true), func(raw tauriruntime.RawWindow) {
			s.add("after window creation %d", raw.HWND)
		})
		if err != nil {
			t.Fatal(err)
		}
		if window.ID != 0 || window.Label != "main" || window.Webview.Webview.Label != "main" {
			t.Errorf("%+v", window)
		}
		window.Dispatcher.OnWindowEvent(func(e tauriruntime.WindowEvent) {
			s.add("listener %T", e)
		})
		code, err := r.RunReturn(s.logged(func(event tauriruntime.RunEvent) {
			switch e := event.(type) {
			case tauriruntime.RunEventReady:
				if url, err := window.Webview.Webview.Dispatcher.URL(); err != nil || url != "https://example.com/" {
					t.Errorf("URL %q, %v", url, err)
				}
				s.windows[0].event(tao.WindowEventCloseRequested{})
			case tauriruntime.RunEventWindowEvent:
				if _, ok := e.Event.(tauriruntime.WindowEventDestroyed); ok {
					if _, err := window.Dispatcher.Title(); err != (tauriruntime.FailedToReceiveMessageError{}) {
						t.Errorf("a getter in Destroyed: %v", err)
					}
				}
			}
		}))
		if code != 0 || err != nil {
			t.Errorf("RunReturn: %d, %v", code, err)
		}
		how := "content"
		if s.os == OSLinux {
			how = "gtk"
		}
		want := []string{
			"new event loop app=- hook=false any=false",
			"window 100 new",
			"after window creation 100",
			"context new -",
			"context - automation false",
			"webview main new " + how + " in 100",
			"event tauriruntime.RunEventReady{}",
			"listener tauriruntime.WindowEventCloseRequested",
			"event main CloseRequested",
			"window 100 close ",
			"event main tauriruntime.WindowEventDestroyed{}",
			"listener tauriruntime.WindowEventDestroyed",
			"webview main close ",
			"event ExitRequested none",
			"event tauriruntime.RunEventExit{}",
			"close event loop",
		}
		if s.os == OSIOS { // run_return is run there
			want = append(want, "exit process 0")
		}
		s.want(t, want...)

		if err := window.Dispatcher.SetTitle("x"); err != (tauriruntime.FailedToSendMessageError{}) {
			t.Errorf("after the end: %v", err)
		}
		if err := r.CreateProxy().SendEvent(1); err != (tauriruntime.EventLoopClosedError{}) {
			t.Errorf("after the end: %v", err)
		}
		if err := r.Run(s.logged(nil)); err != (tauriruntime.AlreadyUsedError{What: "runtime"}) {
			t.Errorf("a second run: %v", err)
		}
	})
}

// TestQuirkPageOutlivesItsWindow is the row in port/ARCHITECTURE.md. A window that closes takes its web
// views along only when the loop delivers Destroyed. What the page asks until then is still answered on
// the main thread, though the window is gone for whoever wants to use it.
func TestQuirkPageOutlivesItsWindow(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r := newRuntime(t, s)
		window, err := r.CreateWindow(pendingWindow(t, s, "main", true), nil)
		if err != nil {
			t.Fatal(err)
		}
		page := window.Webview.Webview.Dispatcher
		s.take()
		if _, err := r.RunReturn(s.logged(func(event tauriruntime.RunEvent) {
			switch e := event.(type) {
			case tauriruntime.RunEventReady:
				s.windows[0].event(tao.WindowEventCloseRequested{})
			case tauriruntime.RunEventWindowEvent:
				if _, ok := e.Event.(tauriruntime.WindowEventCloseRequested); !ok {
					return
				}
				// It comes to the loop before the window can report that it is destroyed, as a
				// request does that the page has sent by then.
				_ = r.context.Proxy.send(MessageTask{func() {
					s.add("request of the page")
					if err := page.RunOnMainThread(func() { s.add("command") }); err != nil {
						t.Errorf("a command: %v", err)
					}
					if err := page.WithWebview(func(any) { s.add("got the view") }, func() { s.add("no view") }); err != nil {
						t.Errorf("WithWebview: %v", err)
					}
				}})
			}
		})); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"event tauriruntime.RunEventReady{}", "event main CloseRequested", "window 100 close ",
			"request of the page", "command", "no view",
			"event main tauriruntime.WindowEventDestroyed{}", "webview main close ",
			"event ExitRequested none", "event tauriruntime.RunEventExit{}", "close event loop",
		}
		if s.os == OSIOS { // run_return is run there
			want = append(want, "exit process 0")
		}
		s.want(t, want...)
	})
}

// Closing a window from inside a callback, and from another goroutine, is queued.
func TestCloseInsideCallbacks(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r := newRuntime(t, s)
	a, err := r.CreateWindow(pendingWindow(t, s, "a", true), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.CreateWindow(pendingWindow(t, s, "b", true), nil)
	if err != nil {
		t.Fatal(err)
	}
	vetoes := 1
	a.Dispatcher.OnWindowEvent(func(e tauriruntime.WindowEvent) {
		if e, ok := e.(tauriruntime.WindowEventCloseRequested); ok && vetoes > 0 {
			vetoes--
			_ = e.SignalTx.Send(true)
			_ = a.Dispatcher.Close() // again, now without a veto
			s.add("listener done")
		}
	})
	s.take()
	done := make(chan struct{})
	code, _ := r.RunReturn(s.logged(func(event tauriruntime.RunEvent) {
		switch e := event.(type) {
		case tauriruntime.RunEventReady:
			_ = a.Dispatcher.Close()
			s.add("close returned")
		case tauriruntime.RunEventWindowEvent:
			_, destroyed := e.Event.(tauriruntime.WindowEventDestroyed)
			if destroyed && e.Label == "a" {
				go func() {
					defer close(done)
					title, err := b.Dispatcher.Title()
					s.add("title %q %v", title, err)
					_ = b.Dispatcher.Destroy()
				}()
			}
		case tauriruntime.RunEventExitRequested:
			if e.Code == nil {
				_ = e.Tx.Send(tauriruntime.ExitRequestedEventActionPrevent)
				_ = r.Handle().RequestExit(3)
			}
		}
	}))
	<-done
	if code != 3 {
		t.Errorf("code %d", code)
	}
	s.want(t,
		"event tauriruntime.RunEventReady{}", "close returned",
		"listener done", "event a CloseRequested", "event a CloseRequested",
		"window 100 close ", "event a tauriruntime.WindowEventDestroyed{}", "webview a close ",
		`title "Tauri App" <nil>`,
		"window 101 close ", "event b tauriruntime.WindowEventDestroyed{}", "webview b close ",
		"event ExitRequested none", "event ExitRequested 3", "event tauriruntime.RunEventExit{}", "close event loop")
}

// What is still open when the loop ends is dropped after the last event: the windows by ID, each before its
// webviews. A call that waits meanwhile fails, and a queued task never runs.
func TestDropOrderAtTheEnd(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSWindows)
	r := newRuntime(t, s)
	var first tauriruntime.DetachedWindow
	for _, label := range []string{"a", "b"} {
		w, err := r.CreateWindow(pendingWindow(t, s, label, true), nil)
		if err != nil {
			t.Fatal(err)
		}
		if label == "a" {
			first = w
		}
	}
	if _, err := r.CreateWebview(first.ID, pendingWebview(t, "child")); err != nil {
		t.Fatal(err)
	}
	r.Handle().(WryHandle).Plugin(pluginFunc(func(event tao.Event) bool {
		if _, ok := event.(tao.EventLoopDestroyed); ok {
			s.add("plugin LoopDestroyed")
		}
		return false
	}))
	s.take()
	answer := make(chan error, 1)
	if _, err := r.RunReturn(s.logged(func(event tauriruntime.RunEvent) {
		switch event.(type) {
		case tauriruntime.RunEventReady:
			_ = r.Handle().RequestExit(0)
		case tauriruntime.RunEventExit:
			sent := make(chan struct{})
			go func() {
				_ = r.context.Proxy.send(MessageTask{func() { t.Error("the task ran") }})
				close(sent)
				_, err := first.Dispatcher.Title()
				answer <- err
			}()
			<-sent
			// On the main thread everything still works.
			if title, err := first.Dispatcher.Title(); title != "Tauri App" || err != nil {
				t.Errorf("title %q, %v", title, err)
			}
		}
	})); err != nil {
		t.Fatal(err)
	}
	switch err := <-answer; err {
	case tauriruntime.FailedToReceiveMessageError{}, tauriruntime.FailedToSendMessageError{}:
	default:
		t.Errorf("a getter during the end: %v", err)
	}
	s.want(t, "event tauriruntime.RunEventReady{}", "event ExitRequested 0", "plugin LoopDestroyed",
		"event tauriruntime.RunEventExit{}",
		"window 100 close ", "webview a close ", "webview child close ",
		"window 101 close ", "webview b close ", "close event loop")
}

type pluginFunc func(event tao.Event) bool

func (f pluginFunc) Build(*Context) Plugin { return f }
func (f pluginFunc) OnEvent(event tao.Event, _ *tao.EventLoopWindowTarget, _ MessageProxy, _ *tao.ControlFlow, _ EventLoopIterationContext, _ *WebContextStore) bool {
	return f(event)
}

// A plugin that returns true keeps the event from the runtime, and whoever waits for it gets an error.
func TestPluginPreventsAMessage(t *testing.T) {
	s := newFakeSystem(OSLinux)
	r := newRuntime(t, s)
	h := r.Handle().(WryHandle)
	h.Plugin(pluginFunc(func(event tao.Event) bool {
		user, ok := event.(tao.EventUser)
		if !ok {
			return false
		}
		_, prevented := user.Event.(MessageEventLoopWindowTarget)
		return prevented
	}))
	_, err := r.RunReturn(s.logged(func(event tauriruntime.RunEvent) {
		if _, ok := event.(tauriruntime.RunEventReady); ok {
			go func() {
				if _, err := h.PrimaryMonitor(); err != (tauriruntime.FailedToReceiveMessageError{}) {
					t.Errorf("got %v", err)
				}
				_ = h.RequestExit(0)
			}()
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
}

// Each iteration ends with Exit, and the runtime goes on.
func TestRunIteration(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r := newRuntime(t, s)
	w, err := r.CreateWindow(pendingWindow(t, s, "main", false), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.take()
	for range 2 {
		if err := r.RunIteration(s.logged(func(event tauriruntime.RunEvent) {
			if err := r.RunIteration(func(tauriruntime.RunEvent) {}); err != (tauriruntime.AlreadyUsedError{What: "runtime"}) {
				t.Errorf("nested: %v", err)
			}
		})); err != nil {
			t.Fatal(err)
		}
	}
	if title, err := w.Dispatcher.Title(); title != "Tauri App" || err != nil {
		t.Errorf("%q, %v", title, err)
	}
	r.Close()
	r.Close()
	s.want(t, "event tauriruntime.RunEventReady{}", "event tauriruntime.RunEventExit{}", "event tauriruntime.RunEventExit{}",
		"window 100 close ", "close event loop")
	if err := newRuntime(t, newFakeSystem(OSIOS)).RunIteration(s.logged(nil)); err != (tauriruntime.UnsupportedError{}) {
		t.Errorf("iOS: %v", err)
	}
}

func TestRunExitsTheProcess(t *testing.T) {
	for _, os := range []OS{OSMacOS, OSIOS} {
		s := newFakeSystem(os)
		r := newRuntime(t, s)
		run := func(f func(tauriruntime.RunEvent)) error { return r.Run(f) }
		if os == OSIOS { // run_return is run there
			run = func(f func(tauriruntime.RunEvent)) error {
				code, err := r.RunReturn(f)
				if code != 0 {
					t.Errorf("code %d", code)
				}
				return err
			}
		}
		if err := run(func(event tauriruntime.RunEvent) {
			if _, ok := event.(tauriruntime.RunEventReady); ok {
				_ = r.Handle().RequestExit(9)
			}
		}); err != nil {
			t.Fatal(err)
		}
		if s.exitCode == nil || *s.exitCode != 9 {
			t.Errorf("exit code %v", s.exitCode)
		}
	}
}

func TestWrongThreadAndNilArguments(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r := newRuntime(t, s)
	s.take()
	done := make(chan struct{})
	go func() {
		defer close(done)
		wrong := tauriruntime.WrongThreadError{}
		if _, err := r.CreateWindow(pendingWindow(t, s, "x", true), nil); err != wrong {
			t.Error(err)
		}
		if _, err := r.CreateWebview(0, pendingWebview(t, "x")); err != wrong {
			t.Error(err)
		}
		if _, err := r.CursorPosition(); err != wrong {
			t.Error(err)
		}
		if _, err := r.RunReturn(func(tauriruntime.RunEvent) {}); err != wrong {
			t.Error(err)
		}
		if r.PrimaryMonitor() != nil || r.AvailableMonitors() != nil || r.MonitorFromPoint(0, 0) != nil {
			t.Error("a monitor from the wrong thread")
		}
		r.SetTheme(nil)
		r.Show()
		r.Close()
	}()
	<-done
	s.want(t)
	if err := r.Run(nil); err == nil {
		t.Error("a nil callback")
	}
	if err := r.Handle().RunOnMainThread(nil); err == nil {
		t.Error("a nil function")
	}
	if _, err := r.CreateWebview(5, pendingWebview(t, "x")); err != (tauriruntime.WindowNotFoundError{}) {
		t.Error(err)
	}
	if id := r.context.nextWebviewID(); id != 0 {
		t.Errorf("a failed webview used an ID: %d", id)
	}
	r.Close()
}

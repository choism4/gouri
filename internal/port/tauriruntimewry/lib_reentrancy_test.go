// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// inside runs f once, during the first native call whose line in the log begins with prefix.
func (s *fakeSystem) inside(prefix string, f func()) {
	s.onCall = func(line string) {
		if strings.HasPrefix(line, prefix) {
			s.onCall = nil
			f()
		}
	}
}

// During a native call the system can call the application back, and that calls the runtime. Upstream
// panics, as its windows are borrowed; here the call goes through, in the state of that moment.
func TestCallsFromInsideNativeCalls(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r, w := openWindow(t, s)
		main, d, page := w.Webview.Webview.Dispatcher, w.Dispatcher, "webview main "
		outer := map[string]func() error{
			"window 100 title":     func() error { return d.SetTitle("outer") },
			"window 100 resizable": func() error { return d.SetResizable(false) },
			"window 100 visible":   func() error { return d.Hide() },
			page + "eval":          func() error { return main.EvalScript("1") },
			page + "zoom":          func() error { return main.SetZoom(2) },
			page + "bounds":        func() error { return main.SetSize(dpi.PhysicalSize{Width: 1, Height: 1}) },
		}
		if !s.os.desktop() {
			delete(outer, "window 100 resizable")
		}
		for prefix, call := range outer {
			var ran bool
			s.inside(prefix, func() {
				ran = true
				if err := d.SetTitle("inner"); err != nil {
					t.Errorf("%s: %v", prefix, err)
				}
				if title, err := d.Title(); title != "inner" || err != nil {
					t.Errorf("%s: title %q, %v", prefix, title, err)
				}
				if _, err := main.URL(); err != nil {
					t.Errorf("%s: URL: %v", prefix, err)
				}
				d.OnWindowEvent(func(tauriruntime.WindowEvent) {})
				child, err := r.CreateWebview(w.ID, pendingWebview(t, "child"))
				if err == nil {
					err = child.Dispatcher.Close()
				}
				if err != nil {
					t.Errorf("%s: a child: %v", prefix, err)
				}
			})
			if err := call(); err != nil || !ran {
				t.Errorf("%s: %v, ran %t in\n%s", prefix, err, ran, strings.Join(s.take(), "\n"))
			}
		}
	})
}

// The web view goes while a native call of its own message runs.
func TestWebviewClosedInsideItsOwnCall(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSWindows)
	_, w := openWindow(t, s)
	main := w.Webview.Webview.Dispatcher
	s.take()
	s.inside("webview main bounds", func() {
		if err := main.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := main.SetSize(dpi.PhysicalSize{Width: 1, Height: 1}); err != nil {
		t.Error(err)
	}
	if log := s.take(); !slices.Contains(log, "webview main close ") {
		t.Errorf("not closed: %q", log)
	}
	if _, err := main.URL(); !errors.Is(err, tauriruntime.FailedToReceiveMessageError{}) {
		t.Errorf("after the close: %v", err)
	}
}

// The system calls back while it moves a webview. The webview is in its old window then: it can be used, a
// second move fails, and a close closes it, although the move goes on.
func TestCallsFromInsideReparent(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	for _, closed := range []bool{false, true} {
		s := newFakeSystem(OSMacOS)
		r, a := openWindow(t, s)
		b, err := r.CreateWindow(pendingWindow(t, s, "b", false), nil)
		if err != nil {
			t.Fatal(err)
		}
		d := a.Webview.Webview.Dispatcher
		s.take()
		s.inside("webview main reparent", func() {
			if _, err := d.URL(); err != nil {
				t.Errorf("URL: %v", err)
			}
			if err := d.Reparent(b.ID); err == nil {
				t.Error("a second move during the first")
			}
			if closed {
				if err := d.Close(); err != nil {
					t.Error(err)
				}
			}
		})
		if err := d.Reparent(b.ID); err != nil {
			t.Error(err)
		}
		if closed {
			s.want(t, "webview main reparent to 101", "webview main close ")
			if _, err := d.URL(); err == nil {
				t.Error("a closed webview has a URL")
			}
			continue
		}
		s.want(t, "webview main reparent to 101")
		if n, m := len(r.context.mainThread.windows.get(a.ID).webviews), len(r.context.mainThread.windows.get(b.ID).webviews); n != 0 || m != 1 {
			t.Errorf("%d and %d webviews", n, m)
		}
	}
}

// What the main thread does next after a move that another goroutine asked for finds the webview, also if
// that goroutine has not run again.
func TestCallsAfterReparentFromElsewhere(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	for range 50 {
		s := newFakeSystem(OSMacOS)
		s.stay = true
		r, a := openWindow(t, s)
		b, err := r.CreateWindow(pendingWindow(t, s, "b", false), nil)
		if err != nil {
			t.Fatal(err)
		}
		d := a.Webview.Webview.Dispatcher
		h := r.Handle()
		s.inside("webview main reparent", func() {
			_ = r.context.Proxy.send(MessageTask{func() {
				if _, err := d.URL(); err != nil {
					t.Errorf("URL: %v", err)
				}
			}})
		})
		done := make(chan error, 1)
		if _, err := r.RunReturn(func(event tauriruntime.RunEvent) {
			if _, ok := event.(tauriruntime.RunEventReady); ok {
				go func() {
					done <- d.Reparent(b.ID)
					_ = h.RequestExit(0)
				}()
			}
		}); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

// Upstream holds the list of plugins during an event, and a plugin that adds another one waits for itself.
func TestPluginAddedDuringAnEvent(t *testing.T) {
	s := newFakeSystem(OSMacOS)
	r := newRuntime(t, s)
	h := r.Handle().(WryHandle)
	added := false
	h.Plugin(pluginFunc(func(event tao.Event) bool {
		if !added {
			added = true
			s.add("first plugin %T", event)
			h.Plugin(pluginFunc(func(event tao.Event) bool {
				s.add("second plugin %T", event)
				return false
			}))
		}
		return false
	}))
	s.take()
	run(t, r, s)
	log := s.take()
	if len(log) < 2 || log[0] != "first plugin tao.EventNewEvents" || slices.Contains(log, "second plugin tao.EventNewEvents") ||
		!slices.Contains(log, "second plugin tao.EventLoopDestroyed") {
		t.Errorf("got %q", log)
	}
}

// allClosed fails unless each window and webview is closed once, or stays, and the loop is closed too, before anything
// is cleaned up.
func (s *fakeSystem) allClosed(t *testing.T, windows, webviews int, loop bool) {
	t.Helper()
	if len(s.windows) != windows || len(s.webviews) != webviews {
		t.Errorf("%d windows and %d webviews", len(s.windows), len(s.webviews))
	}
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
	if closed := slices.Contains(s.take(), "close event loop"); closed != loop {
		t.Errorf("the loop is closed: %t", closed)
	}
}

// panics says what f panics with.
func panics(f func()) (value any) {
	defer func() { value = recover() }()
	f()
	return nil
}

// Upstream a runtime that creates a window is borrowed, so it cannot be dropped then. Here Close waits for
// the end of the call.
func TestCloseWhileAWindowIsCreated(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	for name, webviews := range map[string]int{"no webview": 0, "webview": 1} {
		t.Run(name, func(t *testing.T) {
			onEverySystem(t, func(t *testing.T, s *fakeSystem) {
				r := newRuntime(t, s)
				_, err := r.CreateWindow(pendingWindow(t, s, "a", webviews == 1), func(tauriruntime.RawWindow) {
					r.Close()
					r.Close()
					r.Handle().SetTheme(nil) // the end of a call inside of the other one is not yet the end
					if s.windows[0].closes != 0 {
						t.Error("the window is closed under the call that makes it")
					}
					if _, err := r.RunReturn(func(tauriruntime.RunEvent) {}); err != (tauriruntime.AlreadyUsedError{What: "runtime"}) {
						t.Errorf("run: %v", err)
					}
				})
				if err != nil {
					t.Error(err)
				}
				s.allClosed(t, 1, webviews, true)
				if _, err := r.CreateWindow(pendingWindow(t, s, "b", false), nil); err != (tauriruntime.AlreadyUsedError{What: "runtime"}) {
					t.Errorf("after the end: %v", err)
				}
			})
		})
	}
}

// Rust drops the window when a panic unwinds through create_window. The runtime can be used afterwards.
func TestPanicWhileAWindowIsCreated(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r := newRuntime(t, s)
		if value := panics(func() {
			_, _ = r.CreateWindow(pendingWindow(t, s, "a", true), func(tauriruntime.RawWindow) { panic("hook") })
		}); value != "hook" {
			t.Fatal(value)
		}
		s.allClosed(t, 1, 0, false)
		if value := panics(func() {
			_, _ = r.CreateWindow(pendingWindow(t, s, "b", false), func(tauriruntime.RawWindow) {
				r.Close()
				panic("closed")
			})
		}); value != "closed" {
			t.Fatal(value)
		}
		s.allClosed(t, 2, 0, true)
	})
}

// The steps after the native window or webview exists can panic too.
func TestPanicAfterTheNativePart(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	transparent := func(t *testing.T, s *fakeSystem) *tauriruntime.PendingWindow {
		p := pendingWindow(t, s, "a", true)
		p.WindowBuilder = p.WindowBuilder.Transparent(true)
		return p
	}
	t.Run("surface", func(t *testing.T) {
		s := newFakeSystem(OSWindows)
		r := newRuntime(t, s)
		s.onCall = func(call string) {
			if strings.HasPrefix(call, "surface draw") {
				panic(call)
			}
		}
		if panics(func() { _, _ = r.CreateWindow(transparent(t, s), nil) }) == nil {
			t.Fatal("no panic")
		}
		s.wantTail(t, "surface close", "webview a close ", "window 100 close ")
	})
	t.Run("raw window", func(t *testing.T) {
		s := newFakeSystem(OSWindows)
		r := newRuntime(t, s)
		s.onCall = func(call string) {
			if strings.HasPrefix(call, "surface new") {
				panic(call)
			}
		}
		if panics(func() {
			_, _ = r.Handle().(WryHandle).CreateTaoWindow(func() (string, TaoWindowBuilder) {
				b := NewTaoWindowBuilder()
				b.Window.Transparent = true
				return "", b
			})
		}) == nil {
			t.Fatal("no panic")
		}
		s.allClosed(t, 1, 0, false)
	})
	t.Run("webview", func(t *testing.T) {
		s := newFakeSystem(OSLinux)
		s.resize = fakeResize{s}
		r := newRuntime(t, s)
		s.onCall = func(call string) {
			if strings.HasPrefix(call, "resize attach webview") {
				panic(call)
			}
		}
		if panics(func() { _, _ = r.CreateWindow(pendingWindow(t, s, "a", true), nil) }) == nil {
			t.Fatal("no panic")
		}
		s.wantTail(t, "webview a close ", "window 100 close ")
	})
}

// Close from the inside of other calls: while a webview is made, from WithWebview, from an iteration.
func TestCloseInsideOtherCalls(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r, w := openWindow(t, s)
		s.onCall = func(call string) {
			if strings.HasPrefix(call, "webview child ") {
				r.Close()
			}
		}
		if _, err := r.CreateWebview(w.ID, pendingWebview(t, "child")); err != nil {
			t.Error(err)
		}
		s.onCall = nil
		s.allClosed(t, 1, 2, true)
	})
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		if !s.os.desktop() {
			return
		}
		r, _ := openWindow(t, s)
		if err := r.RunIteration(func(tauriruntime.RunEvent) {
			r.Close()
			if s.windows[0].closes != 0 {
				t.Error("the window is closed under the loop")
			}
		}); err != nil {
			t.Error(err)
		}
		s.allClosed(t, 1, 1, true)
	})
}

// The hook runs the loop, which ends before the window belongs to the runtime. It is closed after the call,
// except on macOS.
func TestRunWhileAWindowIsCreated(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		s.stay = true
		r := newRuntime(t, s)
		_, err := r.Handle().CreateWindow(pendingWindow(t, s, "a", true), func(tauriruntime.RawWindow) {
			if err := r.Handle().RequestExit(0); err != nil {
				t.Error(err)
			}
			if s.os != OSIOS { // it has no RunReturn that comes back
				if _, err := r.RunReturn(func(tauriruntime.RunEvent) {}); err != nil {
					t.Error(err)
				}
			}
			if slices.Contains(s.take(), "close event loop") {
				t.Error("the loop is closed under the call")
			}
		})
		if err != nil {
			t.Error(err)
		}
		if s.os != OSIOS {
			s.allClosed(t, 1, 1, true)
		}
	})
}

func TestWorkerCloseDuringMove(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r, a := openWindow(t, s)
	b, err := r.CreateWindow(pendingWindow(t, s, "b", false), nil)
	if err != nil {
		t.Fatal(err)
	}
	d := a.Webview.Webview.Dispatcher
	s.inside("webview main reparent", func() {
		done := make(chan error, 1)
		go func() { done <- d.Close() }()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	if err := d.Reparent(b.ID); err != nil {
		t.Fatal(err)
	}
	turn(t, r, s)
	if _, err := d.URL(); err == nil {
		t.Fatal("moved webview survived its successful close")
	}
}

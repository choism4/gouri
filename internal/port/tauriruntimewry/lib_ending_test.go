package tauriruntimewry

import (
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// An exit with a window open. Upstream the window then stays until the process ends, and on macOS nothing may
// tell it that it closes. The rest of the runtime ends on every system.
func TestExitLeavesTheWindowsOfMacOS(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		if s.os == OSIOS {
			return // it has no RunReturn that comes back
		}
		s.stay = true
		r, w := openWindow(t, s)
		dropped, queued := 0, false
		code, err := r.RunReturn(func(event tauriruntime.RunEvent) {
			switch event.(type) {
			case tauriruntime.RunEventReady:
				_ = r.Handle().RequestExit(42)
			case tauriruntime.RunEventExit:
				s.take()
				// A message that the loop does not get to any more.
				done := make(chan struct{})
				go func() {
					defer close(done)
					queued = w.Webview.Webview.Dispatcher.WithWebview(func(any) { t.Error("ran") }, func() { dropped++ }) == nil
				}()
				<-done
			}
		})
		if code != 42 || err != nil {
			t.Errorf("code %d, %v", code, err)
		}
		closed := func(line string) bool {
			return strings.HasPrefix(line, "window ") || strings.HasPrefix(line, "webview ")
		}
		if log := s.take(); slices.ContainsFunc(log, closed) != (s.os != OSMacOS) || !slices.Contains(log, "close event loop") {
			t.Errorf("after the last event: %q", log)
		}
		if !queued || dropped != 1 {
			t.Errorf("the message was queued: %t, dropped %d times", queued, dropped)
		}
		if _, err := w.Dispatcher.Title(); err != (tauriruntime.FailedToSendMessageError{}) {
			t.Errorf("Title after the end: %v", err)
		}
		if _, err := r.Handle().CreateWindow(pendingWindow(t, s, "late", false), nil); err != (tauriruntime.FailedToSendMessageError{}) {
			t.Errorf("CreateWindow after the end: %v", err)
		}
		if n := len(r.context.mainThread.windows.windows); n != 0 {
			t.Errorf("the runtime still has %d windows", n)
		}
		r.Close() // does nothing more
	})
}

// Somebody who holds the window over the end does not close it either.
func TestExitLeavesAWindowThatIsLent(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	s.stay = true
	r, w := openWindow(t, s)
	window, release := WeakWindow{r.context.mainThread.windows.get(w.ID).inner}.Upgrade()
	if window == nil {
		t.Fatal("the window is gone")
	}
	_ = r.Handle().RequestExit(0)
	if _, err := r.RunReturn(func(tauriruntime.RunEvent) {}); err != nil {
		t.Fatal(err)
	}
	release()
}

// Everything is closed if the loop does not get to an exit: after a panic, which is also how a setup fails, and
// when a runtime that never ran is dropped. Here the port departs from upstream on every system, see end.
func TestOtherEndsCloseTheWindows(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		if s.os == OSIOS {
			return
		}
		r, _ := openWindow(t, s)
		if value := panics(func() { _, _ = r.RunReturn(func(tauriruntime.RunEvent) { panic("setup") }) }); value != "setup" {
			t.Fatal(value)
		}
		s.allClosed(t, 1, 1, true)
	})
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r, _ := openWindow(t, s)
		r.Close()
		s.allClosed(t, 1, 1, true)
	})
}

type popupSystem struct {
	*fakeSystem
	closes int
}

func (s *popupSystem) closePopups() { s.closes++ }

func TestExitClosesPopupsOnce(t *testing.T) {
	guitest.Headless(t, "counts popup cleanup on a fake event loop")
	s := &popupSystem{fakeSystem: newFakeSystem(OSMacOS)}
	r, err := (Type{System: s}).New(tauriruntime.RuntimeInitArgs{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.RunIteration(func(tauriruntime.RunEvent) {}); err != nil || s.closes != 0 {
		t.Fatalf("iteration: %v, closed %d times", err, s.closes)
	}
	if err := r.Handle().RequestExit(0); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunReturn(func(tauriruntime.RunEvent) {}); err != nil {
		t.Fatal(err)
	}
	r.Close()
	if s.closes != 1 {
		t.Errorf("closed popups %d times", s.closes)
	}
}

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

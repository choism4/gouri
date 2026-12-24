package tauriruntimewry

import (
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// The rule DroppedClosures of runtimetest has the ways out that every runtime has. These are the others.
func TestClosuresThatNeverRun(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	type counts struct{ ran, dropped int }
	open := func(t *testing.T, os OS) (*fakeSystem, *Wry, tauriruntime.WebviewDispatch) {
		s := newFakeSystem(os)
		r, w := openWindow(t, s)
		return s, r, w.Webview.Webview.Dispatcher
	}
	elsewhere := func(f func()) {
		done := make(chan struct{})
		go func() { defer close(done); f() }()
		<-done
	}

	t.Run("a plugin keeps the message", func(t *testing.T) {
		s, r, d := open(t, OSLinux)
		r.Handle().(WryHandle).Plugin(pluginFunc(func(event tao.Event) bool {
			_, ok := event.(tao.EventUser)
			return ok
		}))
		var got counts
		elsewhere(func() { _ = d.WithWebview(func(any) { got.ran++ }, func() { got.dropped++ }) })
		turn(t, r, s)
		if got != (counts{0, 1}) {
			t.Errorf("%+v", got)
		}
	})
	t.Run("the loop refuses the message", func(t *testing.T) {
		s, _, d := open(t, OSLinux)
		s.loop.mu.Lock()
		s.loop.closed = true
		s.loop.mu.Unlock()
		var got counts
		elsewhere(func() {
			if err := d.WithWebview(func(any) { got.ran++ }, func() { got.dropped++ }); err != (tauriruntime.FailedToSendMessageError{}) {
				t.Error(err)
			}
		})
		if got != (counts{0, 1}) {
			t.Errorf("%+v", got)
		}
	})
	t.Run("the closure panics", func(t *testing.T) {
		_, _, d := open(t, OSLinux)
		var got counts
		if panics(func() { _ = d.WithWebview(func(any) { got.ran++; panic("mine") }, func() { got.dropped++ }) }) != "mine" {
			t.Error("no panic")
		}
		if got != (counts{1, 0}) {
			t.Errorf("%+v", got)
		}
	})
	// Only the first counts, whatever the system does.
	for name, c := range map[string]struct {
		system func(run, dropped func())
		want   counts
	}{
		"no activity":            {func(_, dropped func()) { dropped(); dropped() }, counts{0, 1}},
		"dropped and then run":   {func(run, dropped func()) { dropped(); run() }, counts{0, 1}},
		"run and then dropped":   {func(run, dropped func()) { run(); dropped() }, counts{1, 0}},
		"run and then run again": {func(run, _ func()) { run(); run() }, counts{1, 0}},
	} {
		t.Run(name, func(t *testing.T) {
			s, r, _ := open(t, OSAndroid)
			s.android = c.system
			var got counts
			r.Handle().RunOnAndroidContext(func(_, _, _ any) { got.ran++ }, func() { got.dropped++ })
			if got != c.want {
				t.Errorf("%+v", got)
			}
		})
	}
	t.Run("a plugin calls the closure and keeps the message", func(t *testing.T) {
		s, r, d := open(t, OSLinux)
		r.Handle().(WryHandle).Plugin(pluginFunc(func(event tao.Event) bool {
			user, ok := event.(tao.EventUser)
			if ok {
				f := user.Event.(MessageWebview).Message.(WebviewMessageWithWebview).F
				f(nil)
				f(nil)
			}
			return ok
		}))
		var got counts
		elsewhere(func() { _ = d.WithWebview(func(any) { got.ran++ }, func() { got.dropped++ }) })
		turn(t, r, s)
		if got != (counts{1, 0}) {
			t.Errorf("%+v", got)
		}
	})
}

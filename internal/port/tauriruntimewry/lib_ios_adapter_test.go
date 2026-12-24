// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriruntimewry

import (
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tao"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

func TestIOSSceneRequest(t *testing.T) {
	guitest.Headless(t, "fakeSystem and counted scene owners")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r, _ := openWindow(t, s)
		refs, calls := 0, 0
		scene := tao.NewSceneRequested(17, 21, func(uintptr) { refs++ }, func(uintptr) { refs-- })
		var flow tao.ControlFlow = tao.ControlFlowWait{}
		r.context.eventHandler(func(e rt.RunEvent) {
			v := e.(rt.RunEventSceneRequested)
			if v.Scene != uintptr(17) || v.Options != uintptr(21) || refs != 2 {
				t.Fatal(v, refs)
			}
			calls++
		}, false)(scene, nil, &flow)
		scene.Close()
		if refs != 0 || calls != 0 && s.os != OSIOS || calls != 1 && s.os == OSIOS {
			t.Fatal(s.os, refs, calls)
		}
	})
}

type borrowedSystem struct {
	*fakeSystem
	handles WebviewIOS
	order   string
}

func (s *borrowedSystem) Webview(*tao.Window, *wry.WebView) (any, func()) {
	return borrowIOS(s.handles, func() { s.order += "v" }, func() { s.order += "m" }, func() { s.order += "c" })
}
func TestIOSBorrow(t *testing.T) {
	guitest.Headless(t, "fakeSystem borrows integers without WebKit")
	for _, h := range []WebviewIOS{{1, 2, 3}, {0, 2, 3}, {1, 0, 3}, {1, 2, 0}} {
		s := &borrowedSystem{fakeSystem: newFakeSystem(OSIOS), handles: h}
		r, w := openWindow(t, s.fakeSystem)
		r.context.system = s
		calls := 0
		err := w.Webview.Webview.Dispatcher.WithWebview(func(v any) {
			calls++
			a, b, c := v.(WebviewIOS).IOSWebviewHandles()
			if a != 1 || b != 2 || c != 3 || s.order != "" {
				t.Fatal(a, b, c, s.order)
			}
			r.Close()
			if s.order != "" {
				t.Fatal("early release")
			}
		})
		valid := h == (WebviewIOS{1, 2, 3})
		if (err == nil) != valid || (calls == 1) != valid || s.order != "cmv" {
			t.Fatal(h, err, calls, s.order)
		}
	}
}

func TestIOSQueuedBorrow(t *testing.T) {
	guitest.Headless(t, "fakeSystem and counted borrowed references")
	for _, mode := range []string{"valid", "missing", "removed", "shutdown"} {
		testIOSQueuedBorrow(t, mode, false)
		testIOSQueuedBorrow(t, mode, true)
	}
}

// With a dropped function the worker does not wait: the function tells it.
func testIOSQueuedBorrow(t *testing.T, mode string, signal bool) {
	s := &borrowedSystem{fakeSystem: newFakeSystem(OSIOS), handles: WebviewIOS{1, 2, 3}}
	if mode == "missing" {
		s.handles.Webview = 0
	}
	r, w := openWindow(t, s.fakeSystem)
	r.context.system = s
	d := w.Webview.Webview.Dispatcher
	called, drops := false, 0
	done := make(chan error, 1)
	go func() {
		f := func(v any) {
			called = true
			if v != s.handles || s.order != "" || !r.context.onMainThread() {
				t.Error("invalid callback", mode, v)
			}
		}
		if signal {
			done <- d.WithWebview(f, func() { drops++ })
		} else {
			done <- d.WithWebview(f)
		}
	}()
	loop := s.loop
	loop.mu.Lock()
	for len(loop.queue) == 0 {
		loop.wake.Wait()
	}
	loop.mu.Unlock()
	if mode == "removed" {
		r.context.mainThread.windows.remove(w.ID).drop()
	}
	if mode == "shutdown" {
		r.Close()
	} else {
		turn(t, r, s.fakeSystem)
	}
	select {
	case err := <-done:
		if (err == nil) != (signal || mode == "valid") || called != (mode == "valid") {
			t.Fatal(mode, err, called)
		}
		if (drops == 1) != (signal && mode != "valid") || drops > 1 {
			t.Fatal(mode, "dropped", drops)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("lost queued borrow", mode)
	}
	want := ""
	if mode == "valid" || mode == "missing" {
		want = "cmv"
	}
	if s.order != want {
		t.Fatal(mode, s.order)
	}
}

// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriruntimewry

import (
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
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

func TestIOSMessageSender(t *testing.T) {
	guitest.Headless(t, "fakeSystem and request extensions")
	s := newFakeSystem(OSIOS)
	r := newRuntime(t, s)
	defer r.Close()
	p := pendingWindow(t, s, "main", true)
	calls := 0
	p.Webview.IpcHandler = func(v rt.DetachedWebview, req http.Request[string]) {
		calls++
		got, ok := http.GetExtension[rt.CommittedSender](req.Extensions)
		if !ok || got.Label != "main" || got.URL != "tauri://localhost/a" || !got.MainFrame || got.FrameUnknown {
			t.Fatal(got)
		}
	}
	protocolCalls := 0
	p.Webview.UriSchemeProtocols["ipc"] = func(_ string, req http.Request[[]byte], respond func(http.Response[[]byte])) {
		protocolCalls++
		if _, ok := http.GetExtension[rt.CommittedSender](req.Extensions); ok {
			t.Fatal("scheme request claimed a frame")
		}
		respond(http.NewResponse([]byte{}))
	}
	if _, err := r.CreateWindow(p, nil); err != nil {
		t.Fatal(err)
	}
	attr := s.webviews[0].attributes
	attr.IPCHandler(http.NewRequest("no frame"))
	for _, frame := range []wry.RequestSender{{URL: "tauri://localhost/a"}, {MainFrame: true}, {URL: "tauri://localhost/a", MainFrame: true}} {
		req := http.NewRequest("message")
		req.Extensions.Insert(frame)
		attr.IPCHandler(req)
		load := http.NewRequest([]byte{})
		load.Extensions.Insert(frame)
		attr.CustomProtocols["ipc"]("main", load, wry.NewRequestAsyncResponder(func(http.Response[[]byte]) {}))
	}
	if calls != 1 || protocolCalls != 3 {
		t.Fatal(calls, protocolCalls)
	}
}

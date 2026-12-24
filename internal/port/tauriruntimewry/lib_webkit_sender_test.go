// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

func TestWebKitMessageSender(t *testing.T) {
	guitest.Headless(t, "fakeSystem and request extensions")
	for _, os := range []OS{OSIOS, OSMacOS} {
		s := newFakeSystem(os)
		r := newRuntime(t, s)
		p := pendingWindow(t, s, "main", true)
		var got []rt.CommittedSender
		p.Webview.IpcHandler = func(v rt.DetachedWebview, req http.Request[string]) {
			sender, ok := http.GetExtension[rt.CommittedSender](req.Extensions)
			if !ok || sender.Label != "main" || sender.FrameUnknown || v.Label != "main" {
				t.Fatal(sender)
			}
			got = append(got, sender)
		}
		protocolCalls := 0
		p.Webview.UriSchemeProtocols["ipc"] = func(label string, req http.Request[[]byte], respond func(http.Response[[]byte])) {
			protocolCalls++
			if _, ok := http.GetExtension[rt.CommittedSender](req.Extensions); ok || label != "main" {
				t.Fatal("scheme request claimed a frame or changed label")
			}
			respond(http.NewResponse([]byte{}))
		}
		if _, err := r.CreateWindow(p, nil); err != nil {
			t.Fatal(err)
		}
		attr := s.webviews[0].attributes
		attr.IPCHandler(http.NewRequest("no frame"))
		const page = "tauri://localhost/a"
		for _, frame := range []wry.RequestSender{{URL: page, MainFrame: true}, {URL: page, ThisWebView: true}, {URL: page, ThisWebView: true, MainFrame: true}, {ThisWebView: true}} {
			req := http.NewRequest("message")
			req.Extensions.Insert(frame)
			attr.IPCHandler(req)
			load := http.NewRequest([]byte{})
			load.Extensions.Insert(frame)
			attr.CustomProtocols["ipc"]("main", load, wry.NewRequestAsyncResponder(func(http.Response[[]byte]) {}))
		}
		if len(got) != 3 || got[0].MainFrame || got[0].URL != page || !got[1].MainFrame || got[1].URL != page || got[2].URL != "" || got[2].MainFrame || protocolCalls != 4 {
			t.Fatal(os, got, protocolCalls)
		}
		r.Close()
	}
}

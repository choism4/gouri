// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
)

// The document rule itself belongs to the manager, see ipc.Documents and TestWebviewChannelDocument. It gets
// from the runtime, unchanged: the first message, the address and flag of its frame, the commit, and the
// header of a request, whose answer can be large and late.
func TestWebKitDocumentTransport(t *testing.T) {
	guitest.Headless(t, "fakeSystem and in-memory handlers")
	for _, os := range []OS{OSIOS, OSMacOS} {
		s := newFakeSystem(os)
		r := newRuntime(t, s)
		p := pendingWindow(t, s, "main", true)
		const page = "tauri://localhost/path?q=1"
		const value = "0123456789abcdef0123456789abcdef"
		const first = "opaque-prefix" + value + ":" + page
		var got []string
		p.Webview.IpcHandler = func(v rt.DetachedWebview, req http.Request[string]) {
			sender, ok := http.GetExtension[rt.CommittedSender](req.Extensions)
			if !ok || v.Label != "main" || sender.Label != "main" || sender.URL != page || sender.FrameUnknown || req.Body != first {
				t.Error(os, v.Label, sender, req.Body)
			}
			frame := "subframe"
			if sender.MainFrame {
				frame = "main frame"
			}
			got = append(got, frame)
		}
		p.Webview.OnPageLoadHandler = func(u *url.URL, e rt.PageLoadEvent) {
			if u.String() != page || e != rt.PageLoadEventStarted {
				t.Error(os, u, e)
			}
			got = append(got, "commit")
		}
		var reply func(http.Response[[]byte])
		p.Webview.UriSchemeProtocols["ipc"] = func(label string, req http.Request[[]byte], respond func(http.Response[[]byte])) {
			h, _ := req.Headers.GetStr("gouri-document")
			if _, ok := http.GetExtension[rt.CommittedSender](req.Extensions); ok || label != "main" || string(h.Bytes()) != value {
				t.Error(os, label, "has a sender:", ok, "and the value:", string(h.Bytes()) == value)
			}
			reply = respond
		}
		if _, err := r.CreateWindow(p, nil); err != nil {
			t.Fatal(err)
		}
		view := s.webviews[0].attributes
		for _, frame := range []wry.RequestSender{{URL: page, ThisWebView: true}, {URL: page, ThisWebView: true, MainFrame: true}, {URL: page, MainFrame: true}} {
			message := http.NewRequest(first)
			message.Extensions.Insert(frame)
			view.IPCHandler(message)
		}
		view.OnPageLoadHandler(wry.PageLoadStarted, page)
		load, err := http.BuildRequest(http.NewRequestBuilder().URI("ipc://localhost/fetch").Header("Gouri-Document", value), []byte{})
		if err != nil {
			t.Fatal(err)
		}
		size := 0
		view.CustomProtocols["ipc"]("main", load, wry.NewRequestAsyncResponder(func(res http.Response[[]byte]) { size = len(res.Body) }))
		// The message of a popup, the last of the three, is not delivered.
		if want := []string{"subframe", "main frame", "commit"}; !slices.Equal(got, want) || reply == nil || size != 0 {
			t.Fatal(os, got, size)
		}
		reply(http.NewResponse(make([]byte, 8192)))
		if size != 8192 {
			t.Error(os, size)
		}
	}
}

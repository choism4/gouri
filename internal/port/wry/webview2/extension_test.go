// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package webview2

import (
	"fmt"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/wry"
)

func TestExtension(t *testing.T) {
	s := realScene(true)
	var got []string
	note := func(args ...any) { got = append(got, fmt.Sprint(args...)) }
	s.attributes.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) { note("page ", e == wry.PageLoadFinished, " ", url) }
	s.attributes.DownloadCompletedHandler = func(url string, _ *string, success bool) { note("completed ", url, " ", success) }
	s.attributes.Extension = wry.Extension{
		PageLoadFailed:    func(f wry.PageLoadFailure) { note("failed ", f) },
		DownloadFailed:    func(url, message string) { note("download ", url, " ", message) },
		ProcessTerminated: func() { note("terminated") },
	}
	w := s.mustOpen(t)
	webview := s.webview()
	webview.url = "https://page"
	for _, status := range []int32{-1, 13, webErrorConnectionAborted, webErrorOperationCanceled} { // -1 is success
		equal(t, "error", webview.event(&fakeArgs{kind: status}, func(args *fakeArgs) error { return webview.completed[0](webview, args) }), nil)
	}
	for _, kind := range []int32{processBrowserExited, processRenderExited, 2, 6} {
		equal(t, "error", fire(t, webview, webview.failed, &fakeArgs{kind: kind}), nil)
	}
	equal(t, "null", webview.failed[0](nil), nil)

	operation := &fakeOperation{fakeObject: newObject(s.sys, "DownloadOperation"), uri: "https://file", state: 1, reason: 12}
	equal(t, "error", fire(t, webview, webview.download, &fakeArgs{operation: operation}), nil)
	equal(t, "error", operation.changed[0](operation), nil)
	operation.state = COREWEBVIEW2_DOWNLOAD_STATE_COMPLETED
	equal(t, "error", operation.changed[0](operation), nil)
	operation.Release()
	equal(t, "events", got, []string{
		"page true https://page", "failed {https://page webview2 error status 13 13}", "page true https://page",
		"page true https://page", "page true https://page", "terminated", "terminated",
		"download https://file download interrupted (reason=12)", "completed https://file false", "completed https://file true",
	})
	s.closed(t, w)
}

// The commit is told before the page load handler asks who the document belongs to.
func TestNavigationStartedAndCommitted(t *testing.T) {
	s := realScene(true)
	var got []string
	note := func(args ...any) { got = append(got, fmt.Sprint(args...)) }
	s.attributes.NavigationHandler = func(url string) bool { note("ask ", url); return true }
	s.attributes.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) { note("page ", e == wry.PageLoadFinished, " ", url) }
	s.attributes.Extension = wry.Extension{
		NavigationStarted:   func(id uint64, url string) { note("started ", id, " ", url) },
		NavigationCommitted: func(id uint64) { note("committed ", id) },
	}
	w := s.mustOpen(t)
	webview := s.webview()
	webview.url = "https://page"
	equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 1 << 40, uri: "https://next"}), nil)
	equal(t, "error", webview.event(&fakeArgs{id: 1 << 40}, func(args *fakeArgs) error { return webview.loading[0](webview, args) }), nil)
	equal(t, "events", got, []string{"started 1099511627776 https://next", "ask https://next", "committed 1099511627776", "page false https://page"})
	s.closed(t, w)
}

// A protocol that WebView2 knows as a scheme has the page at its own address, and answers at that of wry too.
func TestSchemes(t *testing.T) {
	s := realScene(true)
	page, asked := "app://localhost/", []string{}
	handler := func(name string) wry.CustomProtocolHandler {
		return func(_ wry.WebViewID, request wry.Request[[]byte], _ *wry.RequestAsyncResponder) {
			asked = append(asked, name+" "+request.URI.String())
		}
	}
	s.attributes.URL = &page
	s.attributes.CustomProtocols = map[string]wry.CustomProtocolHandler{"app": handler("app"), "ipc": handler("ipc")}
	s.attributes.Extension.Schemes = []string{"app"}
	w := s.mustOpen(t)
	webview := s.webview()
	equal(t, "environment", s.sys.options.Schemes, []string{"app"})
	equal(t, "address", webview.url, page)
	slices.Sort(webview.filters)
	equal(t, "filters", webview.filters, []string{"app://* 0 0xffffffff", "http://app.* 0 0xffffffff", "http://ipc.* 0 0xffffffff"})
	for _, address := range []string{"app://localhost/a?b=http://app.x", "http://app.localhost/c", "ipc://localhost/d", "http://ipc.localhost/e"} {
		equal(t, "error", fire(t, webview, webview.resource, &fakeArgs{request: &fakeRequest{uri: address, verb: "GET"}}), nil)
	}
	equal(t, "requests", asked, []string{"app app://localhost/a?b=http://app.x", "app app://localhost/c", "ipc ipc://localhost/e"})
	s.closed(t, w)
}

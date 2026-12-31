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

func TestErrorPageFailure(t *testing.T) {
	newCase := func(t *testing.T) (*scene, InnerWebView, *fakeWebView, *[]string) {
		t.Helper()
		s := realScene(true)
		var got []string
		note := func(args ...any) { got = append(got, fmt.Sprint(args...)) }
		s.attributes.NavigationHandler = func(url string) bool {
			note("ask ", url)
			return url != "https://refused"
		}
		s.attributes.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) {
			if e == wry.PageLoadStarted {
				note("started ", url)
			} else {
				note("finished ", url)
			}
		}
		s.attributes.Extension = wry.Extension{
			PageLoadFailed: func(f wry.PageLoadFailure) { note("failed ", f) },
		}
		w := s.mustOpen(t)
		return s, w, s.webview(), &got
	}

	contentLoading := func(t *testing.T, webview *fakeWebView, id uint64, isErr bool) {
		t.Helper()
		equal(t, "error", webview.event(&fakeArgs{id: id, isErrorPage: isErr}, func(args *fakeArgs) error {
			return webview.loading[0](webview, args)
		}), nil)
	}
	navCompleted := func(t *testing.T, webview *fakeWebView, status int32) {
		t.Helper()
		equal(t, "error", webview.event(&fakeArgs{kind: status}, func(args *fakeArgs) error {
			return webview.completed[0](webview, args)
		}), nil)
	}

	t.Run("error_page_then_reload_status_14", func(t *testing.T) {
		s, w, webview, got := newCase(t)
		webview.url = "https://gone"
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 1, uri: "https://gone"}), nil)
		contentLoading(t, webview, 1, true)
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 2, uri: "https://gone"}), nil)
		navCompleted(t, webview, webErrorOperationCanceled)
		// Later suppressed reload (status 9, no ContentLoading) tells nothing.
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 3, uri: "https://gone"}), nil)
		navCompleted(t, webview, webErrorConnectionAborted)
		equal(t, "events", *got, []string{
			"ask https://gone", "started https://gone", "ask https://gone",
			"failed {https://gone webview2 error status 14 14}", "finished https://gone",
			"ask https://gone", "finished https://gone",
		})
		s.closed(t, w)
	})

	t.Run("error_page_then_reload_status_9", func(t *testing.T) {
		s, w, webview, got := newCase(t)
		webview.url = "https://gone"
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 1, uri: "https://gone"}), nil)
		contentLoading(t, webview, 1, true)
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 2, uri: "https://gone"}), nil)
		navCompleted(t, webview, webErrorConnectionAborted)
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 3, uri: "https://gone"}), nil)
		navCompleted(t, webview, webErrorConnectionAborted)
		equal(t, "events", *got, []string{
			"ask https://gone", "started https://gone", "ask https://gone",
			"failed {https://gone webview2 error status 9 9}", "finished https://gone",
			"ask https://gone", "finished https://gone",
		})
		s.closed(t, w)
	})

	t.Run("missing_first_completion_only_reload_completes", func(t *testing.T) {
		s, w, webview, got := newCase(t)
		webview.url = "https://gone"
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 1, uri: "https://gone"}), nil)
		contentLoading(t, webview, 1, true)
		// Reload starts and Source changes before the only NavigationCompleted arrives.
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 2, uri: "https://other"}), nil)
		webview.url = "https://other"
		navCompleted(t, webview, webErrorConnectionAborted)
		equal(t, "events", *got, []string{
			"ask https://gone", "started https://gone", "ask https://other",
			"failed {https://gone webview2 error status 9 9}", "finished https://other",
		})
		s.closed(t, w)
	})

	t.Run("normal_order", func(t *testing.T) {
		s, w, webview, got := newCase(t)
		webview.url = "https://gone"
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 1, uri: "https://gone"}), nil)
		contentLoading(t, webview, 1, true)
		navCompleted(t, webview, 0)
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 2, uri: "https://gone"}), nil)
		navCompleted(t, webview, webErrorConnectionAborted)
		equal(t, "events", *got, []string{
			"ask https://gone", "started https://gone",
			"failed {https://gone webview2 error status 0 0}", "finished https://gone",
			"ask https://gone", "finished https://gone",
		})
		s.closed(t, w)
	})

	t.Run("normal_page_clears_pending", func(t *testing.T) {
		s, w, webview, got := newCase(t)
		webview.url = "https://gone"
		contentLoading(t, webview, 1, true)
		webview.url = "https://ok"
		contentLoading(t, webview, 2, false)
		navCompleted(t, webview, -1)
		equal(t, "events", *got, []string{
			"started https://gone", "started https://ok", "finished https://ok",
		})
		s.closed(t, w)
	})

	t.Run("download", func(t *testing.T) {
		s, w, webview, got := newCase(t)
		webview.url = "https://page"
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 1, uri: "https://file"}), nil)
		navCompleted(t, webview, webErrorConnectionAborted)
		equal(t, "events", *got, []string{"ask https://file", "finished https://page"})
		s.closed(t, w)
	})

	t.Run("refusal", func(t *testing.T) {
		s, w, webview, got := newCase(t)
		webview.url = "https://page"
		equal(t, "error", fire(t, webview, webview.navigation, &fakeArgs{id: 1, uri: "https://refused"}), nil)
		navCompleted(t, webview, webErrorOperationCanceled)
		equal(t, "events", *got, []string{"ask https://refused", "finished https://page"})
		s.closed(t, w)
	})

	t.Run("two_failures_different_addresses", func(t *testing.T) {
		s, w, webview, got := newCase(t)
		webview.url = "https://first"
		contentLoading(t, webview, 1, true)
		navCompleted(t, webview, 0)
		webview.url = "https://second"
		contentLoading(t, webview, 2, true)
		navCompleted(t, webview, webErrorConnectionAborted)
		equal(t, "events", *got, []string{
			"started https://first", "failed {https://first webview2 error status 0 0}", "finished https://first",
			"started https://second", "failed {https://second webview2 error status 9 9}", "finished https://second",
		})
		s.closed(t, w)
	})

	t.Run("closed_in_between", func(t *testing.T) {
		s, w, webview, got := newCase(t)
		webview.url = "https://gone"
		contentLoading(t, webview, 1, true)
		completed := webview.completed[0]
		keep := Retain(webview)
		_ = w.Close()
		s.sys.pump()
		s.sys.destroy(s.parent)
		// No failure is told after close; finished still runs as on main and fails on the closed webview.
		equal(t, "closed", webview.event(&fakeArgs{kind: webErrorOperationCanceled}, func(args *fakeArgs) error {
			return completed(webview, args)
		}) != nil, true)
		equal(t, "events", *got, []string{"started https://gone"})
		keep.Release()
		s.sys.checkReleased(t)
	})

	t.Run("unreadable_is_error_page_and_nil_args", func(t *testing.T) {
		s, w, webview, got := newCase(t)
		webview.url = "https://gone"
		s.sys.fail["IsErrorPage"] = WindowsError{Code: -1}
		contentLoading(t, webview, 1, true)
		delete(s.sys.fail, "IsErrorPage")
		navCompleted(t, webview, webErrorOperationCanceled)
		equal(t, "error", webview.loading[0](webview, nil), nil)
		contentLoading(t, webview, 2, true)
		equal(t, "error", webview.completed[0](webview, nil), nil)
		s.sys.fail["WebErrorStatus"] = WindowsError{Code: -1}
		navCompleted(t, webview, webErrorConnectionAborted)
		delete(s.sys.fail, "WebErrorStatus")
		equal(t, "events", *got, []string{
			"started https://gone", "finished https://gone",
			"started https://gone", "started https://gone", "finished https://gone",
			"failed {https://gone webview2 error page 0}", "finished https://gone",
		})
		s.closed(t, w)
	})
}

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"fmt"
	"testing"

	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/wry"
)

func TestExtension(t *testing.T) {
	f := newFake(t)
	var seen []string
	note := func(args ...any) { seen = append(seen, fmt.Sprint(args...)) }
	w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
		a.NavigationHandler = func(uri string) bool { note("ask ", uri); return true }
		a.NewWindowReqHandler = func(uri string, _ wry.NewWindowFeatures) wry.NewWindowResponse {
			note("window ", uri)
			return wry.NewWindowResponseDeny{}
		}
		a.Extension = wry.Extension{
			Navigating:        func(n wry.Navigation) { note(n) },
			PageLoadFailed:    func(e wry.PageLoadFailure) { note("failed ", e) },
			ProcessTerminated: func() { note("terminated") },
		}
	}).webview
	for _, kind := range []string{"0", "1", "2", "3", "4", "5", "9"} {
		d := f.make("decision")
		f.objects[d].props["uri"], f.objects[d].props["type"] = kind, kind
		emit(f, w, "decide-policy", func(h func(ID, int) bool) bool { return h(d, native.PolicyNavigationAction) })
		f.Unref(d)
	}
	f.open(w, "popup")
	for _, code := range []int32{1, native.LoadCancelled, native.LoadInterrupted} {
		emit(f, w, "load-failed", func(h func(string, *native.Error)) bool {
			h("u", &native.Error{Code: code, Message: "why"})
			return false
		})
	}
	emit(f, w, "web-process-terminated", func(h func(int)) bool { h(1); return false })
	eq(t, "seen", seen, []string{
		"{false false 1}", "ask 0", "{false false 2}", "ask 1", "{false false 3}", "ask 2", "{false false 4}", "ask 3",
		"{false false 5}", "ask 4", "{false false 0}", "ask 5", "{false false 0}", "ask 9",
		"{false true 1}", "window popup", "failed {u why 1}", "terminated",
	})
}

func TestOwnDownloads(t *testing.T) {
	f := newFake(t)
	context := f.context()
	var seen []string
	make := func(id string, own bool) *InnerWebView {
		return f.view("GtkBox", func(a *wry.WebViewAttributes) {
			a.Context, a.Extension.OwnDownloads = context, own
			a.DownloadStartedHandler = func(string, *string) bool { seen = append(seen, id); return true }
			a.DownloadCompletedHandler = func(_ string, _ *string, ok bool) { seen = append(seen, fmt.Sprint(id, " ", ok)) }
			a.Extension.DownloadFailed = func(uri, message string) { seen = append(seen, id+" "+uri+" "+message) }
		})
	}
	respond := func(w *InnerWebView, supported string) bool {
		f.calls = nil
		d := f.make("decision")
		f.objects[d].props["supported"] = supported
		emit(f, w.webview, "decide-policy", func(h func(ID, int) bool) bool { return h(d, native.PolicyResponse) })
		f.Unref(d)
		return f.count("download") == 1
	}
	first, second := make("a", true), make("b", true)
	f.Unref(f.download(second.webview, "u", "n", false))
	f.Unref(f.download(first.webview, "u", "n", true))
	view := first.webview
	ok(t, first.Close())
	page := pages[view]
	pages[view] = &viewPage{} // another web view got the address
	d := f.make("download")
	f.objects[d].props["uri"], f.objects[d].named["view"] = "u", view
	emit(f, f.ViewContext(second.webview), "download-started", func(h func(ID)) bool { h(d); return false })
	emit(f, d, "finished", func(h func()) bool { h(); return false })
	f.Unref(d)
	if page == nil {
		delete(pages, view)
	}
	eq(t, "seen", seen, []string{"b", "b true", "a", "a u no more", "a false"})
	eq(t, "saved", []bool{respond(second, "no"), respond(second, "yes"), respond(make("c", false), "no")}, []bool{true, false, false})
}

// The commit is told before the page load handler asks who the document belongs to.
func TestNavigationStartedAndCommitted(t *testing.T) {
	f := newFake(t)
	var seen []string
	note := func(args ...any) { seen = append(seen, fmt.Sprint(args...)) }
	w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
		a.OnPageLoadHandler = func(e wry.PageLoadEvent, _ string) { note("page ", e == wry.PageLoadFinished) }
		a.NavigationHandler = func(url string) bool { note("ask ", url); return true }
		a.Extension.NavigationStarted = func(id uint64, url string) { note("started ", id, " ", url) }
		a.Extension.NavigationCommitted = func(id uint64) { note("committed ", id) }
	}).webview
	ask := func(url string) {
		d := f.make("decision")
		f.objects[d].props["uri"], f.objects[d].props["type"] = url, "5"
		emit(f, w, "decide-policy", func(h func(ID, int) bool) bool { return h(d, native.PolicyNavigationAction) })
		f.Unref(d)
	}
	load := func(url string, events ...int) {
		f.objects[w].props["uri"] = url
		for _, event := range events {
			emit(f, w, "load-changed", func(h func(int)) bool { h(event); return false })
		}
	}
	ask("about:blank")
	load("about:blank", native.LoadStarted, native.LoadCommitted, native.LoadFinished)
	ask("https://a")
	load("https://a", native.LoadStarted, native.LoadCommitted)
	eq(t, "seen", seen, []string{"started 0 about:blank", "ask about:blank", "committed 0", "page false", "page true",
		"ask https://a", "started 0 https://a", "committed 0", "page false"})
}

func TestOwnDownloadHandlersStayBounded(t *testing.T) {
	f := newFake(t)
	c := f.context()
	var context ID
	for i := 0; i < 100; i++ {
		w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
			a.Context = c
			a.Extension.OwnDownloads = true
			a.DownloadStartedHandler = func(string, *string) bool { return true }
		})
		context = f.ViewContext(w.webview)
		ok(t, w.Close())
	}
	if n := len(f.objects[context].on["download-started"]); n > 1 {
		t.Fatalf("%d handlers remain after closing every view", n)
	}
}

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package wkwebview

import (
	"fmt"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/wry"
)

func TestExtension(t *testing.T) {
	f := newFake(t)
	var seen []string
	note := func(args ...any) { seen = append(seen, fmt.Sprint(args...)) }
	v, _ := f.webview(func(o *options) {
		o.URL = ptr("a:first")
		o.NavigationHandler = func(url string) bool { note("ask ", url); return true }
		o.NewWindowReqHandler = func(url string, _ wry.NewWindowFeatures) wry.NewWindowResponse {
			note("window ", url)
			return wry.NewWindowResponseDeny{}
		}
		o.DownloadCompletedHandler = func(url string, _ *string, ok bool) { note("completed ", url, " ", ok) }
		o.Extension = wry.Extension{
			Navigating:     func(n wry.Navigation) { note(n) },
			PageLoadFailed: func(e wry.PageLoadFailure) { note("failed ", e) },
			DownloadFailed: func(url, message string) { note("download ", url, " ", message) },
		}
	})
	for kind := -1; kind < 5; kind++ {
		f.ask(v, fmt.Sprint(kind), func(o *object) { o.navigationType = kind })
	}
	f.ask(v, "frame", func(o *object) { o.subFrame = true })
	f.ask(v, "popup", func(o *object) { o.noTarget = true })
	f.open(v, "popup")
	for _, e := range []object{
		{domain: "NSURLErrorDomain", navigationType: -1003, message: "no host", url: "a:gone"},
		{domain: "NSURLErrorDomain", navigationType: -999},
		{domain: "WebKitErrorDomain", navigationType: 102},
		{domain: "NSURLErrorDomain", navigationType: 102, message: "without an address"},
	} {
		err := f.object("error")
		o := f.objects[err]
		o.domain, o.navigationType, o.message, o.url = e.domain, e.navigationType, e.message, e.url
		navigationDidFail(v.navigationPolicyDelegate, v.webview, err)
		f.drop(err)
	}
	download := f.download("a:file")
	downloadFailed(v.downloadDelegate, download, "disk full")
	f.drop(download)
	if want := []string{
		"{false false 0}", "ask -1", "{false false 1}", "ask 0", "{false false 2}", "ask 1", "{false false 3}", "ask 2",
		"{false false 4}", "ask 3", "{false false 5}", "ask 4", "{true false 1}", "ask frame",
		"{false true 1}", "ask popup", "{false true 1}", "window popup",
		"failed {a:gone no host -1003}", "failed {a:first without an address 102}",
		"download a:file disk full", "completed a:file false",
	}; !slices.Equal(seen, want) {
		t.Errorf("got  %q\nwant %q", seen, want)
	}

	// Nobody has to want any of it.
	plain, _ := f.webview(func(o *options) { o.ID = ptr("plain") })
	f.ask(plain, "a:1")
	err := f.object("error")
	navigationDidFail(plain.navigationPolicyDelegate, plain.webview, err)
	f.drop(err)
}

// The commit is told before the page load handler asks who the document belongs to.
func TestNavigationCommitted(t *testing.T) {
	f := newFake(t)
	var seen []string
	v, _ := f.webview(func(o *options) {
		o.URL = ptr("a:first")
		o.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) {
			seen = append(seen, fmt.Sprint(e == wry.PageLoadStarted, " ", url))
		}
		o.Extension.NavigationCommitted = func(id uint64) { seen = append(seen, fmt.Sprint("committed ", id)) }
	})
	navigationDidCommit(v.navigationPolicyDelegate, v.webview, 7)
	if want := []string{"committed 7", "true a:first"}; !slices.Equal(seen, want) {
		t.Errorf("got %q", seen)
	}
}

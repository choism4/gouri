// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/http"
	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/wry"
)

// commit is a navigation that got as far as its page.
func (f *fake) commit(v ID, uri string) {
	f.objects[v].props["uri"] = uri
	f.load(v, native.LoadStarted, native.LoadCommitted)
}

func TestCommittedPage(t *testing.T) {
	f := newFake(t)
	var got []string
	var held []CommittedPage
	note := func(route string, extensions *http.Extensions) {
		page, ok := http.GetExtension[CommittedPage](extensions)
		got = append(got, fmt.Sprint(route, " ", ok, " ", page.URL, " ", page.Generation, " ", page.IsCurrent()))
		held = append(held, page)
	}
	var v ID
	inStarted := false
	w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
		a.IPCHandler = func(r wry.Request[string]) { note("ipc", r.Extensions) }
		a.CustomProtocols = map[string]wry.CustomProtocolHandler{
			"app": func(_ string, r wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
				note("scheme", r.Extensions)
				responder.Respond(response(""))
			},
		}
		a.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) {
			if inStarted && e == wry.PageLoadStarted {
				f.message(v, "x")
			}
		}
		a.URL = ptr("https://one.example/")
	})
	v = w.webview
	ask := func(want ...string) {
		t.Helper()
		got = nil
		f.message(v, "x")
		f.Unref(f.request(v, "app", "app://localhost/", nil))
		eq(t, "pages", got, want)
	}
	// Nothing is committed, although the web view has an address.
	ask("ipc false  0 false", "scheme false  0 false")
	f.load(v, native.LoadStarted, native.LoadRedirected)
	ask("ipc false  0 false", "scheme false  0 false")

	f.commit(v, "https://one.example/a")
	ask("ipc true https://one.example/a 1 true", "scheme true https://one.example/a 1 true")
	one := held[len(held)-1]

	// A navigation that is under way, and one that fails, change the address of the web view only.
	f.objects[v].props["uri"] = "https://two.example/"
	f.load(v, native.LoadStarted, native.LoadRedirected)
	ask("ipc true https://one.example/a 1 true", "scheme true https://one.example/a 1 true")
	f.load(v, native.LoadFinished)
	ask("ipc true https://one.example/a 1 true", "scheme true https://one.example/a 1 true")

	f.commit(v, "https://two.example/")
	ask("ipc true https://two.example/ 2 true", "scheme true https://two.example/ 2 true")
	eq(t, "the page before", one.IsCurrent(), false)

	// The same address again is another page.
	two := held[len(held)-1]
	f.commit(v, "https://two.example/")
	eq(t, "loaded again", two.IsCurrent(), false)
	ask("ipc true https://two.example/ 3 true", "scheme true https://two.example/ 3 true")

	// The handler for page loads is called when the new page is in place.
	inStarted, got = true, nil
	f.commit(v, "https://three.example/")
	eq(t, "in the handler", got, []string{"ipc true https://three.example/ 4 true"})

	// On other threads, while the web view is closed.
	last := held[len(held)-1]
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			for end := time.Now().Add(10 * time.Second); last.IsCurrent(); {
				if time.Now().After(end) {
					t.Error("the page of a closed web view is still current")
					return
				}
			}
		})
	}
	_ = w.Close()
	group.Wait()
	eq(t, "zero", CommittedPage{}.IsCurrent(), false)
}

// A web view that is destroyed with its parent has no page, although nobody has closed it.
func TestCommittedPageOfADestroyedView(t *testing.T) {
	f := newFake(t)
	var pages []CommittedPage
	w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
		a.IPCHandler = func(r wry.Request[string]) {
			page, _ := http.GetExtension[CommittedPage](r.Extensions)
			pages = append(pages, page)
		}
	})
	f.commit(w.webview, "https://one.example/")
	f.message(w.webview, "x")
	eq(t, "before", pages[0].IsCurrent(), true)
	f.WidgetDestroy(w.webview)
	eq(t, "after", pages[0].IsCurrent(), false)
	f.commit(w.webview, "https://two.example/") // a signal that comes after it
	eq(t, "later", pages[0].IsCurrent(), false)
}

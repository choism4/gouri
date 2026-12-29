// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package wkwebview

import (
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/wry"
)

// TestSender: the sender of a message is what the frame says. A protocol request has none, whatever its headers say.
func TestSender(t *testing.T) {
	for _, start := range platforms {
		t.Run("", func(t *testing.T) {
			f := start(t)
			var tasks []request
			var messages []wry.Request[string]
			v, _ := f.webview(asynchronous(&tasks), func(o *options) {
				o.IPCHandler = func(r wry.Request[string]) { messages = append(messages, r) }
			})
			other := f.object("webview")
			for _, test := range []struct {
				name   string
				change func(*object)
				want   *wry.RequestSender
			}{
				{"main", func(o *object) { o.url = "tauri://localhost/a" }, &wry.RequestSender{URL: "tauri://localhost/a", ThisWebView: true, MainFrame: true}},
				{"subframe", func(o *object) { o.url, o.main = "https://b/", false }, &wry.RequestSender{URL: "https://b/", ThisWebView: true}},
				{"popup", func(o *object) { o.url, o.from = "tauri://localhost/c", other }, &wry.RequestSender{URL: "tauri://localhost/c"}},
				{"no web view", func(o *object) { o.url, o.from = "tauri://localhost/d", 0 }, &wry.RequestSender{URL: "tauri://localhost/d"}},
				{"no URL", func(o *object) { o.url = "" }, nil},
			} {
				f.changeFrame = test.change
				tasks, messages = nil, nil
				f.drop(f.start(v.webview, "tauri://localhost/x", func(o *object) {
					o.headers = [][2]string{{"Origin", "tauri://localhost"}, {"Referer", "tauri://localhost/"}}
				}))
				f.post(v.webview, "m", "tauri://localhost/", true)
				// WebKit has no public word about the sender of a protocol request.
				if _, ok := http.GetExtension[wry.RequestSender](tasks[0].Extensions); ok {
					t.Errorf("%s: a protocol request with a sender", test.name)
				}
				if test.want == nil {
					if len(messages) != 0 {
						t.Errorf("%s: a message without a sender", test.name)
					}
					continue
				}
				if sender, ok := http.GetExtension[wry.RequestSender](messages[0].Extensions); !ok || sender != *test.want {
					t.Errorf("iOS %v, %s: %+v, %v", f.phone, test.name, sender, ok)
				}
			}
			f.drop(other)
		})
	}
}

// TestSenderAfterOpener: a popup keeps the handler of its closed opener on the shared controller. A later web view
// that gets the address of the opener does not count as the opener.
func TestSenderAfterOpener(t *testing.T) {
	for _, start := range platforms {
		f := start(t)
		config := f.NewConfiguration()
		shared := func(o *options) { o.WebViewConfiguration = NewOwned(f.Retain(config)) }
		var got wry.RequestSender
		opener, _ := f.webview(shared, func(o *options) {
			o.IPCHandler = func(r wry.Request[string]) { got, _ = http.GetExtension[wry.RequestSender](r.Extensions) }
		})
		popup, _ := f.webview(shared)
		old := opener.webview
		f.post(old, "opener", "tauri://localhost/", true)
		if !got.ThisWebView || !got.MainFrame {
			t.Errorf("iOS %v, opener: %+v", f.phone, got)
		}
		opener.Close()
		if !slices.Contains(f.freed, old) {
			t.Fatal("the opener is not deallocated")
		}
		f.changeFrame = func(o *object) { o.from = 0 }
		f.post(popup.webview, "no web view", "tauri://localhost/none", true)
		f.changeFrame = nil
		if want := (wry.RequestSender{URL: "tauri://localhost/none"}); got != want {
			t.Errorf("iOS %v, frame without a web view: %+v", f.phone, got)
		}
		w := f.window()
		f.freed = []ID{old} // The next web view gets the address, after the controller is read.
		f.onCall = func(_ int, name string) { f.recycle = strings.Contains(name, "ConfigurationUserContentController") }
		next, err := f.make(w, false, shared)
		f.recycle, f.onCall = false, nil
		if err != nil {
			t.Fatal(err)
		}
		if next.webview != old {
			t.Fatalf("the address is %#x, not %#x", next.webview, old)
		}
		f.post(next.webview, "next", "tauri://localhost/next", true)
		if want := (wry.RequestSender{URL: "tauri://localhost/next"}); got != want {
			t.Errorf("iOS %v, later web view: %+v", f.phone, got)
		}
		removeIPCHandler(next.manager) // Upstream leaves it there.
		next.Close()
		popup.Close()
		w.close()
		f.drop(config)
	}
}

func TestSharedViewHandlers(t *testing.T) {
	for _, order := range []string{"popup first", "opener first"} {
		t.Run(order, func(t *testing.T) {
			f := newFake(t)
			var got []string
			var tasks []request
			handlers := func(label string) func(*options) {
				return func(o *options) {
					o.ID = ptr(label)
					o.Extension.WebKitViewHandlers = true
					o.IPCHandler = func(r wry.Request[string]) {
						sender, ok := http.GetExtension[wry.RequestSender](r.Extensions)
						if !ok || !sender.ThisWebView || sender.MainFrame != (r.Body != "sub") || sender.URL != "tauri://localhost/" {
							t.Errorf("sender of %s: %+v", r.Body, sender)
						}
						got = append(got, label+" "+r.Body)
					}
					o.CustomProtocols["tauri"] = func(id string, r wry.Request[[]byte], reply *wry.RequestAsyncResponder) {
						if id != label {
							t.Errorf("request for %s arrived at %s", id, label)
						}
						tasks = append(tasks, request{id, r, reply})
					}
				}
			}
			opener, _ := f.webview(handlers("main"), serve("extra", func(string, wry.Request[[]byte], *wry.RequestAsyncResponder) {
				t.Error("the opener received an unregistered scheme from the popup")
			}))
			popup, _ := f.webview(handlers("popup"), func(o *options) {
				o.WebViewConfiguration = NewOwned(f.Retain(f.o(opener.webview).config))
			})
			if opener.manager != popup.manager || popup.ipcHandlerDelegate != 0 {
				t.Fatal("expected one controller and one delegate")
			}
			post := func(id ID, s string) {
				if !f.post(id, s, "tauri://localhost/", true) {
					t.Fatalf("no listener for %q", s)
				}
			}
			post(opener.webview, "first")
			post(popup.webview, "second")
			f.changeFrame = func(o *object) { o.main = false }
			post(popup.webview, "sub")
			f.changeFrame = nil
			other, _ := f.webview(handlers("unrelated"))
			f.changeFrame = func(o *object) { o.from = popup.webview }
			post(other.webview, "wrong controller")
			f.changeFrame = nil
			missing := f.start(popup.webview, "extra://localhost/page")
			if o := f.o(missing); o.state != "finished" || o.status != 404 {
				t.Errorf("unregistered scheme: %s status %d", o.state, o.status)
			}
			f.drop(missing)
			task := f.start(popup.webview, "tauri://localhost/page")
			if len(tasks) != 1 || tasks[0].id != "popup" {
				t.Fatal("the popup did not receive its own request")
			}
			if _, ok := http.GetExtension[wry.RequestSender](tasks[0].Extensions); ok {
				t.Fatal("a protocol request acquired a frame sender")
			}
			first, second, label := popup, opener, "main"
			if order == "opener first" {
				first, second, label = opener, popup, "popup"
			}
			retained := f.Retain(first.webview)
			first.Close()
			if order == "opener first" {
				if schemeTasks[task] == nil {
					t.Error("closing the opener cancelled the popup request")
				}
				tasks[0].r.Respond(wry.DefaultResponse[[]byte](nil))
			} else {
				if schemeTasks[task] != nil {
					t.Error("closing the popup left its request alive")
				}
				post(retained, "late")
				f.drop(f.start(retained, "tauri://localhost/late"))
			}
			f.drop(task)
			f.drop(retained)
			post(second.webview, "last")
			task = f.start(second.webview, "tauri://localhost/next")
			if len(tasks) != 2 || tasks[1].id != label {
				t.Fatalf("the surviving view %q did not receive its request", label)
			}
			tasks[1].r.Respond(wry.DefaultResponse[[]byte](nil))
			f.drop(task)
			if want := []string{"main first", "popup second", "popup sub", label + " last"}; !slices.Equal(got, want) {
				t.Errorf("messages %v, want %v", got, want)
			}
			second.Close()
		})
	}
}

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

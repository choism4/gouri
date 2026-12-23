// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package wkwebview

import (
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/wry"
)

// TestSender: the sender is what the frame says, whatever is in the URL and the headers of the request.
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
				{"main", func(o *object) { o.url = "tauri://localhost/a" }, &wry.RequestSender{URL: "tauri://localhost/a", MainFrame: true}},
				{"subframe", func(o *object) { o.url, o.main = "https://b/", false }, &wry.RequestSender{URL: "https://b/"}},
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
				got := []*http.Extensions{tasks[0].Extensions}
				if test.want != nil {
					got = append(got, messages[0].Extensions)
				} else if len(messages) != 0 {
					t.Errorf("%s: a message without a sender", test.name)
				}
				for i, extensions := range got {
					sender, ok := http.GetExtension[wry.RequestSender](extensions)
					if ok != (test.want != nil) || ok && sender != *test.want {
						t.Errorf("iOS %v, %s, %d: %+v, %v", f.phone, test.name, i, sender, ok)
					}
				}
			}
			// A WebKit without the private API: the request arrives, and nobody is its sender.
			f.changeFrame, f.fail["TaskFrame"], tasks = nil, true, nil
			f.drop(f.start(v.webview, "tauri://localhost/x"))
			if _, ok := http.GetExtension[wry.RequestSender](tasks[0].Extensions); ok {
				t.Error("a sender from nowhere")
			}
			f.drop(other)
		})
	}
}

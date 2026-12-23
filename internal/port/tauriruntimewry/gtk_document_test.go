// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/wry"
)

var channelData = regexp.MustCompile(`Tauri-Channel-Id': '(\d+)'`)

// The real application on the runtime with the Linux system: what WebKitGTK reports is enough for the
// shared rule of the document, and the runtime adds nothing of its own to it.
func TestGTKDocument(t *testing.T) {
	guitest.Headless(t, "The fake system supplies windows, messages, scheme requests and committed pages.")
	s := &gtkSenderFake{fakeSystem: newFakeSystem(OSLinux)}
	authority, err := ipc.NewRuntimeAuthority(nil, &acl.Resolved{}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	b, err := tauri.NewBuilder(Type{System: s}).EnableMacOSDefaultMenu(false)
	if err != nil {
		t.Fatal(err)
	}
	if b, err = b.InvokeHandler(func(i ipc.Invoke) bool {
		_ = i.Resolver.Resolve(ipc.NewResponse(ipc.NewInvokeResponseBodyJSON(`"done"`)))
		return i.Message.Command() == "run"
	}); err != nil {
		t.Fatal(err)
	}
	app, err := b.Build(&tauri.Context{Authority: authority})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	shared := t.TempDir()
	open := func(label string) (*tauri.WebviewWindow, *wry.WebViewAttributes) {
		t.Helper()
		w, err := tauri.NewWebviewWindowBuilder(app, label, tauriutils.DefaultWebviewUrl()).DataDirectory(shared).Build()
		if err != nil {
			t.Fatal(err)
		}
		return w, s.webviews[len(s.webviews)-1].attributes
	}
	one, a := open("one")
	two, b2 := open("two")
	if b2.CustomProtocols["ipc"] != nil {
		t.Fatal("the context took the scheme twice")
	}
	s.url = *a.URL
	origin := strings.TrimSuffix(s.url, "/")

	prefix := func(a *wry.WebViewAttributes) string {
		for _, script := range a.InitializationScripts {
			if _, tail, ok := strings.Cut(strings.TrimSpace(script.Script), "customProtocolIpcFailed"); ok {
				return tail[len(tail)-len("0123456789abcdef0123456789abcdef')") : len(tail)-len("')")]
			}
		}
		t.Fatal("no key script")
		return ""
	}
	post := func(a *wry.WebViewAttributes, body string) {
		r, err := http.BuildRequest(http.NewRequestBuilder().URI(s.url), body)
		if err != nil {
			t.Fatal(err)
		}
		a.IPCHandler(r)
	}
	commit := func(a *wry.WebViewAttributes) {
		s.generation.Add(1)
		a.OnPageLoadHandler(wry.PageLoadEventStarted, s.url)
	}
	serial := 0
	announce := func(a *wry.WebViewAttributes) string {
		serial++
		value := fmt.Sprintf("%032x", serial)
		post(a, prefix(a)+value+":"+s.url)
		return value
	}
	// Every request goes through the handler of the first webview.
	ask := func(label, value, cmd, data string) (int, string) {
		t.Helper()
		r, err := http.BuildRequest(http.NewRequestBuilder().URI("ipc://localhost/"+cmd).Method("POST").Header("Origin", origin).
			Header("Tauri-Invoke-Key", app.InvokeKey()).Header("Tauri-Callback", "1").Header("Tauri-Error", "2").
			Header(ipc.ChannelIDHeaderName, data).Header(ipc.DocumentHeader, value), []byte("null"))
		if err != nil {
			t.Fatal(err)
		}
		status, body := 0, ""
		a.CustomProtocols["ipc"](label, r, wry.NewRequestAsyncResponder(func(r http.Response[[]byte]) { status, body = int(r.Status), string(r.Body) }))
		return status, body
	}
	fetch := func(label, value, data string) string {
		t.Helper()
		_, body := ask(label, value, "plugin%3A__TAURI_CHANNEL__%7Cfetch", data)
		return body
	}
	// send answers over a channel and returns the number that the page is told.
	id, err := ipc.ParseJavaScriptChannelID("__CHANNEL__:7")
	if err != nil {
		t.Fatal(err)
	}
	send := func(w *tauri.WebviewWindow, text string) string {
		t.Helper()
		s.take()
		if err := id.ChannelOn(w.Webview).Send(ipc.NewInvokeResponseBodyRaw([]byte(text))); err != nil {
			t.Fatal(err)
		}
		m := channelData.FindStringSubmatch(strings.Join(s.take(), "\n"))
		if m == nil {
			t.Fatal("no script for a large answer")
		}
		return m[1]
	}

	commit(a)
	first := announce(a)
	big := strings.Repeat("x", 9000)
	if status, body := ask("one", first, "run", "0"); status != 200 || body != `"done"` {
		t.Errorf("a command: %d %.80q", status, body)
	}
	// 1. and 2. A large answer arrives, once.
	data := send(one, big)
	if got := fetch("one", first, data); got != big {
		t.Errorf("%.80q", got)
	}
	if got := fetch("one", first, data); !strings.Contains(got, "data not found") {
		t.Errorf("a second read: %.80q", got)
	}
	// 3. WebKitGTK names no frame. A subframe has neither the script nor the prefix, so all it can have
	// is a value of its own, or one that the page shows it.
	data = send(one, big)
	post(a, strings.Repeat("0", 32)+strings.Repeat("a", 32)+":"+s.url)
	post(a, prefix(a)+strings.Repeat("b", 32)+":https://frame.example/")
	announce(a) // a second value in one commit
	for _, value := range []string{"", "x", fmt.Sprintf("%032x", serial)} {
		if status, body := ask("one", value, "run", "0"); status == 200 && body == `"done"` {
			t.Errorf("a subframe with %q runs a command", value)
		}
		if got := fetch("one", value, data); strings.Contains(got, "xxx") {
			t.Errorf("a subframe with %q reads", value)
		}
	}
	// Another webview of the context, through the same handler.
	commit(b2)
	second := announce(b2)
	if got := fetch("one", second, data); strings.Contains(got, "xxx") {
		t.Error("the value of another webview counts")
	}
	if got := fetch("two", second, send(two, big)); got != big {
		t.Errorf("the second webview: %.80q", got)
	}

	// The message route names no frame either: only the value of the live document counts.
	command := func(a *wry.WebViewAttributes, value string) bool {
		s.take()
		post(a, `{"__TAURI_DOCUMENT__":"`+value+`","cmd":"run","callback":1,"error":2,"payload":null,"__TAURI_INVOKE_KEY__":"`+app.InvokeKey()+`"}`)
		return strings.Contains(strings.Join(s.take(), ""), `done`)
	}
	if runtime.GOOS == "linux" { // the manager takes a message without a frame only there
		if !command(a, first) {
			t.Error("a message of the live document is refused")
		}
	}
	if command(a, second) || command(a, "") {
		t.Error("a message without the value of its document counts")
	}

	// 4. A new document at the same address ends the old one, before and after it has announced itself.
	data = send(one, big)
	commit(a)
	old := func(when string) {
		t.Helper()
		if got := fetch("one", first, data); strings.Contains(got, "xxx") {
			t.Error("an old document reads", when)
		}
		if status, body := ask("one", first, "run", "0"); status == 200 && body == `"done"` {
			t.Error("an old document runs a command", when)
		}
		if command(a, first) {
			t.Error("a message of an old document counts", when)
		}
	}
	old("after the commit")
	next := announce(a)
	data = send(one, big)
	old("after the next announcement")
	post(a, prefix(a)+first+":"+s.url)
	old("after a second announcement")
	if got := fetch("one", next, data); got != big {
		t.Errorf("the next document: %.80q", got)
	}

	// The webview goes. The handler that the context has kept serves the next one with its label.
	if err := one.Window.Destroy(); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := app.RunIteration(nil); err != nil {
			t.Fatal(err)
		}
	}
	if app.GetWebviewWindow("one") != nil {
		t.Fatal("the window is still there")
	}
	again, c := open("one")
	commit(c)
	fresh := announce(c)
	data = send(again, big)
	if got := fetch("one", next, data); strings.Contains(got, "xxx") {
		t.Error("the value outlives its webview")
	}
	if got := fetch("one", fresh, data); got != big {
		t.Errorf("the next webview with the label: %.80q", got)
	}
}

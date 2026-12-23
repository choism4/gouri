// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
)

// documentView does what the manager of the application does with a webview: it has the documents, runs
// commands and keeps large answers until they are fetched.
type documentView struct {
	label     string
	live      bool
	documents *ipc.Documents
	answers   *ipc.ChannelDataIpcQueue
	ran       int
	native    *wry.WebViewAttributes
	commits   atomic.Uint64
}

func (v *documentView) Label() string            { return v.label }
func (v *documentView) WindowLabel() string      { return v.label }
func (v *documentView) IsRegistered() bool       { return v.live }
func (v *documentView) IsLocalURL(*url.URL) bool { return true }
func (v *documentView) Dispatch(a ipc.AuthorizedInvoke, reply func(ipc.ProtocolReply)) bool {
	req, _, ok := a.For(v)
	if !ok {
		return false
	}
	if req.Command != ipc.FetchChannelDataCommand {
		v.ran++
		reply(ipc.ProtocolReply{Body: ipc.ProtocolBody{Data: []byte(`"done"`)}})
		return true
	}
	h, _ := req.Headers.GetStr(ipc.ChannelIDHeaderName)
	text, _ := h.ToStr()
	id, _ := strconv.Atoi(text)
	body, ok := v.answers.Remove(v.label, uint32(id))
	if !ok {
		reply(ipc.ProtocolReply{IsErr: true, Body: ipc.ProtocolBody{Data: []byte(`"data not found"`)}})
		return true
	}
	reply(ipc.ProtocolReply{Body: ipc.ProtocolBody{Data: body.Raw, Raw: true}})
	return true
}
func (v *documentView) SendChannel(uint32, ipc.ProtocolBody) error { return nil }
func (v *documentView) FormatRaw(uint32, string) (string, error)   { return "", nil }
func (v *documentView) Eval(string) error                          { return nil }

// What the Linux runtime reports is enough for the shared rule of the document, and it adds nothing of
// its own to it.
func TestGTKDocument(t *testing.T) {
	guitest.Headless(t, "The fake system supplies windows, messages, scheme requests and committed pages.")
	const page, origin, key = "tauri://localhost/", "tauri://localhost", "invoke key"
	s := &gtkSenderFake{fakeSystem: newFakeSystem(OSLinux), url: page}
	runtime, err := Type{System: s}.New(tauriruntime.RuntimeInitArgs{})
	if err != nil {
		t.Fatal(err)
	}
	r := runtime.(*Wry)
	defer r.Close()
	authority, err := ipc.NewRuntimeAuthority(nil, &acl.Resolved{}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	views, answers := map[string]*documentView{}, ipc.NewChannelDataIpcQueue()
	rule := ipc.Protocol{WebKitGTK: true, Authority: authority, InvokeKey: key,
		Lookup: func(label string) ipc.ProtocolView {
			if v := views[label]; v != nil && v.live {
				return v
			}
			return nil
		},
		Documents: func(v ipc.ProtocolView) *ipc.Documents { return v.(*documentView).documents },
	}
	open := func(label string) *documentView {
		t.Helper()
		v := &documentView{label: label, live: true, documents: ipc.NewDocuments(label), answers: answers}
		v.documents.WebKitGTK = true
		v.documents.OnEnd(func() { answers.DropWebviewEntries(label) })
		p := pendingWindow(t, s.fakeSystem, label, true)
		p.Webview.WebviewAttributes.InitializationScripts = []tauriruntime.InitializationScript{{Script: "key", InvokeKeyScript: true, ForMainFrameOnly: true}}
		p.Webview.OnPageLoadHandler = func(u *url.URL, e tauriruntime.PageLoadEvent) {
			if e == tauriruntime.PageLoadEventStarted {
				v.documents.Commit(u)
			}
		}
		p.Webview.IpcHandler = func(_ tauriruntime.DetachedWebview, r http.Request[string]) {
			sender, _ := http.GetExtension[tauriruntime.CommittedSender](r.Extensions)
			if !v.documents.Announce(sender, r.Body) {
				rule.MessageHandler()(label, r)
			}
		}
		p.Webview.RegisterUriSchemeProtocol("ipc", rule.Get())
		if _, err := r.CreateWindow(p, nil); err != nil {
			t.Fatal(err)
		}
		v.native = s.webviews[len(s.webviews)-1].attributes
		views[label] = v
		return v
	}
	one, two := open("one"), open("two")
	if two.native.CustomProtocols["ipc"] != nil {
		t.Fatal("the context took the scheme twice")
	}
	scheme := one.native.CustomProtocols["ipc"]

	post := func(v *documentView, body string) {
		t.Helper()
		r, err := http.BuildRequest(http.NewRequestBuilder().URI(page).Extension(gtkTestPage{&v.commits}), body)
		if err != nil {
			t.Fatal(err)
		}
		v.native.IPCHandler(r)
	}
	commit := func(v *documentView) {
		v.commits.Add(1)
		v.native.OnPageLoadHandler(wry.PageLoadStarted, s.url)
	}
	serial := 0
	announce := func(v *documentView) string {
		t.Helper()
		serial++
		value := fmt.Sprintf("%032x", serial)
		post(v, v.documents.Prefix()+value+":"+s.url)
		return value
	}
	// message says whether a command over the message route ran.
	message := func(v *documentView, value string) bool {
		t.Helper()
		before := v.ran
		post(v, `{"__TAURI_DOCUMENT__":"`+value+`","cmd":"run","callback":1,"error":2,"payload":null,"__TAURI_INVOKE_KEY__":"`+key+`"}`)
		return v.ran != before
	}
	// Every scheme request goes through the handler of the first webview.
	ask := func(label, value, cmd string, data uint32) string {
		t.Helper()
		b := http.NewRequestBuilder().URI("ipc://localhost/"+cmd).Method("POST").Header("Origin", origin).
			Header("Tauri-Invoke-Key", key).Header("Tauri-Callback", "1").Header("Tauri-Error", "2").
			Header(ipc.ChannelIDHeaderName, fmt.Sprint(data))
		if value != "" {
			b.Header(ipc.DocumentHeader, value)
		}
		r, err := http.BuildRequest(b, []byte("null"))
		if err != nil {
			t.Fatal(err)
		}
		body := "waits"
		scheme(label, r, wry.NewRequestAsyncResponder(func(r http.Response[[]byte]) {
			body = string(r.Body)
			if r.Status == ipc.DocumentRefused {
				body = "refused"
			}
		}))
		return body
	}
	fetch := func(label, value string, data uint32) string {
		t.Helper()
		return ask(label, value, "plugin%3A__TAURI_CHANNEL__%7Cfetch", data)
	}
	big := strings.Repeat("x", 9000)
	put := func(v *documentView) uint32 {
		return answers.Insert(v.label, ipc.NewInvokeResponseBodyRaw([]byte(big)))
	}
	// barred checks that nothing runs and nothing is read for value.
	barred := func(when string, v *documentView, value string, data uint32) {
		t.Helper()
		ran := v.ran
		if got := ask(v.label, value, "run", 0); !slices.Contains([]string{"refused", "waits"}, got) || v.ran != ran {
			t.Errorf("%s: a command: %.80q", when, got)
		}
		if got := fetch(v.label, value, data); !slices.Contains([]string{"refused", "waits"}, got) {
			t.Errorf("%s: a fetch: %.80q", when, got)
		}
		if message(v, value) {
			t.Errorf("%s: a message", when)
		}
	}

	commit(one)
	first := announce(one)
	if got := ask("one", first, "run", 0); got != `"done"` || !message(one, first) || one.ran != 2 {
		t.Errorf("commands: %.80q, %d ran", got, one.ran)
	}
	// 1. and 2. A large answer arrives, once.
	data := put(one)
	if got := fetch("one", first, data); got != big {
		t.Errorf("%.80q", got)
	}
	if got := fetch("one", first, data); got != `"data not found"` {
		t.Errorf("a second read: %.80q", got)
	}

	// 3. WebKitGTK names no frame, but a subframe has neither the script nor the prefix.
	data = put(one)
	sub := strings.Repeat("a", 32)
	post(one, strings.Repeat("0", 32)+sub+":"+s.url)
	barred("a guessed prefix", one, sub, data)
	post(one, one.documents.Prefix()+sub+":https://frame.example/")
	barred("another address", one, sub, data)
	barred("no value", one, "", data)
	barred("no document", one, "main", data)
	// Another webview of the context.
	commit(two)
	second := announce(two)
	barred("the value of another webview", one, second, data)
	if got := fetch("one", first, data); got != big {
		t.Errorf("a refused read took the data: %.80q", got)
	}
	if got := fetch("two", second, put(two)); got != big {
		t.Errorf("the second webview: %.80q", got)
	}

	// 4. The next document has the same address. The old one ends with its commit.
	unread := put(one)
	commit(one)
	barred("an old document after the commit", one, first, unread)
	next := announce(one)
	data = put(one)
	barred("an old document after the announcement", one, first, data)
	post(one, one.documents.Prefix()+first+":"+s.url)
	barred("an old document that announces itself again", one, first, data)
	if got := fetch("one", next, unread); got != `"data not found"` {
		t.Errorf("an answer to the old document: %.80q", got)
	}
	if got := fetch("one", next, data); got != big || !message(one, next) {
		t.Errorf("the next document: %.80q", got)
	}

	// The webview goes. The handler that the context has kept serves the next one with its label.
	s.windows[0].event(tao.WindowEventCloseRequested{})
	for range 3 {
		if err := r.RunIteration(func(tauriruntime.RunEvent) {}); err != nil {
			t.Fatal(err)
		}
	}
	if s.webviews[0].closes != 1 {
		t.Fatal("the webview is still there")
	}
	one.live = false
	one.documents.Close()
	again := open("one")
	if again.native.CustomProtocols["ipc"] != nil {
		t.Fatal("the context took the scheme again")
	}
	commit(again)
	fresh := announce(again)
	data = put(again)
	barred("the value of the last webview", again, next, data)
	if got := fetch("one", fresh, data); got != big || !message(again, fresh) {
		t.Errorf("the next webview with the label: %.80q", got)
	}
	again.documents.Close()
	two.documents.Close()
}

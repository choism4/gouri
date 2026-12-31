// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/ipc/protocol.rs (tests).
package ipc

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"

	"fmt"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

const testDocument = "0123456789abcdef0123456789abcdef"

// at makes a document of the page at address, which the system names in this way.
func (p *Protocol) at(sender CommittedSender) *Documents {
	d := NewDocuments("main")
	d.WebKitGTK = p.WebKitGTK
	d.Announce(sender, d.Prefix()+testDocument+":"+sender.URL)
	p.Documents = func(ProtocolView) *Documents { return d }
	return d
}

func post(t testing.TB, cmd, kind string, data []byte) http.Request[[]byte] {
	t.Helper()
	b := http.NewRequestBuilder().Header(DocumentHeader, testDocument).Method("POST").URI("ipc://localhost/"+cmd).Header("Origin", "tauri://localhost").Header("Tauri-Invoke-Key", "1234ahdsjkl123").Header("Tauri-Callback", "12378123").Header("Tauri-Error", "6243")
	if kind != "" {
		b.Header("Content-Type", kind)
	}
	r, e := http.BuildRequest(b, data)
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func TestSchemeRequestOwnership(t *testing.T) {
	for _, tc := range []struct{ kind, cmd, source, want string }{
		{rawType, "raw", "\x00\xffA", "\x00\xffA"},
		{jsonType, "plain", "  {\"a\":1,\"a\":2}\r\n", `{"a":1,"a":2}`},
		{jsonType, "typed", "  {\"a\":1,\"a\":2}\r\n", `{"a":1,"a":2}`},
	} {
		p, v := protocolFixture(t)
		p.JSONCommands = map[string]bool{"typed": true}
		// Reusing the Protocol for Get must not transfer ownership implicitly.
		native := p.GetOwned()
		for _, owned := range []bool{true, false} {
			serve := p.Get()
			if owned {
				serve = native
			}
			r := post(t, tc.cmd, tc.kind, []byte(tc.source))
			source := bytes.Index(r.Body, []byte(tc.want))
			serve("main", r, func(http.Response[[]byte]) {})
			last := v.last
			if _, present := last.Headers.GetStr(DocumentHeader); present {
				t.Fatal("document header exposed")
			}
			if last.Command != tc.cmd || last.Body.Raw != (tc.kind == rawType) || (last.Arguments != nil) != (tc.cmd == "typed") {
				t.Fatalf("%s: wrong argument kind", tc.cmd)
			}
			if string(last.Body.Data) != tc.want {
				t.Fatalf("body %q", last.Body.Data)
			}
			if same := &last.Body.Data[0] == &r.Body[source]; same != owned || (last.Headers == r.Headers) != owned {
				t.Errorf("%s: ownership = %t (headers %t), want %t", tc.cmd, same, last.Headers == r.Headers, owned)
			}
			if owned {
				if cap(last.Body.Data) != len(last.Body.Data) {
					t.Fatal("exposed trailing capacity")
				}
			} else {
				clear(r.Body)
				r.Headers.RemoveStr("Origin")
				if _, ok := last.Headers.GetStr("Origin"); !ok || string(last.Body.Data) != tc.want {
					t.Fatal("lost snapshot")
				}
			}
		}
	}
	p, v := protocolFixture(t)
	padded := append(bytes.Repeat([]byte(" "), 65536), '[', ']')
	p.GetOwned()("main", post(t, "plain", jsonType, padded), func(http.Response[[]byte]) {})
	if string(v.last.Body.Data) != "[]" || &v.last.Body.Data[0] == &padded[65536] {
		t.Fatal("retained padding")
	}
}

func BenchmarkSchemeCommandBody(b *testing.B) {
	for _, name := range []string{"raw", "plain", "typed"} {
		for _, owned := range []bool{false, true} {
			mode := "snapshot"
			if owned {
				mode = "owned"
			}
			b.Run(name+"/"+mode, func(b *testing.B) {
				p := Protocol{JSONCommands: map[string]bool{"typed": true}, ownsSchemeRequest: owned}
				kind := jsonType
				if name == "raw" {
					kind = rawType
				}
				body := []byte(`{"s":"` + strings.Repeat("x", 1<<20) + `"}`)
				r := post(b, name, kind, body)
				b.ReportAllocs()
				b.SetBytes(int64(len(body)))
				for b.Loop() {
					req, err := p.parseInvokeRequest(r)
					if err != nil || len(req.Body.Data) != len(body) {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestParseInvokeCommandObject(t *testing.T) {
	p := Protocol{JSONCommands: map[string]bool{"echo": true}}
	body := []byte(` {"a":1,"a":2} `)
	req, err := p.parseInvokeRequest(post(t, "echo", jsonType, body))
	clear(body)
	if err != nil || req.Arguments == nil || len(req.Arguments.Pairs) != 2 || string(req.Body.Data) != `{"a":1,"a":2}` {
		t.Fatalf("command body %#v, %v", req.Body, err)
	}
	for _, other := range []struct{ command, kind string }{{"echo", rawType}, {"plain", jsonType}} {
		req, err := p.parseInvokeRequest(post(t, other.command, other.kind, []byte(`{"x":1}`)))
		if err != nil || req.Arguments != nil {
			t.Fatalf("unexpected object on %s: %v", other.command, err)
		}
	}
	for _, input := range []string{`{"a":1e999}`, `{"name":"\ud800"}`, `{"a":1} trailing`, `{"a":[1,]}`} {
		_, a := p.parseInvokeRequest(post(t, "echo", jsonType, []byte(input)))
		_, b := p.parseInvokeRequest(post(t, "plain", jsonType, []byte(input)))
		if a == nil || b == nil || a.Error() != b.Error() {
			t.Errorf("input %s produced %v and %v", input, a, b)
		}
	}
}

func TestParseInvokeCommandNumbers(t *testing.T) {
	p := Protocol{JSONCommands: map[string]bool{"echo": true}}
	body := []byte(`{"input":0.9999999999999999}`)
	req, err := p.parseInvokeRequest(post(t, "echo", jsonType, body))
	if err != nil || req.Arguments == nil || len(req.Arguments.Pairs) != 1 || req.Arguments.Pairs[0].Val != 1.0 {
		t.Fatalf("default serde_json conversion: %#v, %v", req.Arguments, err)
	}
	if !bytes.Equal(req.Body.Data, body) {
		t.Fatalf("lost original input for float_roundtrip: %s", req.Body.Data)
	}
}

func TestParseInvokeRequest(t *testing.T) {
	for _, tc := range []struct {
		kind       string
		data, want []byte
		raw        bool
	}{
		{"", []byte{123, 31, 45}, []byte{123, 31, 45}, true},
		{"APPLICATION/JSON", []byte(`{"hello":"world"}`), []byte(`{"hello":"world"}`), false},
		{"application/json;", nil, []byte("{}"), false},
		{"application/octet-stream", nil, nil, true},
	} {
		r := post(t, "write_something", tc.kind, tc.data)
		got, e := (Protocol{}).parseInvokeRequest(r)
		if e != nil || got.Command != "write_something" || got.URL.String() != "tauri://localhost" || got.Callback != 12378123 || got.Error != 6243 || got.InvokeKey != "1234ahdsjkl123" || got.Body.Raw != tc.raw || !bytes.Equal(got.Body.Data, tc.want) || got.Headers.Len() != r.Headers.Len() {
			t.Fatal(got, e)
		}
	}
	r := post(t, "plugin%3Ademo%7Cread%2F%FF?x=1", "", nil)
	setHeader(r.Headers, "Tauri-Callback", "+4294967295")
	got, e := (Protocol{}).parseInvokeRequest(r)
	if e != nil || got.Command != "plugin:demo|read/�" || got.Callback != 4294967295 {
		t.Fatal(got, e)
	}
}
func TestParseInvokeRequestEmptyPath(t *testing.T) {
	r, e := http.BuildRequest(http.NewRequestBuilder().URI("ipc:foo"), []byte{})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = (Protocol{}).parseInvokeRequest(r); e == nil || e.Error() != "missing Tauri-Invoke-Key header" {
		t.Fatal(e)
	}
}
func encrypted(t *testing.T, key *[32]byte, kind string, data []byte) []byte {
	t.Helper()
	b, e := aes.NewCipher(key[:])
	if e != nil {
		t.Fatal(e)
	}
	g, e := cipher.NewGCM(b)
	if e != nil {
		t.Fatal(e)
	}
	nonce := []byte("test-nonce01")
	nonce[0] = byte(len(data))
	return []byte(fmt.Sprintf(`{"nonce":%s,"payload":%s,"contentType":%q}`, byteArray(nonce), byteArray(g.Seal(nil, nonce, data, nil)), kind))
}
func TestParseInvokeRequestIsolation(t *testing.T) {
	p := Protocol{Isolation: new([32]byte)}
	for _, tc := range []struct {
		kind string
		data []byte
		raw  bool
	}{
		{"application/octet-stream", []byte{1, 41, 65, 12, 78}, true}, {"application/json", []byte(`{"hello":"world"}`), false}, {"broken", []byte{2, 3}, true},
	} {
		payload := encrypted(t, p.Isolation, tc.kind, tc.data)
		r := post(t, "write_something", "application/json", payload)
		req, e := p.parseInvokeRequest(r)
		if e != nil || req.Body.Raw != tc.raw || !bytes.Equal(req.Body.Data, tc.data) {
			t.Fatal(e, req)
		}
		other := new([32]byte)
		other[0] = 1
		if _, err := (Protocol{Isolation: other}).parseInvokeRequest(r); err == nil || err.Error() != "AES-GCM" {
			t.Fatal(err)
		}
	}
	if _, e := p.parseInvokeRequest(post(t, "x", "", nil)); e != nil {
		t.Fatal(e)
	}
}

type protocolTestView struct {
	calls     int
	last      InvokeRequest
	reply     ProtocolReply
	channel   uint32
	js        string
	badFormat bool
}

func (v *protocolTestView) Label() string       { return "main" }
func (v *protocolTestView) IsRegistered() bool  { return true }
func (v *protocolTestView) WindowLabel() string { return "main" }
func (v *protocolTestView) IsLocalURL(u *url.URL) bool {
	return u.Scheme() == "tauri" && u.HostStr() == "localhost"
}
func (v *protocolTestView) Dispatch(a AuthorizedInvoke, done func(ProtocolReply)) bool {
	v.calls++
	v.last = a.req
	done(v.reply)
	done(v.reply)
	return true
}
func (v *protocolTestView) SendChannel(id uint32, b ProtocolBody) error { v.channel = id; return nil }
func (v *protocolTestView) FormatRaw(id uint32, b string) (string, error) {
	if v.badFormat && id == 1 {
		return "", fmt.Errorf("bad response")
	}
	return fmt.Sprintf("%d:%s", id, b), nil
}
func (v *protocolTestView) Eval(js string) error { v.js = js; return nil }
func protocolFixture(t testing.TB) (Protocol, *protocolTestView) {
	v := &protocolTestView{reply: ProtocolReply{Body: ProtocolBody{Data: []byte("true")}}}
	p := Protocol{Authority: testAuthority(t, nil, &acl.Resolved{}), Lookup: func(label string) ProtocolView {
		if label == "missing" {
			return nil
		}
		return v
	}, InvokeKey: "1234ahdsjkl123"}
	p.at(CommittedSender{Label: "main", URL: "tauri://localhost/", MainFrame: true})
	return p, v
}
func TestCustomProtocol(t *testing.T) {
	p, v := protocolFixture(t)
	const cors = "access-control-allow-origin=*;access-control-expose-headers=Tauri-Response;"
	for _, tc := range []struct {
		method, label, cmd, origin string
		code                       uint16
		header, body               string
	}{
		{"OPTIONS", "missing", "x", "", 200, "access-control-allow-headers=*;", ""},
		{"GET", "main", "x", "", 405, "content-type=text/plain;", "only POST and OPTIONS are allowed"},
		{"POST", "missing", "x", "", 500, "content-type=text/plain;", "failed to acquire webview reference"},
		{"POST", "main", "x", "null", 500, "content-type=text/plain;", "Origin header is not a valid URL"},
		{"POST", "main", "x", "", 200, "tauri-response=ok;content-type=application/json;", "true"},
		{"POST", "main", "x", "https://example.org", 200, "tauri-response=error;content-type=application/json;", `"Command x not allowed by ACL"`},
		{"POST", "main", "plugin:demo%7Cread", "", 200, "tauri-response=error;content-type=application/json;", `"Command plugin:demo|read not allowed by ACL"`},
	} {
		r := post(t, tc.cmd, "", nil)
		r.Method, _ = http.ParseMethod(tc.method)
		if tc.origin != "" {
			setHeader(r.Headers, "Origin", tc.origin)
		}
		calls := 0
		p.Get()(tc.label, r, func(res http.Response[[]byte]) {
			calls++
			var headers string
			for _, h := range res.Headers.Iter() {
				headers += h.Name.String() + "=" + string(h.Value.Bytes()) + ";"
			}
			if headers != tc.header+cors || res.Status.Uint16() != tc.code || string(res.Body) != tc.body {
				t.Errorf("%+v got %s %s %s", tc, res.Status, headers, res.Body)
			}
		})
		if calls != 1 {
			t.Fatal(tc, calls)
		}
	}
	if v.calls != 1 {
		t.Fatal(v.calls)
	}
	for _, header := range []string{"Origin", "Tauri-Invoke-Key", "Tauri-Callback", "Tauri-Error"} {
		r := post(t, "x", "", nil)
		r.Headers.RemoveStr(header)
		if _, err := p.parseInvokeRequest(r); err == nil || err.Error() != "missing "+header+" header" {
			t.Fatal(header, err)
		}
		v, _ := http.ParseHeaderValueBytes([]byte{255})
		r.Headers.Insert(http.MustParseHeaderName(header), v)
		if _, err := p.parseInvokeRequest(r); err == nil || !strings.Contains(err.Error(), "must be a string") {
			t.Fatal(header, err)
		}
	}
	for _, test := range [][3]string{{"Tauri-Error", "4294967296", "Tauri error header value must be a numeric string"}, {"Tauri-Callback", "-1", "Tauri callback header value must be a numeric string"}, {"Content-Type", "Bad", "unknown content type"}, {"Content-Type", "APPLICATION/JSON; Charset=UTF-8", "content type application/json; charset=utf-8 is not implemented"}} {
		r := post(t, "x", "", nil)
		setHeader(r.Headers, test[0], test[1])
		if _, e := p.parseInvokeRequest(r); e == nil || e.Error() != test[2] {
			t.Fatal(test, e)
		}
	}
	for _, pair := range [][2]string{{"Tauri-Invoke-Key", "wrong"}, {"Tauri-Invoke-Key", p.InvokeKey + "extra"}} {
		r := post(t, "x", "", nil)
		setHeader(r.Headers, pair[0], pair[1])
		p.Get()("main", r, func(http.Response[[]byte]) { t.Fatal("unexpected answer") })
	}
	if v.calls != 1 {
		t.Fatal("unauthorized dispatch")
	}
	p.Debug = true
	p.Get()("main", post(t, "plugin:demo%7Cread", "", nil), func(r http.Response[[]byte]) {
		if string(r.Body) != `"demo.read not allowed. Plugin not found"` {
			t.Fatal(string(r.Body))
		}
	})
	v.reply.Body = ProtocolBody{Raw: true, Data: []byte{0, 255}}
	p.Get()("main", post(t, "x", "", nil), func(r http.Response[[]byte]) {
		h, _ := r.Headers.GetStr("Content-Type")
		if string(h.Bytes()) != "application/octet-stream" || !bytes.Equal(r.Body, []byte{0, 255}) {
			t.Fatal(r)
		}
	})
}
func TestMessageHandler(t *testing.T) {
	const message = `{"cmd":"x","callback":1,"error":2,"payload":{},"__TAURI_INVOKE_KEY__":"1234ahdsjkl123","options":{"headers":{"x-test":"value","Origin":"https://wrong.example"},"customProtocolIpcBlocked":false}}`
	send := func(p Protocol, msg string) {
		r, e := http.BuildRequest(http.NewRequestBuilder().Extension(CommittedSender{Label: "main", URL: "tauri://localhost/", MainFrame: true}).URI("tauri://localhost/"), msg)
		if e != nil {
			t.Fatal(e)
		}
		p.MessageHandler()("main", r)
	}
	for _, tc := range []struct {
		data                        string
		apple, blocked, raw, failed bool
		channel                     uint32
		js                          string
	}{
		{"{}", false, false, false, false, 1, ""}, {"[2]", true, false, false, false, 0, "1:[2]"}, {"{}", false, true, false, false, 0, "1:{}"},
		{"true", false, false, false, false, 0, "1:true"}, {"xy", false, false, true, false, 1, ""}, {"xy", true, false, true, false, 0, "1:[120,121]"},
		{"null", false, false, false, true, 0, "2:null"},
	} {
		p, v := protocolFixture(t)
		p.Apple = tc.apple
		v.reply = ProtocolReply{ProtocolBody{tc.raw, []byte(tc.data)}, tc.failed}
		msg := message
		if tc.blocked {
			msg = strings.Replace(msg, "false", "true", 1)
		}
		send(p, msg)
		if v.calls != 1 || v.channel != tc.channel || v.js != tc.js || !v.last.Headers.ContainsKeyStr("x-test") {
			t.Fatal(tc, v)
		}
	}
	p, v := protocolFixture(t)
	v.badFormat = true
	send(p, message)
	if v.js != `2:"bad response"` {
		t.Fatal(v.js)
	}
	for _, bad := range []string{"{}", strings.Replace(message, "x-test", "bad header", 1), strings.Replace(message, "\"callback\":1", "\"callback\":1,\"callback\":2", 1), strings.Replace(message, "\"cmd\"", "\"CMD\"", 1)} {
		v.js = ""
		send(p, bad)
		if !strings.HasPrefix(v.js, "console.error(") || v.calls != 1 {
			t.Fatal(v.js)
		}
	}
	p.Isolation = new([32]byte)
	send(p, strings.Replace(message, "{}", string(encrypted(t, p.Isolation, rawType, []byte{1, 2})), 1))
	if v.calls != 2 || v.last.Body.Raw || string(v.last.Body.Data) != "[1,2]" {
		t.Fatal(v)
	}
}

func TestProtocolJSONAndLossyCommand(t *testing.T) {
	for _, tc := range [][2]string{{"not-json", "expected ident at line 1 column 2"}, {"{", "EOF while parsing an object at line 1 column 1"}, {`[1,]`, "trailing comma at line 1 column 4"}, {`"\uD800"`, "unexpected end of hex escape at line 1 column 8"}, {"1e400", "number out of range at line 1 column 5"}} {
		_, err := (Protocol{}).protocolJSON([]byte(tc[0]))
		if err == nil || err.Error() != tc[1] {
			t.Error(tc, err)
		}
	}
	if _, err := (Protocol{}).protocolJSON([]byte(`"\uD800\uDC00"`)); err != nil {
		t.Error(err)
	}
	if _, err := (Protocol{}).protocolJSON([]byte(strings.Repeat("[", 128) + strings.Repeat("]", 128))); err == nil {
		t.Fatal("recursion limit")
	}
	if got := lossyCommand([]byte{0xe2, 0x82, 'a', 0xff, 0xfe}); got != "�a��" {
		t.Fatal(got)
	}
}

func TestProtocolAuthorityBoundary(t *testing.T) {
	p, v := protocolFixture(t)
	p.Authority = testAuthority(t, nil, &acl.Resolved{HasAppACL: true})
	send := func(cmd, origin string) string {
		r := post(t, cmd, "", nil)
		setHeader(r.Headers, "Origin", origin)
		p.at(CommittedSender{Label: "main", URL: origin, MainFrame: true})
		var result string
		p.Get()("main", r, func(res http.Response[[]byte]) { result = string(res.Body) })
		return result
	}
	if send("x", "tauri://localhost") != `"Command x not allowed by ACL"` || v.calls != 0 {
		t.Fatal("app ACL skipped")
	}
	p.Authority.AllowCommand("x", remoteContext(t, "https://example.org"))
	if send("x", "https://example.org") != "true" || v.calls != 1 {
		t.Fatal("grant missing")
	}
	if send("x", "https://example.org.evil") != "\"Command x not allowed by ACL\"" || v.calls != 1 {
		t.Fatal("wrong origin")
	}
	if send(FetchChannelCommand, "tauri://localhost") != "true" || v.calls != 2 {
		t.Fatal("channel fetch exemption")
	}
	if send(FetchChannelCommand+"Extra", "tauri://localhost") != `"Command plugin:__TAURI_CHANNEL__|fetchExtra not allowed by ACL"` || v.calls != 2 {
		t.Fatal("fetch exception widened")
	}
	r, err := http.BuildRequest(http.NewRequestBuilder().Extension(CommittedSender{Label: "main", URL: "tauri://localhost/", MainFrame: true}).URI("tauri://localhost"), `["plugin:__TAURI_CHANNEL__|fetch",1,2,null,null,"1234ahdsjkl123"]`)
	if err != nil {
		t.Fatal(err)
	}
	v.reply.Body.Data = []byte("{}")
	p.MessageHandler()("main", r)
	if v.calls != 3 || v.channel != 0 || v.js != "1:{}" {
		t.Fatal("channel fetch recursed", v)
	}
	p.MessageHandler()("missing", r)
	if v.calls != 3 {
		t.Fatal("missing view")
	}
}

func TestMessageErrors(t *testing.T) {
	p, v := protocolFixture(t)
	for _, tc := range [][2]string{
		{"{}", "JSON error: missing field `cmd` at line 1 column 2"},
		{`{"cmd":null}`, "JSON error: invalid type: null, expected a string at line 1 column 11"},
		{`{"cmd":"x","cmd":"y"}`, "JSON error: duplicate field `cmd` at line 1 column 16"},
	} {
		r, e := http.BuildRequest(http.NewRequestBuilder().URI("https://example.org"), tc[0])
		if e != nil {
			t.Fatal(e)
		}
		p.MessageHandler()("main", r)
		if v.js != "console.error("+string(jsonString(tc[1]))+")" || v.calls != 0 {
			t.Fatalf("%s", v.js)
		}
	}
}

type pendingView struct {
	protocolTestView
	live     bool
	complete func(ProtocolReply)
}

func (v *pendingView) IsRegistered() bool { return v.live }
func (v *pendingView) Dispatch(_ AuthorizedInvoke, done func(ProtocolReply)) bool {
	v.complete = done
	return true
}
func TestDelayedMessage(t *testing.T) {
	p, _ := protocolFixture(t)
	old, next := &pendingView{live: true}, &pendingView{live: true}
	current := old
	p.Lookup = func(string) ProtocolView { return current }
	r, e := http.BuildRequest(http.NewRequestBuilder().Extension(CommittedSender{Label: "main", URL: "tauri://localhost/", MainFrame: true}).URI("tauri://localhost"), `["echo",1,2,null,null,"1234ahdsjkl123"]`)
	if e != nil {
		t.Fatal(e)
	}
	p.MessageHandler()("main", r)
	if old.complete == nil {
		t.Fatal("no request")
	}
	old.live = false
	current = next
	old.complete(ProtocolReply{Body: ProtocolBody{Data: []byte("true")}})
	if old.js != "" || next.js != "" {
		t.Fatal("late delivery")
	}
	p.MessageHandler()("main", r)
	next.complete(ProtocolReply{Body: ProtocolBody{Data: []byte("true")}})
	next.complete(ProtocolReply{Body: ProtocolBody{Data: []byte("false")}})
	if next.js != "1:true" {
		t.Fatal(next.js)
	}
}

type childView struct{ *protocolTestView }

func (*childView) WindowLabel() string { return "parent" }

func TestProtocolLabelBinding(t *testing.T) {
	for _, tc := range []struct {
		window, view string
		allowed      bool
	}{
		{"parent", "never", true}, {"never", "main", true}, {"main", "never", false}, {"never", "parent", false},
	} {
		p, v := protocolFixture(t)
		p.Lookup = func(string) ProtocolView { return &childView{v} }
		grant := acl.ResolvedCommand{Context: acl.LocalContext(), Windows: []acl.GlobPattern{glob(t, tc.window)}, Webviews: []acl.GlobPattern{glob(t, tc.view)}}
		p.Authority = testAuthority(t, nil, &acl.Resolved{HasAppACL: true, AllowedCommands: map[string][]acl.ResolvedCommand{"read": {grant}}})
		var got string
		p.Get()("main", post(t, "read", "", nil), func(r http.Response[[]byte]) { got = string(r.Body) })
		if tc.allowed && (v.calls != 1 || got != "true") || !tc.allowed && (v.calls != 0 || got != `"Command read not allowed by ACL"`) {
			t.Fatal(tc, got, v.calls)
		}
	}
}

func TestMissingAuthorityAndOpaqueRefusals(t *testing.T) {
	const refusal = `"Command read not allowed by ACL"`
	for _, origin := range []string{"tauri://localhost", "data:text/plain,hello", "about:blank", "file:///demo", "blob:https://example.org/id", "app://example.org"} {
		p, v := protocolFixture(t)
		if origin == "tauri://localhost" {
			p.Authority = nil
		}
		r := post(t, "read", "", nil)
		setHeader(r.Headers, "Origin", origin)
		replies := 0
		p.Get()("main", r, func(res http.Response[[]byte]) {
			replies++
			h, ok := res.Headers.GetStr(responseHeader)
			if !ok || string(h.Bytes()) != responseError || string(res.Body) != refusal {
				t.Fatal(origin, string(res.Body))
			}
		})
		if replies != 1 || v.calls != 0 {
			t.Fatal(origin, replies, v.calls)
		}
		if origin == "tauri://localhost" || origin == "app://example.org" {
			msg, err := http.BuildRequest(http.NewRequestBuilder().URI(origin), `["read",1,2,null,null,"1234ahdsjkl123"]`)
			if err != nil {
				t.Fatal(err)
			}
			p.MessageHandler()("main", msg)
			if v.js != "2:"+refusal || v.calls != 0 {
				t.Fatal(origin, v.js)
			}
		}
	}
	if validInvokeKey("", "") || validInvokeKey("key", "key-extra") || validInvokeKey("key-extra", "key") || !validInvokeKey("key", "key") {
		t.Fatal("invoke key must match exactly and be configured")
	}
}

func TestProtocolCommittedSender(t *testing.T) {
	p, v := protocolFixture(t)
	// Runtime snapshots belong to the frame that actually sent the request.
	// Starting and cancelling a navigation never replace that snapshot.
	local := CommittedSender{Label: "main", URL: "tauri://localhost/document", MainFrame: true}
	remote := CommittedSender{Label: "main", URL: "https://example.org/remote", MainFrame: true}
	for _, transport := range []string{"post", "message"} {
		for _, tc := range []struct {
			name   string
			sender CommittedSender
			allow  bool
		}{
			{"missing", CommittedSender{}, false},
			{"other view", CommittedSender{Label: "other", URL: local.URL, MainFrame: true}, false},
			{"subframe", CommittedSender{Label: "main", URL: local.URL, MainFrame: false}, false},
			{"started local", remote, false}, {"cancelled local", remote, false},
			{"committed local", local, true}, {"started remote", local, true},
			{"cancelled remote", local, true}, {"committed remote", remote, false},
		} {
			t.Run(transport+"/"+tc.name, func(t *testing.T) {
				before := v.calls
				if transport == "post" {
					d := p.at(tc.sender)
					r := post(t, "read", "", nil)
					r.Extensions.Insert(local) // only the value counts here
					replies := 0
					p.Get()("main", r, func(res http.Response[[]byte]) {
						replies++
						if (string(res.Body) == "true") != tc.allow {
							t.Error(string(res.Body))
						}
					})
					d.Close() // what waits for its document gets its answer
					if replies != 1 {
						t.Errorf("%d replies", replies)
					}
				} else {
					builder := http.NewRequestBuilder().URI("tauri://localhost/")
					if tc.sender.URL != "" {
						builder.Extension(tc.sender)
					}
					r, err := http.BuildRequest(builder, `["read",1,2,{},null,"1234ahdsjkl123"]`)
					if err != nil {
						t.Fatal(err)
					}
					p.MessageHandler()("main", r)
				}
				if (v.calls == before+1) != tc.allow {
					t.Fatal(v.calls, before)
				}
				if tc.allow && v.last.URL.String() != local.URL {
					t.Fatal(v.last.URL)
				}
			})
		}
	}
}

func TestProtocolUnknownFrame(t *testing.T) {
	const doc = "tauri://localhost/page"
	for _, route := range []string{"post", "message"} {
		for _, name := range []string{"ready", "pending navigation", "wrong key", "child without key", "known child", "no origin", "foreign origin", "allowed origin with foreign commit", "all frames", "uncommitted", "no generation", "other engine", "conflicting frame", "no document"} {
			t.Run(route+"/"+name, func(t *testing.T) {
				p, v := protocolFixture(t)
				p.WebKitGTK = true
				ready := true
				sender := CommittedSender{Label: "main", URL: doc, FrameUnknown: true, TopFrameOnly: true, IsCurrent: func() bool { return ready }}
				origin, key := "tauri://localhost", p.InvokeKey
				want := false
				switch name {
				case "ready", "pending navigation":
					want = true
				case "wrong key":
					key = "wrong"
				case "child without key":
					key = ""
				case "known child":
					sender.FrameUnknown = false
				case "no origin":
					origin = ""
				case "foreign origin":
					origin = "https://example.org"
				case "allowed origin with foreign commit":
					// The local Origin passes policy independently of this check.
					sender.URL = "https://example.org/page"
				case "all frames":
					sender.TopFrameOnly = false
				case "uncommitted":
					ready = false
				case "no generation":
					sender.IsCurrent = nil
				case "other engine":
					p.WebKitGTK = false
				case "conflicting frame":
					sender.MainFrame = true
				case "no document":
					sender.URL = ""
				}
				d := p.at(sender)
				if route == "post" {
					r := post(t, "read", "", nil)
					setHeader(r.Headers, "Tauri-Invoke-Key", key)
					if origin == "" {
						r.Headers.RemoveStr("Origin")
					} else {
						setHeader(r.Headers, "Origin", origin)
					}
					p.Get()("main", r, func(http.Response[[]byte]) {})
					d.Close()
				} else {
					r, err := http.BuildRequest(http.NewRequestBuilder().URI(origin+"/").Extension(sender), fmt.Sprintf(`["read",1,2,{},null,%q,%q]`, key, testDocument))
					if err != nil {
						t.Fatal(err)
					}
					p.MessageHandler()("main", r)
				}
				if (v.calls == 1) != want {
					t.Fatalf("dispatches %d, want dispatch %t", v.calls, want)
				}
				if want && v.last.URL.String() != doc {
					t.Fatalf("policy URL %s, want %s", v.last.URL, doc)
				}
			})
		}
	}
}

func TestProtocolPageGeneration(t *testing.T) {
	p, _ := protocolFixture(t)
	v := &pendingView{live: true}
	p.Lookup = func(string) ProtocolView { return v }
	p.WebKitGTK, p.Documents = true, nil
	generation, ready := 1, true
	sender := CommittedSender{Label: "main", URL: "tauri://localhost/a", FrameUnknown: true, TopFrameOnly: true, IsCurrent: func() bool { return generation == 1 && ready }}
	deliver := func() {
		r, err := http.BuildRequest(http.NewRequestBuilder().URI("tauri://localhost/").Extension(sender), `["read",1,2,{},null,"1234ahdsjkl123"]`)
		if err != nil {
			t.Fatal(err)
		}
		p.MessageHandler()("main", r)
	}
	deliver()
	if v.complete == nil {
		t.Fatal("current page did not dispatch")
	}
	old := v.complete
	v.complete = nil
	generation, ready = 2, false
	sender.IsCurrent = func() bool { return generation == 2 && ready }
	deliver()
	if v.complete != nil {
		t.Fatal("dispatched before injection")
	}
	ready = true
	old(ProtocolReply{Body: ProtocolBody{Data: []byte("true")}})
	if v.js != "" {
		t.Fatal("old page reply delivered", v.js)
	}
	deliver()
	if v.complete == nil {
		t.Fatal("new page did not dispatch")
	}
}

func TestAuthorizedInvokeChecksRecipient(t *testing.T) {
	p, _ := protocolFixture(t)
	v, other := &pendingView{live: true}, &pendingView{live: true}
	current := true
	u, _ := url.Parse("tauri://localhost/")
	req := InvokeRequest{Command: "go", InvokeKey: p.InvokeKey, URL: u, Sender: CommittedSender{Label: "main", URL: u.String(), MainFrame: true, IsCurrent: func() bool { return current }}}
	a, _ := p.Authorize(v, req)
	if _, _, ok := a.For(v); !ok {
		t.Fatal("authorized request lost")
	}
	if _, _, ok := a.For(other); ok {
		t.Fatal("wrong view")
	}
	v.live = false
	if _, _, ok := a.For(v); ok {
		t.Fatal("closed view")
	}
	v.live, current = true, false
	if _, _, ok := a.For(v); ok {
		t.Fatal("old document")
	}
}

// serde_json::from_slice::<serde_json::Value> as in parse_invoke_request
// in Tauri 2.12.7. Error positions refer to bytes, not runes.
func TestInvokeJSONDiagnostics(t *testing.T) {
	for input, want := range map[string]string{
		"[":                        "EOF while parsing a list at line 1 column 1",
		"fal":                      "EOF while parsing a value at line 1 column 3",
		"1234e":                    "EOF while parsing a value at line 1 column 5",
		"007":                      "invalid number at line 1 column 2",
		`"abc`:                     "EOF while parsing a string at line 1 column 4",
		`"\uD8"`:                   "EOF while parsing a string at line 1 column 6",
		`"\uazzz"`:                 "invalid escape at line 1 column 7",
		`"\uD800\r"`:               "unexpected end of hex escape at line 1 column 9",
		"\n [\"x\", \"\\uazzz\"] ": "invalid escape at line 2 column 14",
	} {
		_, err := (Protocol{}).parseInvokeRequest(post(t, "run", jsonType, []byte(input)))
		if err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %s", input, err, want)
		}
	}
}

func TestInvokeBodyOwnership(t *testing.T) {
	for _, tc := range []struct{ kind, input, want string }{
		{jsonType, `  {"n":1.00, "n":1e2, "x":"\u0041"}  `, `{"n":1.00, "n":1e2, "x":"\u0041"}`},
		{rawType, "\x00a\xff", "\x00a\xff"},
	} {
		r := post(t, "run", tc.kind, []byte(tc.input))
		req, err := (Protocol{}).parseInvokeRequest(r)
		if err != nil {
			t.Fatal(err)
		}
		clear(r.Body)
		if string(req.Body.Data) != tc.want {
			t.Errorf("%s: %q", tc.kind, req.Body.Data)
		}
	}
}

func TestPrecisionInvokeValidation(t *testing.T) {
	p := Protocol{JSONCommands: map[string]bool{"echo": true}, JSONFeatures: serdejson.Features{}.WithPrecision(true, "1.0.157")}
	for _, name := range []string{"echo", "plugin:store|set"} {
		body := []byte(`{"x":1e999}`)
		req, err := p.parseInvokeRequest(post(t, name, jsonType, body))
		if err != nil || string(req.Body.Data) != string(body) {
			t.Fatalf("%s: %s %v", name, req.Body.Data, err)
		}
		if name == "echo" {
			if req.Arguments == nil || !req.ArgumentFeatures.SameParser(p.JSONFeatures) {
				t.Fatal("missing precision arguments")
			}
			x, ok := req.Arguments.Pairs[0].Val.(serdejson.Number)
			if !ok || x.String() != "1e+999" {
				t.Fatalf("number %v", x)
			}
		}
		for _, bad := range []string{`{"x":1e}`, `{"x": 12,}`, `{"x":"\uD800"}`} {
			if _, e := p.parseInvokeRequest(post(t, name, jsonType, []byte(bad))); e == nil {
				t.Errorf("%s accepted %s", name, bad)
			}
		}
	}
}

func BenchmarkSchemeReply(b *testing.B) {
	p, _ := protocolFixture(b)
	send := p.GetOwned()
	template := post(b, "plain", jsonType, []byte("{}"))
	var received int
	reply := func(r http.Response[[]byte]) {
		if r.Headers.KeysLen() != 4 || string(r.Body) != "true" {
			b.Fatal("unexpected scheme reply")
		}
		received++
	}
	b.ReportAllocs()
	for b.Loop() {
		r := template
		r.Headers = template.Headers.Clone()
		send("main", r, reply)
	}
	if received != b.N {
		b.Fatal(received)
	}
}

// The messages of a page whose content policy blocks every request.
func BenchmarkBlockedMessage(b *testing.B) {
	p, v := protocolFixture(b)
	send := p.MessageHandler()
	messages := make([]http.Request[string], 1<<14)
	for i := range messages {
		r, err := http.BuildRequest(http.NewRequestBuilder().Extension(CommittedSender{Label: "main", URL: "tauri://localhost/", MainFrame: true}).URI("tauri://localhost/"), fmt.Sprintf(
			`{"__TAURI_DOCUMENT__":%q,"cmd":"x","callback":%d,"error":2,"payload":{},"options":{"customProtocolIpcBlocked":true},"__TAURI_INVOKE_KEY__":%q}`, testDocument, i, p.InvokeKey))
		if err != nil {
			b.Fatal(err)
		}
		messages[i] = r
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		send("main", messages[i%len(messages)])
	}
	if v.calls != b.N {
		b.Fatal(v.calls)
	}
}

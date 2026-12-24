package android

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	h "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/wry"
)

// The request is a JVM argument. The iterator survives across nested
// frames. Each frame reuses the same three local slots, never global refs.
type webThread struct {
	url     string
	method  string
	headers [][2]string
	index   int
	frame   bool
	fail    string
	trace   []string
	result  ResourceResponse
}

func (e *webThread) step(s string) error {
	e.trace = append(e.trace, s)
	if e.fail == s {
		return errors.New("Java exception in " + s)
	}
	return nil
}
func (e *webThread) Frame(fn func() error) error {
	if e.frame {
		panic("unexpected nesting")
	}
	if err := e.step("push"); err != nil {
		return err
	}
	e.frame = true
	defer func() { e.frame = false; e.trace = append(e.trace, "pop") }()
	return fn()
}
func (e *webThread) HeaderBytes(r Ref) (string, error) {
	if !e.frame || r < 711 || r > 712 {
		panic("expired string")
	}
	return e.headers[e.index-1][r-711], e.step(fmt.Sprint("text", r))
}
func (e *webThread) Call(r Ref, name, sig string, _ ...Arg) (Value, error) {
	if err := e.step(name); err != nil {
		return Value{}, err
	}
	var v Value
	switch name {
	case "getUrl":
		v.Object = 701
	case "toString":
		v.Text = e.url
	case "getMethod":
		v.Text = e.method
	case "getRequestHeaders":
		v.Object = 702
	case "entrySet":
		v.Object = 703
	case "iterator":
		v.Object = 704
	case "hasNext":
		if e.index < len(e.headers) {
			v.Int = 1
		}
	case "next":
		if !e.frame {
			panic("no frame")
		}
		e.index++
		v.Object = 710
	case "getKey", "getValue":
		if !e.frame || r != 710 {
			panic("expired entry")
		}
		v.Object = 711
		if name == "getValue" {
			v.Object++
		}
	default:
		panic(name)
	}
	return v, nil
}
func (e *webThread) Response(r ResourceResponse) (Ref, error) {
	if err := e.step("response"); err != nil {
		return 0, err
	}
	e.result = r
	e.result.Body = bytes.Clone(r.Body)
	return 705, nil
}
func requestThread() *webThread {
	return &webThread{url: "https://demo.localhost/file", method: "GET", headers: [][2]string{{"Range", "bytes=10-12"}, {"bad header", "ignored"}, {"invalid", "bad\nvalue"}}}
}
func localView(t *testing.T, f *fake, p *MainPipe, protocol wry.CustomProtocolHandler, ipc func(wry.Request[string])) *InnerWebView {
	uri := "demo://localhost/"
	a := wry.NewWebViewAttributes(false)
	a.URL = &uri
	a.CustomProtocols["demo"] = protocol
	a.IPCHandler = ipc
	return f.create(t, p, 101, a, wry.PlatformSpecificWebViewAttributes{UseHTTPS: true})
}
func TestRequestFramesAndExceptions(t *testing.T) {
	f, p := newFake(t)
	body := []byte{0, 1, 255}
	v := localView(t, f, p, func(id string, r wry.Request[[]byte], reply *wry.RequestAsyncResponder) {
		if id != "1" || r.URI.String() != "demo://localhost/file" || r.Method.String() != "GET" || len(r.Body) != 0 {
			t.Error(id, r)
		}
		if _, ok := r.Headers.Get(h.MustParseHeaderName("invalid")); ok {
			t.Error("invalid header")
		}
		got, _ := r.Headers.Get(h.MustParseHeaderName("range"))
		if string(got.Bytes()) != "bytes=10-12" {
			t.Error(got)
		}
		resp := h.NewResponse(body)
		resp.Status, _ = h.StatusCodeFromUint16(206)
		resp.Headers.Insert(contentType, h.MustHeaderValue(" video/mp4 ; Charset=ignored; charset=abc=def; charset=last"))
		resp.Headers.Insert(h.MustParseHeaderName("content-length"), h.MustHeaderValue("3"))
		resp.Headers.Insert(h.MustParseHeaderName("content-range"), h.MustHeaderValue("bytes 10-12/24"))
		for _, s := range []string{"first", "last"} {
			resp.Headers.Append(h.MustParseHeaderName("x-a"), h.MustHeaderValue(s))
		}
		reply.Respond(resp)
	}, nil)
	key := p.proxies[v.activity].instance.key
	e := requestThread()
	for i := 0; i < 1024; i++ {
		e.headers = append(e.headers, [2]string{"x-many", "v"})
	}
	ref, err := p.HandleRequest(e, key, 700, true)
	if ref != 705 || err != nil || e.frame || e.index != 1027 {
		t.Fatal(ref, err, e.index)
	}
	want := []string{"getUrl", "toString", "getMethod", "getRequestHeaders", "entrySet", "iterator", "hasNext", "push", "next", "getKey", "text711", "getValue", "text712", "pop"}
	if !slices.Equal(e.trace[:len(want)], want) {
		t.Fatal(e.trace[:len(want)])
	}
	r := e.result
	if r.Status != 206 || r.Reason != "Partial Content" || *r.MIME != "video/mp4" || *r.Encoding != "abc" || len(r.Headers) != 2 || r.Headers["x-a"] != "last" || r.Headers["content-range"] != "bytes 10-12/24" || !bytes.Equal(r.Body, body) {
		t.Fatal(r)
	}
	for _, name := range append(want[:len(want)-1], "response") {
		other := requestThread()
		other.fail = name
		if ref, err := p.HandleRequest(other, key, 700, true); err == nil || ref != 0 || other.frame {
			t.Error(name, ref, err)
		}
	}
	other := requestThread()
	other.method = "bad method"
	if ref, err := p.HandleRequest(other, key, 700, true); err != nil || ref != 0 {
		t.Fatal(ref, err)
	}
	f.empty(t, p, 1)
	body[0] = 9
	if r.Body[0] != 0 {
		t.Fatal("Java stream still refers to Go bytes")
	}
}
func TestStatusAndAbsentContentType(t *testing.T) {
	for _, code := range []int{0, 100, 199, 200, 299, 300, 399, 400, 499, 599, 600, 999} {
		resp := h.NewResponse([]byte("x"))
		resp.Status, _ = h.StatusCodeFromUint16(uint16(code))
		out, ok := resourceResponse(resp)
		if ok != (code >= 100 && code <= 299 || code >= 400 && code <= 599) || out.MIME != nil || out.Encoding != nil || code == 599 && out.Reason != "OK" {
			t.Fatal(code, out)
		}
	}
	r := h.NewResponse(make([]byte, 4<<20))
	r.Headers.Insert(contentType, h.MustHeaderValue("text/plain; Charset=UTF-8"))
	if out, ok := resourceResponse(r); !ok || out.Encoding != nil || len(out.Body) != 4<<20 {
		t.Fatal("bad encoding or size")
	}
}
func TestSenderAndLateCallbacks(t *testing.T) {
	f, p := newFake(t)
	count := 0
	v := localView(t, f, p, nil, func(req wry.Request[string]) {
		count++
		if doc, ok := h.GetExtension[CommittedDocument](req.Extensions); !ok || !doc.MainFrame || doc.URL != "https://demo.localhost/path?q=1#part" {
			t.Error(doc)
		}
		if req.Body != "hello" {
			t.Error(req)
		}
	})
	key := p.proxies[1].instance.key
	origin := "https://demo.localhost"
	if p.IPCOrigin(key) != origin {
		t.Fatal(p.IPCOrigin(key))
	}
	for _, bad := range []string{"", "null", "about:blank", "http://demo.localhost", "https://demo.localhost:444", "https://demo.localhost.evil", "https://demo.localhost@evil", "https://evil"} {
		if p.IPC(key, origin+"/", "hello", bad, true) || p.IPC(key, bad+"/", "hello", origin, true) {
			t.Fatal(bad)
		}
	}
	if p.IPC(key, origin+"/", "hello", origin, false) || p.IPC("unknown", origin+"/", "hello", origin, true) || count != 0 {
		t.Fatal("untrusted sender")
	}
	if !p.IPC(key, origin+"/path?q=1#part", "hello", origin, true) || count != 1 {
		t.Fatal(count)
	}
	must(t, v.Eval("old", func(string) { t.Error("old evaluation") }))
	must(t, p.Recv())
	old := f.evalID
	must(t, p.AndroidSetup(f, 201))
	must(t, p.Recv())
	current := p.proxies[1].instance.key
	if key == current || p.OnEval(key, old, "x") || p.OnEval(current, old, "x") || p.IPC(key, origin+"/", "hello", origin, true) {
		t.Fatal("late callback")
	}
	called := 0
	must(t, v.Eval("new", func(string) { called++ }))
	must(t, p.Recv())
	if p.OnEval(key, f.evalID, "x") || !p.OnEval(current, f.evalID, "x") || p.OnEval(current, f.evalID, "x") || called != 1 {
		t.Fatal("evaluation ownership")
	}
	f.empty(t, p, 1)
	if p.IPC(current, origin+"/", "hello", origin, true) || p.OnEval(current, f.evalID, "x") {
		t.Fatal("destroyed callback")
	}
}
func TestWorkerRequestDuringTeardown(t *testing.T) {
	for _, rotate := range []bool{true, false} {
		f, p := newFake(t)
		started := make(chan *wry.RequestAsyncResponder, 1)
		localView(t, f, p, func(_ string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) { started <- r }, nil)
		key := p.proxies[1].instance.key
		done := make(chan Ref, 1)
		go func() { r, _ := p.HandleRequest(requestThread(), key, 700, true); done <- r }()
		var responder *wry.RequestAsyncResponder
		select {
		case responder = <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("request did not start")
		}
		must(t, p.Destroy(1, key, rotate))
		if p.lookup(key) != nil {
			t.Fatal("key still live while destroy waits for UI drain")
		}
		must(t, p.Recv())
		if rotate {
			must(t, p.AndroidSetup(f, 201))
			must(t, p.Recv())
		}
		select {
		case r := <-done:
			if r != 0 {
				t.Fatal("unexpected result")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("waiter retained")
		}
		responder.Respond(h.NewResponse([]byte("late")))
		go func() { r, _ := p.HandleRequest(requestThread(), key, 700, true); done <- r }()
		select {
		case r := <-done:
			if r != 0 {
				t.Fatal("stale request")
			}
		case <-time.After(time.Second):
			t.Fatal("entered stale handler")
		}
		if rotate {
			f.empty(t, p, 1)
		}
	}
}
func TestPageTitleAssetAndPermissions(t *testing.T) {
	f, p := newFake(t)
	var calls []string
	domain := "local.example"
	attrs := wry.WebViewAttributes{
		NavigationHandler:           func(s string) bool { return s == "allow" },
		DocumentTitleChangedHandler: func(s string) { calls = append(calls, s) },
		OnPageLoadHandler:           func(k wry.PageLoadEvent, s string) { calls = append(calls, fmt.Sprint(k, s)) },
		PermissionHandler: func(k wry.PermissionKind) wry.PermissionResponse {
			if k == wry.PermissionKindCamera {
				return wry.PermissionResponseAllow
			}
			if k == wry.PermissionKindOther {
				return wry.PermissionResponseDefault
			}
			return wry.PermissionResponseDeny
		},
	}
	f.create(t, p, 101, attrs, wry.PlatformSpecificWebViewAttributes{AssetLoaderDomain: &domain})
	key := p.proxies[1].instance.key
	if p.ShouldOverride(key, "allow") || !p.ShouldOverride(key, "block") || *p.AssetLoaderDomain(key) != domain {
		t.Fatal("callbacks")
	}
	p.PageLoad(key, "page", wry.PageLoadStarted)
	p.HandleReceivedTitle(key, "title")
	p.PageLoad(key, "page", wry.PageLoadFinished)
	if !slices.Equal(calls, []string{"0page", "title", "1page"}) {
		t.Fatal(calls)
	}
	for resource, want := range map[string]int{"VIDEO_CAPTURE": 1, "AUDIO_CAPTURE": 2, "PROTECTED_MEDIA_ID": 2, "MIDI_SYSEX": 2, "unknown": 0} {
		if p.OnPermissionRequestNative(key, "android.webkit.resource."+resource) != want {
			t.Fatal(resource)
		}
	}
	if !p.OnGeolocationPermissionRequestNative(key) {
		t.Fatal("geolocation")
	}
	f.empty(t, p, 1)
	if p.AssetLoaderDomain(key) != nil || p.ShouldOverride(key, "block") || p.OnGeolocationPermissionRequestNative(key) || p.OnPermissionRequestNative(key, "android.webkit.resource.VIDEO_CAPTURE") != 0 {
		t.Fatal("expired")
	}
}

func TestSenderPolicy(t *testing.T) {
	for _, tc := range []struct {
		page    string
		https   bool
		allowed string
	}{
		{"tauri://localhost/start", false, "http://tauri.localhost"},
		{"http://tauri.localhost/", false, "http://tauri.localhost"},
		{"https://tauri.localhost/", true, "https://tauri.localhost"},
		{"https://tauri.localhost:8443/", true, "https://tauri.localhost:8443"},
		{"app://example.com/", true, ""},
		{"https://example.org/", true, ""},
		{"app://evil.localhost.example/", true, ""},
	} {
		t.Run(tc.page, func(t *testing.T) {
			f, p := newFake(t)
			attrs := wry.NewWebViewAttributes(false)
			attrs.URL = &tc.page
			attrs.CustomProtocols["tauri"] = nil
			attrs.CustomProtocols["app"] = nil
			calls := 0
			attrs.IPCHandler = func(r wry.Request[string]) {
				calls++
				value, ok := r.Headers.GetStr("origin")
				origin, err := value.ToStr()
				if !ok || err != nil || r.URI.String() != origin+"/path?q=1" {
					t.Fatalf("sender %q page %s", origin, r.URI.String())
				}
			}
			asset := "app.assets"
			pl := wry.PlatformSpecificWebViewAttributes{AssetLoaderDomain: &asset, UseHTTPS: tc.https, IPCOrigins: []string{"https://allowed.example", "https://user@host", "https://*.example", "file://host", "https://remote.example/path"}}
			v := f.create(t, p, 101, attrs, pl)
			pl.IPCOrigins[0] = "https://mutated.example"
			key := p.proxies[1].instance.key
			good := []string{"https://app.assets", "https://allowed.example", v.scheme() + "://tauri.localhost"}
			if tc.allowed != "" {
				good = append(good, tc.allowed)
			}
			rules := strings.Split(p.IPCOrigin(key), "\n")
			for _, o := range good {
				if !slices.Contains(rules, o) || !p.IPC(key, o+"/path?q=1", "test", o, true) {
					t.Fatal(o, rules)
				}
			}
			for _, o := range []string{"https://example.org", "https://app.example.com", "https://app.evil.localhost.example", "https://user@host", "https://*.example", "file://host", "https://remote.example", "https://mutated.example"} {
				if slices.Contains(rules, o) || p.IPC(key, o+"/path?q=1", "test", o, true) {
					t.Fatal(o, rules)
				}
			}
			if calls != len(good) || p.IPC(key, good[0]+"/path?q=1", "test", good[1], true) {
				t.Fatal(calls)
			}
			f.empty(t, p, 1)
		})
	}
	for _, bad := range []string{"https://user@host", "https://*.example", "ftp://other"} {
		if trustedOrigin(bad) != "" {
			t.Error(bad)
		}
	}
}

func TestDocumentStartAndCallbackFailure(t *testing.T) {
	f, p := newFake(t)
	a := wry.NewWebViewAttributes(false)
	a.InitializationScripts = []wry.InitializationScript{{Script: "S"}}
	a.CustomProtocols["demo"] = func(_ wry.WebViewID, _ wry.Request[[]byte], reply *wry.RequestAsyncResponder) {
		resp := h.NewResponse([]byte("content"))
		resp.Headers.Insert(contentType, h.MustHeaderValue("text/html"))
		reply.Respond(resp)
	}
	a.PermissionHandler = func(wry.PermissionKind) wry.PermissionResponse { return wry.PermissionResponseDefault }
	a.NavigationHandler = func(string) bool { panic("failed") }
	f.create(t, p, 101, a, wry.PlatformSpecificWebViewAttributes{UseHTTPS: true})
	key := p.proxies[1].instance.key
	if p.OnGeolocationPermissionRequestNative(key) || !p.ShouldOverride(key, "outside") {
		t.Fatal("permission or navigation")
	}
	for _, start := range []bool{true, false} {
		e := requestThread()
		ref, err := p.HandleRequest(e, key, 700, start)
		if err != nil || ref == 0 || bytes.Contains(e.result.Body, []byte("<script>S</script>")) == start {
			t.Fatal(start, err, string(e.result.Body))
		}
	}
	f.empty(t, p, 1)
}

func TestRefusalLog(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	_, p := newFake(t)
	if p.IPC("expired", "https://example.org/", "sensitive", "https://example.org", true) {
		t.Fatal("accepted")
	}
	r := h.NewResponse([]byte("sensitive"))
	r.Status, _ = h.StatusCodeFromUint16(302)
	if _, ok := resourceResponse(r); ok {
		t.Fatal("redirect accepted")
	}
	log := buf.String()
	if !strings.Contains(log, `msg="wry: IPC refused`) || !strings.Contains(log, `msg="wry: refused resource response`) || strings.Contains(log, "sensitive") {
		t.Fatal(log)
	}
}

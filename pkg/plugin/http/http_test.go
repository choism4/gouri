package http_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	httpplugin "github.com/choism4/gouri/pkg/plugin/http"
)

func router(t *testing.T, p *httpplugin.Plugin, capability string) *ipc.Router {
	t.Helper()
	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	if capability != "" {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "default.json"), []byte(capability), 0o644); err != nil {
			t.Fatal(err)
		}
		pol, err := ipc.ParseTauriCapabilitiesDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		r.SetPolicy(pol)
	}
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func capability(perms string) string {
	return `{"identifier":"default","windows":["main"],"permissions":[` + perms + `]}`
}

func ctx() context.Context {
	return ipc.WithOrigin(ipc.WithNativeWindowLabel(context.Background(), "main"), "gouri://localhost")
}

type clientConfig struct {
	Method          string      `json:"method"`
	URL             string      `json:"url"`
	Headers         [][2]string `json:"headers"`
	MaxRedirections *int        `json:"maxRedirections,omitempty"`
	Danger          any         `json:"danger,omitempty"`
	Proxy           any         `json:"proxy,omitempty"`
}

// fetch sends plugin:http|fetch the way the guest-js does: raw body bytes and
// the percent-encoded client-config header.
func fetch(r *ipc.Router, cfg clientConfig, body []byte) core.InvokeResponse {
	if cfg.Headers == nil {
		cfg.Headers = [][2]string{}
	}
	js, _ := json.Marshal(cfg)
	msg, _ := json.Marshal(map[string]any{
		"id":          "1",
		"cmd":         httpplugin.CmdFetch,
		"windowLabel": "main",
		"headers":     map[string]string{"client-config": url.QueryEscape(string(js))},
		"args":        map[string]string{ipc.RawBodyKey: base64.StdEncoding.EncodeToString(body)},
	})
	return r.HandleRaw(ctx(), msg)
}

func call(r *ipc.Router, cmd string, args any) core.InvokeResponse {
	raw, _ := json.Marshal(args)
	return r.Handle(ctx(), core.InvokeRequest{ID: "1", Cmd: cmd, Args: raw})
}

type sendResult struct {
	Status     int         `json:"status"`
	StatusText string      `json:"statusText"`
	Headers    [][2]string `json:"headers"`
	URL        string      `json:"url"`
	RID        uint32      `json:"rid"`
}

func doFetch(t *testing.T, r *ipc.Router, cfg clientConfig, body []byte) (sendResult, string, error) {
	t.Helper()
	resp := fetch(r, cfg, body)
	if !resp.OK {
		return sendResult{}, "", fmt.Errorf("%s", resp.Error)
	}
	rid := resp.Data
	send := call(r, httpplugin.CmdFetchSend, map[string]any{"rid": rid})
	if !send.OK {
		return sendResult{}, "", fmt.Errorf("%s", send.Error)
	}
	b, _ := json.Marshal(send.Data)
	var res sendResult
	_ = json.Unmarshal(b, &res)
	var out []byte
	for i := 0; i < 1000; i++ {
		rd := call(r, httpplugin.CmdFetchReadBody, map[string]any{"rid": res.RID})
		if !rd.OK {
			if strings.Contains(rd.Error, "invalid") && i == 0 {
				return res, "", nil // body-less response
			}
			return res, string(out), fmt.Errorf("read: %s", rd.Error)
		}
		chunk, _ := base64.StdEncoding.DecodeString(rd.Data.(map[string]string)[ipc.BinaryResponseKey])
		if len(chunk) == 1 && chunk[0] == 1 {
			return res, string(out), nil
		}
		if chunk[len(chunk)-1] != 0 {
			t.Fatalf("chunk without the trailing 0 marker: %v", chunk)
		}
		out = append(out, chunk[:len(chunk)-1]...)
	}
	t.Fatal("body never ended")
	return res, "", nil
}

func header(res sendResult, name string) string {
	for _, kv := range res.Headers {
		if kv[0] == name {
			return kv[1]
		}
	}
	return ""
}

func TestFetchRoundTripWithCapabilityScope(t *testing.T) {
	var got *nethttp.Request
	var gotBody []byte
	srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, req *nethttp.Request) {
		got = req.Clone(context.Background())
		gotBody, _ = io.ReadAll(req.Body)
		w.Header().Set("X-Reply", "yes")
		w.Header().Add("Set-Cookie", "a=1")
		w.Header().Add("Set-Cookie", "b=2")
		w.WriteHeader(201)
		_, _ = io.WriteString(w, strings.Repeat("x", 200000))
	}))
	defer srv.Close()

	r := router(t, httpplugin.New(), capability(`{"identifier":"http:default","allow":[{"url":"`+srv.URL+`/api/*"}]}`))
	res, body, err := doFetch(t, r, clientConfig{
		Method: "POST",
		URL:    srv.URL + "/api/items",
		Headers: [][2]string{
			{"content-type", "application/json"},
			{"cookie", "secret=1"},             // forbidden header, dropped
			{"origin", "https://evil.example"}, // forbidden header, replaced
			{"x-latin1", "café"},
		},
	}, []byte(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 201 || res.StatusText != "Created" || res.URL != srv.URL+"/api/items" {
		t.Fatalf("send result = %+v", res)
	}
	if header(res, "x-reply") != "yes" || len(body) != 200000 {
		t.Fatalf("headers %v, body length %d", res.Headers, len(body))
	}
	cookies := 0
	for _, kv := range res.Headers {
		if kv[0] == "set-cookie" {
			cookies++
		}
	}
	if cookies != 2 {
		t.Fatalf("set-cookie headers = %d, want 2 (upstream exposes them)", cookies)
	}
	if got.Method != "POST" || string(gotBody) != `{"a":1}` || got.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("server saw %s %q %v", got.Method, gotBody, got.Header)
	}
	if got.Header.Get("Cookie") != "" {
		t.Fatal("forbidden Cookie header was sent")
	}
	if got.Header.Get("Origin") != "gouri://localhost" {
		t.Fatalf("Origin = %q, want the webview origin", got.Header.Get("Origin"))
	}
	if got.Header.Get("User-Agent") != httpplugin.UserAgent {
		t.Fatalf("User-Agent = %q", got.Header.Get("User-Agent"))
	}
	if v := got.Header.Get("X-Latin1"); v != "caf\xe9" {
		t.Fatalf("ByteString header sent as %q, want raw byte 0xE9", v)
	}

	// Outside the allowed path, and a deny entry, are refused before any request.
	for _, u := range []string{srv.URL + "/other", srv.URL + "/api/../other", strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/api/x"} {
		got = nil
		if _, _, err := doFetch(t, r, clientConfig{Method: "GET", URL: u}, nil); err == nil || !strings.Contains(err.Error(), "url not allowed on the configured scope") {
			t.Errorf("fetch(%s) err = %v, want url not allowed", u, err)
		}
		if got != nil {
			t.Errorf("fetch(%s) reached the server", u)
		}
	}
	rd := router(t, httpplugin.New(), capability(`{"identifier":"http:default","allow":[{"url":"`+srv.URL+`/*"}],"deny":[{"url":"`+srv.URL+`/private/*"}]}`))
	if _, _, err := doFetch(t, rd, clientConfig{Method: "GET", URL: srv.URL + "/private/key"}, nil); err == nil {
		t.Error("deny entry did not win over allow")
	}
	if _, _, err := doFetch(t, rd, clientConfig{Method: "GET", URL: srv.URL + "/public"}, nil); err != nil {
		t.Errorf("allowed fetch failed: %v", err)
	}
	// http:default without any URL scope allows nothing, like upstream.
	rn := router(t, httpplugin.New(), capability(`"http:default"`))
	if _, _, err := doFetch(t, rn, clientConfig{Method: "GET", URL: srv.URL + "/api/x"}, nil); err == nil {
		t.Error("fetch allowed without a URL scope")
	}
	// http:deny-fetch denies the command itself.
	rdeny := router(t, httpplugin.New(), capability(`{"identifier":"http:default","allow":[{"url":"`+srv.URL+`/*"}]}, "http:deny-fetch"`))
	if resp := fetch(rdeny, clientConfig{Method: "GET", URL: srv.URL + "/"}, nil); resp.OK {
		t.Error("http:deny-fetch did not deny fetch")
	}
}

func TestFetchWithoutCapabilitiesUsesConfiguredScope(t *testing.T) {
	srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) { _, _ = io.WriteString(w, "ok") }))
	defer srv.Close()
	if _, _, err := doFetch(t, router(t, httpplugin.New(), ""), clientConfig{Method: "GET", URL: srv.URL + "/"}, nil); err == nil {
		t.Fatal("fetch allowed with no capability and no configured scope")
	}
	r := router(t, httpplugin.New(httpplugin.WithScope([]string{srv.URL + "/*"}, nil)), "")
	if _, body, err := doFetch(t, r, clientConfig{Method: "GET", URL: srv.URL + "/"}, nil); err != nil || body != "ok" {
		t.Fatalf("configured scope: body %q err %v", body, err)
	}
}

func TestFetchRedirectsFollowUpstreamRules(t *testing.T) {
	var srvURL string
	mux := nethttp.NewServeMux()
	mux.HandleFunc("/redirect-external", func(w nethttp.ResponseWriter, req *nethttp.Request) {
		nethttp.Redirect(w, req, strings.Replace(srvURL, "127.0.0.1", "localhost", 1)+"/secret", 302)
	})
	mux.HandleFunc("/redirect/", func(w nethttp.ResponseWriter, req *nethttp.Request) {
		var n int
		fmt.Sscanf(strings.TrimPrefix(req.URL.Path, "/redirect/"), "%d", &n)
		if n == 0 {
			nethttp.Redirect(w, req, "/target", 302)
			return
		}
		nethttp.Redirect(w, req, fmt.Sprintf("/redirect/%d", n-1), 302)
	})
	mux.HandleFunc("/", func(w nethttp.ResponseWriter, _ *nethttp.Request) { _, _ = io.WriteString(w, "secret") })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL
	scopeCap := capability(`{"identifier":"http:default","allow":[{"url":"` + srv.URL + `/*"}]}`)

	// scopeRedirects off (default): only the requested URL is checked.
	if _, body, err := doFetch(t, router(t, httpplugin.New(), scopeCap), clientConfig{Method: "GET", URL: srv.URL + "/redirect-external"}, nil); err != nil || body != "secret" {
		t.Fatalf("redirect without scopeRedirects: %q %v", body, err)
	}
	scoped := router(t, httpplugin.New(httpplugin.WithScopeRedirects(true)), scopeCap)
	_, _, err := doFetch(t, scoped, clientConfig{Method: "GET", URL: srv.URL + "/redirect-external"}, nil)
	if err == nil || !strings.Contains(err.Error(), "url not allowed on the configured scope: http://localhost:") {
		t.Fatalf("redirect outside the scope: err = %v", err)
	}
	if res, _, err := doFetch(t, scoped, clientConfig{Method: "GET", URL: srv.URL + "/redirect/2"}, nil); err != nil || !strings.HasSuffix(res.URL, "/target") {
		t.Fatalf("redirect inside the scope: %+v %v", res, err)
	}
	two := 2
	if _, _, err := doFetch(t, scoped, clientConfig{Method: "GET", URL: srv.URL + "/redirect/5", MaxRedirections: &two}, nil); err == nil || !strings.Contains(err.Error(), "too many redirects") {
		t.Fatalf("maxRedirections 2: err = %v", err)
	}
	zero := 0
	if res, _, err := doFetch(t, scoped, clientConfig{Method: "GET", URL: srv.URL + "/redirect/0", MaxRedirections: &zero}, nil); err != nil || res.Status != 302 {
		t.Fatalf("maxRedirections 0: %+v %v", res, err)
	}
}

func TestFetchDataURLSchemesAndDangerousSettings(t *testing.T) {
	r := router(t, httpplugin.New(), capability(`"http:default"`))
	res, body, err := doFetch(t, r, clientConfig{Method: "GET", URL: "data:text/plain;base64,aGVsbG8="}, nil)
	if err != nil || body != "hello" || res.Status != 200 || header(res, "content-type") != "text/plain" {
		t.Fatalf("data URL: %+v %q %v", res, body, err)
	}
	if _, _, err := doFetch(t, r, clientConfig{Method: "GET", URL: "file:///etc/passwd"}, nil); err == nil || !strings.Contains(err.Error(), "scheme file not supported") {
		t.Fatalf("file URL: %v", err)
	}
	srv := httptest.NewServer(nethttp.HandlerFunc(func(nethttp.ResponseWriter, *nethttp.Request) {}))
	defer srv.Close()
	rs := router(t, httpplugin.New(), capability(`{"identifier":"http:default","allow":["`+srv.URL+`"]}`))
	if _, _, err := doFetch(t, rs, clientConfig{Method: "GET", URL: srv.URL, Danger: map[string]bool{"acceptInvalidCerts": true}}, nil); err == nil || !strings.Contains(err.Error(), "dangerous settings used but are not enabled") {
		t.Fatalf("danger without the option: %v", err)
	}
	// HEAD and 204 responses have no body resource.
	res, _, err = doFetch(t, rs, clientConfig{Method: "HEAD", URL: srv.URL}, nil)
	if err != nil || res.Status != 200 {
		t.Fatalf("HEAD: %+v %v", res, err)
	}
	if rd := call(rs, httpplugin.CmdFetchReadBody, map[string]any{"rid": res.RID}); rd.OK {
		t.Fatal("HEAD response kept a body resource")
	}
}

func TestFetchCancel(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, req *nethttp.Request) {
		w.WriteHeader(200)
		w.(nethttp.Flusher).Flush()
		select {
		case <-release:
		case <-req.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	r := router(t, httpplugin.New(), capability(`{"identifier":"http:default","allow":["`+srv.URL+`/*"]}, "core:default"`))

	// Cancel before send.
	resp := fetch(r, clientConfig{Method: "GET", URL: srv.URL + "/a"}, nil)
	if !resp.OK {
		t.Fatal(resp.Error)
	}
	if c := call(r, httpplugin.CmdFetchCancel, map[string]any{"rid": resp.Data}); !c.OK {
		t.Fatal(c.Error)
	}
	if s := call(r, httpplugin.CmdFetchSend, map[string]any{"rid": resp.Data}); s.OK {
		t.Fatal("send after cancel succeeded")
	}

	// Cancel the body while a read is blocked.
	resp = fetch(r, clientConfig{Method: "GET", URL: srv.URL + "/b"}, nil)
	send := call(r, httpplugin.CmdFetchSend, map[string]any{"rid": resp.Data})
	if !send.OK {
		t.Fatal(send.Error)
	}
	done := make(chan core.InvokeResponse)
	go func() { done <- call(r, httpplugin.CmdFetchReadBody, map[string]any{"rid": resp.Data}) }()
	if c := call(r, httpplugin.CmdFetchCancelBody, map[string]any{"rid": resp.Data}); !c.OK {
		t.Fatal(c.Error)
	}
	if rd := <-done; rd.OK {
		t.Fatalf("blocked read returned data after cancel: %+v", rd)
	}
}

// Every IPv4 and IPv6 spelling of a denied host is refused before any
// request, and redirect hops are checked and requested at the same
// canonical URL.
func TestFetchIPLiteralFormsCannotBypassDeny(t *testing.T) {
	hits := 0
	var paths []string
	var srvURL string
	mux := nethttp.NewServeMux()
	mux.HandleFunc("/to-hex", func(w nethttp.ResponseWriter, req *nethttp.Request) {
		hits++
		port := srvURL[strings.LastIndex(srvURL, ":")+1:]
		nethttp.Redirect(w, req, "http://0x7f.1:"+port+"/secret", 302)
	})
	mux.HandleFunc("/to-dots", func(w nethttp.ResponseWriter, req *nethttp.Request) {
		w.Header().Set("Location", "/open/%2e%2e/secret")
		w.WriteHeader(302)
	})
	mux.HandleFunc("/", func(w nethttp.ResponseWriter, req *nethttp.Request) {
		hits++
		paths = append(paths, req.URL.EscapedPath())
		_, _ = io.WriteString(w, "secret")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]

	deny := capability(`{"identifier":"http:default","allow":[{"url":"http://*:*"}],"deny":[{"url":"http://127.0.0.1:*"},{"url":"http://[\\:\\:1]:*"}]}`)
	r := router(t, httpplugin.New(), deny)
	for _, host := range []string{"127.0.0.1", "0x7f.1", "127.1", "2130706433", "0x7f000001", "0177.0.0.1", "127.0.0.1.",
		"[0:0:0:0:0:0:0:1]", "[0000::0001]", "[::0:1]"} {
		resp := fetch(r, clientConfig{Method: "GET", URL: "http://" + host + ":" + port + "/"}, nil)
		if resp.OK || !strings.Contains(resp.Error, "url not allowed on the configured scope") {
			t.Errorf("host %s: %+v", host, resp)
		}
	}
	if hits != 0 {
		t.Fatalf("a denied host reached the server %d times", hits)
	}

	// The first hop is allowed (localhost); the redirect to 0x7f.1 is the
	// denied 127.0.0.1.
	scoped := router(t, httpplugin.New(httpplugin.WithScopeRedirects(true)),
		capability(`{"identifier":"http:default","allow":[{"url":"http://*:*"}],"deny":[{"url":"http://127.0.0.1:*"}]}`))
	_, _, err := doFetch(t, scoped, clientConfig{Method: "GET", URL: "http://localhost:" + port + "/to-hex"}, nil)
	if err == nil || !strings.Contains(err.Error(), "url not allowed on the configured scope: http://127.0.0.1:"+port+"/secret") {
		t.Fatalf("redirect to 0x7f.1: err = %v", err)
	}
	if hits != 1 {
		t.Fatalf("server hits = %d, want only the first hop", hits)
	}

	// The hop the scope approved is the one requested: %2e%2e is resolved.
	open := router(t, httpplugin.New(httpplugin.WithScopeRedirects(true)),
		capability(`{"identifier":"http:default","allow":[{"url":"`+srv.URL+`/*"}]}`))
	if _, body, err := doFetch(t, open, clientConfig{Method: "GET", URL: srv.URL + "/to-dots"}, nil); err != nil || body != "secret" {
		t.Fatalf("redirect with dot segments: %q %v", body, err)
	}
	if len(paths) != 1 || paths[0] != "/secret" {
		t.Fatalf("server saw %v, want the canonical /secret", paths)
	}
}

// Resource ids belong to the webview that created them, like upstream's
// per-webview ResourceTable: another window cannot send or read them, and a
// navigation of the owner drops them.
func TestFetchRIDsArePerWebview(t *testing.T) {
	srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) {
		_, _ = io.WriteString(w, "private")
	}))
	defer srv.Close()
	p := httpplugin.New(httpplugin.WithScope([]string{srv.URL + "/*"}, nil))
	r := router(t, p, "")
	in := func(label, cmd string, args any) core.InvokeResponse {
		raw, _ := json.Marshal(args)
		c := ipc.WithOrigin(ipc.WithNativeWindowLabel(context.Background(), label), "gouri://localhost")
		return r.Handle(c, core.InvokeRequest{ID: "1", Cmd: cmd, Args: raw})
	}

	resp := fetch(r, clientConfig{Method: "GET", URL: srv.URL + "/"}, nil) // window "main"
	if !resp.OK {
		t.Fatal(resp.Error)
	}
	rid := resp.Data
	if got := in("other", httpplugin.CmdFetchSend, map[string]any{"rid": rid}); got.OK || !strings.Contains(got.Error, "resource id") {
		t.Fatalf("window other sent main's request: %+v", got)
	}
	send := in("main", httpplugin.CmdFetchSend, map[string]any{"rid": rid})
	if !send.OK {
		t.Fatal(send.Error)
	}
	if got := in("other", httpplugin.CmdFetchReadBody, map[string]any{"rid": rid}); got.OK {
		t.Fatalf("window other read main's response: %+v", got)
	}

	p.HandlePageLoad(core.PageLoadEvent{WindowLabel: "main", Event: core.PageLoadFinished})
	if got := in("main", httpplugin.CmdFetchReadBody, map[string]any{"rid": rid}); !got.OK {
		t.Fatalf("a finished load dropped the response: %s", got.Error)
	}
	p.HandlePageLoad(core.PageLoadEvent{WindowLabel: "main", Event: core.PageLoadStarted})
	if got := in("main", httpplugin.CmdFetchReadBody, map[string]any{"rid": rid}); got.OK || !strings.Contains(got.Error, "resource id") {
		t.Fatalf("rid survived navigation: %+v", got)
	}
}

// Another port of the same host is another origin, which net/http does not see as one.
func TestFetchRedirectKeepsSecretsAtTheirOrigin(t *testing.T) {
	var got []nethttp.Header
	note := func(w nethttp.ResponseWriter, r *nethttp.Request) { got = append(got, r.Header.Clone()) }
	other := httptest.NewServer(nethttp.HandlerFunc(note))
	defer other.Close()
	first := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		switch r.URL.Path {
		case "/same":
			nethttp.Redirect(w, r, "/end", nethttp.StatusFound)
		case "/other":
			nethttp.Redirect(w, r, other.URL, nethttp.StatusFound)
		default:
			note(w, r)
		}
	}))
	defer first.Close()
	r := router(t, httpplugin.New(), capability(`{"identifier": "http:default", "allow": [{"url": "http://127.0.0.1:*/*"}]}`))
	for _, path := range []string{"/same", "/other"} {
		if _, _, err := doFetch(t, r, clientConfig{Method: "GET", URL: first.URL + path, Headers: [][2]string{{"Authorization", "secret"}, {"X-Other", "1"}}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 2 {
		t.Fatalf("%d requests", len(got))
	}
	for i, want := range []string{"secret", ""} {
		if h := got[i]; h.Get("Authorization") != want || h.Get("X-Other") != "1" {
			t.Errorf("redirect %d has %v", i, h)
		}
	}
}

// The page and the log of the application get these texts. A password in an address stays out of them.
func TestErrorsHideThePasswordOfAnAddress(t *testing.T) {
	r := router(t, httpplugin.New(), capability(`{"identifier": "http:default", "allow": [{"url": "http://127.0.0.1:*/*"}]}`))
	for _, address := range []string{"http://user:hunter2@127.0.0.1:1/x", "http://user:hunter2@example.com/x", "http://user:hunter2/@127.0.0.1:1/x", "//user:hunter2@127.0.0.1/x"} {
		_, _, err := doFetch(t, r, clientConfig{Method: "GET", URL: address}, nil)
		if err == nil || strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "user") {
			t.Errorf("%s: %v", address, err)
		}
	}
}

// An error text goes to the page and into logs, so it has no password of an address.
func TestNoPasswordInErrors(t *testing.T) {
	r := router(t, httpplugin.New(), "")
	for _, address := range []string{"http://user:hidden@/x", "http://user:hidden@a:port/", "http://user:hidden@a b/", "http://user:hidden@[::1/", "http://user:hid%zzden@a/", "http://user:hidden@a/\t", "//user:hidden@a/", "http://user:hidden@a%20b/"} {
		_, _, err := doFetch(t, r, clientConfig{Method: "GET", URL: address}, nil)
		if err == nil || strings.Contains(err.Error(), "hid") || strings.Contains(err.Error(), "den@") {
			t.Errorf("%q: %v", address, err)
		}
	}
	scoped := router(t, httpplugin.New(), capability(`{"identifier": "http:default", "allow": [{"url": "http://127.0.0.1:*/*"}]}`))
	for _, proxy := range []string{"http://user:hid%zzden@proxy:80", "http://user:hidden@"} {
		_, _, err := doFetch(t, scoped, clientConfig{Method: "GET", URL: "http://127.0.0.1:1/", Proxy: &httpplugin.Proxy{All: &httpplugin.ProxyEntry{URL: proxy}}}, nil)
		if err == nil || !strings.Contains(err.Error(), "proxy") || strings.Contains(err.Error(), "hid") || strings.Contains(err.Error(), "den@") {
			t.Errorf("proxy %q: %v", proxy, err)
		}
	}
}

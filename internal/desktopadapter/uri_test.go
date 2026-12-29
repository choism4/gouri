package desktopadapter

import (
	"bytes"
	"context"
	stdhttp "net/http"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
)

func TestURIHandlersAndAssets(t *testing.T) {
	guitest.Headless(t, "translate in-memory webview requests")
	const uri = "notes://localhost/a%20b?x=1&x=2"
	req, err := http.BuildRequest(http.NewRequestBuilder().Method("POST").URI(uri).Header("X-Entry", "one").Header("x-entry", "two"), []byte{0, 255})
	if err != nil {
		t.Fatal(err)
	}
	response := http.NewResponse([]byte("before"))
	data := []byte{1, 0, 255}
	WebResourceRequest(func(r URIRequest, out *URIResponse) {
		if r.Method != "POST" || r.URI != uri || r.Path() != "/a%20b" || r.Version != "HTTP/1.1" || !slices.Equal(r.Headers.Values("x-entry"), []string{"one", "two"}) || !bytes.Equal(r.Body, req.Body) {
			t.Errorf("request %#v", r)
		}
		r.Body[0] = 99
		r.Headers.Del("X-Entry")
		if out.Status != 200 || string(out.Body) != "before" {
			t.Errorf("original response %#v", out)
		}
		out.Status = 206
		out.Headers.Add("X-Tag", "1")
		out.Headers.Add("x-tag", "2")
		out.Body = data
	})(req, &response)
	data[0] = 4
	if req.Body[0] != 0 || len(req.Headers.GetAllStr("x-entry")) != 2 {
		t.Fatal("mutation escaped request callback")
	}
	values := response.Headers.GetAllStr("x-tag")
	if response.Status.Uint16() != 206 || !bytes.Equal(response.Body, []byte{1, 0, 255}) || len(values) != 2 || values[0].RawString() != "1" || values[1].RawString() != "2" {
		t.Errorf("response %#v", response)
	}
	for _, bad := range []URIResponse{{Status: 70000}, {Version: "invalid"}, {Headers: stdhttp.Header{"X-Tag": {"bad\nvalue"}}}} {
		if out, err := NativeURIResponse(bad); err == nil || out.Status.Uint16() != 500 {
			t.Errorf("invalid response %#v: %v", out, err)
		}
	}
	WebResourceRequest(func(URIRequest, *URIResponse) { panic("callback") })(req, &response)
	if response.Status.Uint16() != 500 || len(response.Body) != 0 {
		t.Fatalf("panic returned original response: %#v", response)
	}
}

func TestNativeURIRegistration(t *testing.T) {
	guitest.Headless(t, "register custom schemes on a recording builder")
	fn := func(tauri.URISchemeContext, http.Request[[]byte], tauri.URISchemeResponder) {}
	for _, name := range []string{"note-data", "ipc", "tauri", "http", "private", "old", "bad%"} {
		s := Schemes{URISchemes: map[string]tauri.AsyncProtocol{name: fn}, Async: map[string]AsyncSchemeHandler{"old": func(context.Context, string, string, map[string]string, []byte, func(int, map[string]string, []byte)) {
		}}}
		ctx := &tauri.Context{Pattern: tauri.Pattern{Schema: "private"}}
		_, err := s.Connect(tauri.NewBuilder(&runtimetest.Fake{}), ctx, Application{UseTauriOrigin: true})
		if (name == "note-data") != (err == nil) {
			t.Errorf("scheme %q: %v", name, err)
		}
	}
}

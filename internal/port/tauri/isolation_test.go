package tauri

import (
	"bytes"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/html2"
)

func TestEmbeddedIsolationFrame(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	html := []byte(`<script nonce="__TAURI_SCRIPT_NONCE__">` + html2.IsolationJSCodegenTemplate + `</script><script>window.__TAURI_ISOLATION_HOOK__ = d=>d</script>`)
	pat, err := NewEmbeddedIsolationPattern(html, []string{"'sha256-example'"}, []string{"'sha256-style'"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &Context{Pattern: pat, Assets: tauriutils.NewEmbeddedAssets(map[string][]byte{"/index.html": []byte("<html>outside</html>")}, nil, nil)}
	ctx.Config.App.Security.Csp = &tauriutils.Csp{IsPolicy: true, Policy: "default-src 'self'"}
	ctx.Config.App.Security.Headers = &tauriutils.HeaderConfig{PermissionsPolicy: &tauriutils.HeaderSource{Inline: "camera=()"}}
	a, err := fakeBuilder().Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	dir := t.TempDir()
	p, err := rt.NewPendingWebview(rt.WebviewAttributes{URL: tauriutils.DefaultWebviewUrl(), DataDirectory: &dir}, "main")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := a.manager().PrepareWebview(a, p, "main"); err != nil {
		t.Fatal(err)
	}
	get := func(scheme string) http.Response[[]byte] {
		t.Helper()
		req := http.NewRequest([]byte{})
		req.URI, err = http.ParseURI(scheme + "://localhost/")
		if err != nil {
			t.Fatal(err)
		}
		handler := p.UriSchemeProtocols[scheme]
		if handler == nil {
			t.Fatal("missing protocol")
		}
		out := make(chan http.Response[[]byte], 1)
		handler("main", req, func(r http.Response[[]byte]) { out <- r })
		r := <-out
		if r.Status.Uint16() != 200 {
			t.Fatal(r.Status)
		}
		return r
	}
	outer := get("tauri")
	outerPolicy, ok := outer.Headers.GetStr("content-security-policy")
	if !ok || !strings.Contains(string(outerPolicy.Bytes()), pat.Schema) || bytes.Contains(outer.Body, []byte("__TAURI_ISOLATION_HOOK__")) {
		t.Fatal("app and iframe must have separate documents")
	}
	frame := get(pat.Schema)
	for _, marker := range []string{"__TEMPLATE_", "__RAW_process_ipc_message_fn__", "__TAURI_SCRIPT_NONCE__"} {
		if bytes.Contains(frame.Body, []byte(marker)) {
			t.Errorf("unresolved %s", marker)
		}
	}
	if !bytes.Contains(frame.Body, []byte("__TAURI_ISOLATION_HOOK__")) {
		t.Fatal("lost isolation hook")
	}
	policy, ok := frame.Headers.GetStr("content-security-policy")
	if !ok {
		t.Fatal("missing isolation CSP")
	}
	for _, expected := range []string{"default-src 'none'", "frame-src ", "'nonce-", "'sha256-example'", "'sha256-style'"} {
		if !strings.Contains(string(policy.Bytes()), expected) {
			t.Errorf("missing %s in isolation CSP", expected)
		}
	}
	if v, ok := frame.Headers.GetStr("permissions-policy"); !ok || string(v.Bytes()) != "camera=()" {
		t.Fatal("expected configured headers on the isolation frame")
	}
}

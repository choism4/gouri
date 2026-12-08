package linux

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type loopbackFixture struct {
	m    *mediaLoopback
	base string
	root string
}

func newLoopbackFixture(t *testing.T) loopbackFixture {
	t.Helper()
	tmp := t.TempDir()
	root := filepath.Join(tmp, "media")
	outside := filepath.Join(tmp, "outside")
	for _, d := range []string{root, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, body string) {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "clip.mp4"), "0123456789")
	write(filepath.Join(root, "notes.txt"), "secret notes")
	write(filepath.Join(root, "my song.mp3"), "ID3data")
	write(filepath.Join(outside, "leak.mp4"), "outside")
	if err := os.Symlink(filepath.Join(outside, "leak.mp4"), filepath.Join(root, "link.mp4")); err != nil {
		t.Fatal(err)
	}
	h := &assetProviderSchemeHandler{localRoots: makeLocalFileRoots([]string{root})}
	m := newMediaLoopback(nil, func() *assetProviderSchemeHandler { return h })
	base, err := m.ensureStarted()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return loopbackFixture{m: m, base: base, root: root}
}

type loopbackReq struct {
	method, url string
	headers     map[string]string
}

func (f loopbackFixture) do(t *testing.T, r loopbackReq) (int, http.Header, string) {
	t.Helper()
	method := r.method
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequest(method, r.url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range r.headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(body)
}

func (f loopbackFixture) fileURL(name string) string {
	return f.base + strings.TrimPrefix(filepath.ToSlash(filepath.Join(f.root, name)), "/")
}

var fromApp = map[string]string{"Referer": "gouri://localhost/index.html"}

func TestMediaLoopbackServesMediaWithRange(t *testing.T) {
	f := newLoopbackFixture(t)
	if !strings.HasPrefix(f.base, "http://127.0.0.1:") {
		t.Fatalf("base %q is not a 127.0.0.1 URL", f.base)
	}
	code, hdr, body := f.do(t, loopbackReq{url: f.fileURL("clip.mp4"), headers: fromApp})
	if code != 200 || body != "0123456789" || hdr.Get("Content-Type") != "video/mp4" {
		t.Fatalf("GET = %d %q %q", code, hdr.Get("Content-Type"), body)
	}
	if hdr.Get("Access-Control-Allow-Origin") != appSchemeOrigin {
		t.Fatalf("ACAO = %q", hdr.Get("Access-Control-Allow-Origin"))
	}
	code, hdr, body = f.do(t, loopbackReq{url: f.fileURL("clip.mp4"), headers: map[string]string{"Referer": "gouri://localhost/", "Range": "bytes=2-5"}})
	if code != http.StatusPartialContent || body != "2345" || hdr.Get("Content-Range") != "bytes 2-5/10" {
		t.Fatalf("Range = %d %q %q", code, hdr.Get("Content-Range"), body)
	}
	code, _, _ = f.do(t, loopbackReq{url: f.fileURL("clip.mp4"), headers: map[string]string{"Origin": appSchemeOrigin, "Range": "bytes=50-60"}})
	if code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("unsatisfiable Range = %d", code)
	}
	code, hdr, body = f.do(t, loopbackReq{method: http.MethodHead, url: f.fileURL("clip.mp4"), headers: fromApp})
	if code != 200 || body != "" || hdr.Get("Content-Length") != "10" {
		t.Fatalf("HEAD = %d len=%q body=%q", code, hdr.Get("Content-Length"), body)
	}
	// WebKitGTK's media loader sends neither Origin nor Referer; the token
	// alone authorizes it.
	code, _, body = f.do(t, loopbackReq{url: f.fileURL("clip.mp4")})
	if code != 200 || body != "0123456789" {
		t.Fatalf("GET without Origin/Referer = %d %q", code, body)
	}
	// Percent-encoded names, as convertFileSrc produces them.
	code, _, body = f.do(t, loopbackReq{url: f.base + strings.TrimPrefix(filepath.ToSlash(f.root), "/") + "/my%20song.mp3", headers: fromApp})
	if code != 200 || body != "ID3data" {
		t.Fatalf("encoded name = %d %q", code, body)
	}
}

func TestMediaLoopbackRejects(t *testing.T) {
	f := newLoopbackFixture(t)
	noToken := strings.Replace(f.fileURL("clip.mp4"), f.m.token, strings.Repeat("0", len(f.m.token)), 1)
	host := strings.TrimSuffix(strings.TrimPrefix(f.base, "http://"), "/"+f.m.token+"/")
	cases := []struct {
		name string
		req  loopbackReq
		want int
	}{
		{"wrong token", loopbackReq{url: noToken, headers: fromApp}, 404},
		{"missing token", loopbackReq{url: "http://" + host + "/clip.mp4", headers: fromApp}, 404},
		{"foreign origin", loopbackReq{url: f.fileURL("clip.mp4"), headers: map[string]string{"Origin": "https://example.com"}}, 403},
		{"foreign referer", loopbackReq{url: f.fileURL("clip.mp4"), headers: map[string]string{"Referer": "https://example.com/page"}}, 403},
		{"app origin, foreign referer", loopbackReq{url: f.fileURL("clip.mp4"), headers: map[string]string{"Origin": appSchemeOrigin, "Referer": "http://evil.test/"}}, 403},
		{"rebinding host", loopbackReq{url: f.fileURL("clip.mp4"), headers: map[string]string{"Referer": "gouri://localhost/", "Host": "evil.test:80"}}, 403},
		{"POST", loopbackReq{method: http.MethodPost, url: f.fileURL("clip.mp4"), headers: fromApp}, 405},
		{"not media", loopbackReq{url: f.fileURL("notes.txt"), headers: fromApp}, 403},
		{"symlink out of root", loopbackReq{url: f.fileURL("link.mp4"), headers: fromApp}, 403},
		{"traversal", loopbackReq{url: f.fileURL("x") + "/../../outside/leak.mp4", headers: fromApp}, 400},
		{"outside every root", loopbackReq{url: f.base + "etc/passwd.mp4", headers: fromApp}, 404},
		{"missing file", loopbackReq{url: f.fileURL("gone.mp4"), headers: fromApp}, 404},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, _, body := f.do(t, c.req)
			if code != c.want {
				t.Fatalf("status = %d, want %d (body %q)", code, c.want, body)
			}
			if strings.Contains(body, "secret") || strings.Contains(body, "outside") {
				t.Fatalf("leaked file content: %q", body)
			}
		})
	}
}

func TestMediaLoopbackStartsOnceAndOnlyOnDemand(t *testing.T) {
	m := newMediaLoopback(nil, func() *assetProviderSchemeHandler { return nil })
	if m.listener != nil {
		t.Fatal("listener opened before first use")
	}
	a, err := m.ensureStarted()
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.ensureStarted()
	if err != nil || a != b {
		t.Fatalf("second start: %q %v, want %q", b, err, a)
	}
	if len(m.token) != 64 {
		t.Fatalf("token length %d", len(m.token))
	}
	other := newMediaLoopback(nil, func() *assetProviderSchemeHandler { return nil })
	c, err := other.ensureStarted()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if c == a {
		t.Fatal("two servers share a base URL/token")
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMediaBaseScriptOnlyOnAppOrigin(t *testing.T) {
	s, err := mediaBaseScript("http://127.0.0.1:1/tok/")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s, `location.protocol !== "gouri:"`) || !strings.Contains(s, `location.host !== "localhost"`) {
		t.Fatalf("script does not gate on the app origin:\n%s", s)
	}
	if !strings.Contains(s, `"http://127.0.0.1:1/tok/"`) {
		t.Fatalf("script does not carry the base:\n%s", s)
	}
}

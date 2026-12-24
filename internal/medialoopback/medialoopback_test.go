package medialoopback

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/protocol"
)

type loopbackFixture struct {
	m    *Server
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
	m := routed(protocol.NewRouter(protocol.WithLocalFileRoot(root)), func(fn func()) { go fn() })
	base, err := m.Start()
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
	return f.base + "gouri/" + strings.TrimPrefix(filepath.ToSlash(filepath.Join(f.root, name)), "/")
}

func routed(r *protocol.Router, dispatch func(func())) *Server {
	h := func(ctx context.Context, method, uri string, headers map[string]string, body []byte, respond func(int, map[string]string, []byte)) {
		a := r.Handle(ctx, method, uri, headers, body)
		respond(a.StatusCode, a.Headers, a.Data)
	}
	return New(Options{Handler: gouriOnly(h), Files: r.LocalFile, Dispatch: dispatch})
}

// gouriOnly is a loopback handler lookup with h registered for gouri:// only.
func gouriOnly(h Handler) func(string) Handler {
	return func(scheme string) Handler {
		if scheme == "gouri" {
			return h
		}
		return nil
	}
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
	code, _, body = f.do(t, loopbackReq{url: f.base + "gouri/" + strings.TrimPrefix(filepath.ToSlash(f.root), "/") + "/my%20song.mp3", headers: fromApp})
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
		{"outside every root", loopbackReq{url: f.base + "gouri/etc/passwd.mp4", headers: fromApp}, 404},
		{"no scheme segment", loopbackReq{url: f.base + "clip.mp4", headers: fromApp}, 404},
		{"scheme not fronted", loopbackReq{url: f.base + "file/" + strings.TrimPrefix(filepath.ToSlash(filepath.Join(f.root, "clip.mp4")), "/"), headers: fromApp}, 404},
		{"scheme without a handler", loopbackReq{url: f.base + "asset/" + url.PathEscape(filepath.Join(f.root, "clip.mp4")), headers: fromApp}, 404},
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
	m := New(Options{Handler: gouriOnly(nil), Dispatch: func(fn func()) { go fn() }})
	if m.server != nil {
		t.Fatal("listener opened before first use")
	}
	a, err := m.Start()
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Start()
	if err != nil || a != b {
		t.Fatalf("second start: %q %v, want %q", b, err, a)
	}
	if len(m.token) != 64 {
		t.Fatalf("token length %d", len(m.token))
	}
	other := New(Options{Handler: gouriOnly(nil), Dispatch: func(fn func()) { go fn() }})
	c, err := other.Start()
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

// The loopback answers through whatever gouri:// handler is registered, with
// the request's URL (path and query) and Range, and passes on only media.
func TestMediaLoopbackProxiesRegisteredHandler(t *testing.T) {
	type seen struct{ url, rng string }
	got := make(chan seen, 4)
	h := Handler(func(_ context.Context, _, uri string, headers map[string]string, _ []byte, respond func(int, map[string]string, []byte)) {
		got <- seen{uri, headers["Range"]}
		switch {
		case strings.Contains(uri, "/asset/clip.wav"):
			respond(206, map[string]string{"Content-Type": "audio/wav", "Content-Range": "bytes 0-3/100", "Set-Cookie": "x=1"}, []byte("RIFF"))
		case strings.Contains(uri, "/page.html"):
			respond(200, map[string]string{"Content-Type": "text/html"}, []byte("<secret>"))
		case strings.Contains(uri, "/fail"):
			panic("boom")
		default:
			respond(404, map[string]string{"Content-Type": "text/plain"}, []byte("secret 404 body"))
		}
	})
	m := New(Options{Handler: gouriOnly(h), Dispatch: func(fn func()) { go fn() }})
	base, err := m.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	f := loopbackFixture{m: m, base: base}

	code, hdr, body := f.do(t, loopbackReq{url: base + "gouri/asset/clip.wav?v=2", headers: map[string]string{"Range": "bytes=0-3"}})
	if code != 206 || body != "RIFF" || hdr.Get("Content-Range") != "bytes 0-3/100" || hdr.Get("Set-Cookie") != "" {
		t.Fatalf("media = %d %q %v", code, body, hdr)
	}
	if s := <-got; s.url != "gouri://localhost/asset/clip.wav?v=2" || s.rng != "bytes=0-3" {
		t.Fatalf("handler saw %+v", s)
	}
	for _, c := range []struct {
		path string
		want int
	}{{"page.html", 403}, {"missing.wav", 404}, {"fail", 502}} {
		code, _, body := f.do(t, loopbackReq{url: base + "gouri/" + c.path})
		<-got
		if code != c.want || strings.Contains(body, "secret") {
			t.Fatalf("%s = %d %q, want %d without the handler body", c.path, code, body, c.want)
		}
	}
}

func TestMediaBaseScriptOnlyOnAppOrigin(t *testing.T) {
	s := mediaBaseScript("http://127.0.0.1:1/tok/")
	if !strings.Contains(s, `location.protocol !== "gouri:"`) || !strings.Contains(s, `location.host !== "localhost"`) {
		t.Fatalf("script does not gate on the app origin:\n%s", s)
	}
	if !strings.Contains(s, `["gouri", "asset"]`) {
		t.Fatalf("script does not rewrite both gouri:// and asset:// media:\n%s", s)
	}
	if !strings.Contains(s, `"http://127.0.0.1:1/tok/"`) {
		t.Fatalf("script does not carry the base:\n%s", s)
	}
}

// A full-file request (no Range, as GStreamer's first request is) for a big
// local file must stream: bounded memory, and never on the GTK main thread
// (dispatch is not called for the built-in handler).
func TestMediaLoopbackStreamsLargeFilesOffMainThread(t *testing.T) {
	root := t.TempDir()
	const size = 512 << 20
	f, err := os.Create(filepath.Join(root, "big.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	f.Close()
	var dispatched atomic.Int32
	m := routed(protocol.NewRouter(protocol.WithLocalFileRoot(root)), func(fn func()) { dispatched.Add(1); go fn() })
	base, err := m.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	resp, err := http.Get(base + "gouri/" + strings.TrimPrefix(filepath.ToSlash(filepath.Join(root, "big.mp4")), "/"))
	if err != nil {
		t.Fatal(err)
	}
	n, err := io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if err != nil || n != size || resp.StatusCode != 200 {
		t.Fatalf("GET = %d, %d bytes, err %v", resp.StatusCode, n, err)
	}
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 64<<20 {
		t.Fatalf("serving a %d MiB file allocated %d MiB; it must stream", size>>20, grew>>20)
	}
	if d := dispatched.Load(); d != 0 {
		t.Fatalf("built-in handler request was dispatched to the main thread %d times", d)
	}
}

func TestCSPAllowMediaOrigin(t *testing.T) {
	const o = "http://127.0.0.1:4000"
	cases := []struct{ in, want string }{
		{"", ""},
		{"default-src 'self' gouri: blob: data: 'unsafe-inline'; media-src 'self' gouri: blob:",
			"default-src 'self' gouri: blob: data: 'unsafe-inline'; media-src 'self' gouri: blob: " + o},
		{"default-src 'self' gouri:; img-src *", "default-src 'self' gouri:; img-src *; media-src 'self' gouri: " + o},
		{"default-src 'self';", "default-src 'self'; media-src 'self' " + o},
		{"default-src 'none'", "default-src 'none'; media-src " + o},
		{"media-src 'none'; default-src 'self'", "media-src 'none'; default-src 'self'"},
		{"script-src 'self'", "script-src 'self'"},
		{"MEDIA-SRC gouri:", "MEDIA-SRC gouri: " + o},
	}
	for _, c := range cases {
		if got := cspAllowMediaOrigin(c.in, o); got != c.want {
			t.Errorf("cspAllowMediaOrigin(%q)\n got  %q\n want %q", c.in, got, c.want)
		}
	}
}

func TestAllowLoopbackMediaOnlyOnAppOrigin(t *testing.T) {
	origin := "http://127.0.0.1:4000"
	m := &Server{host: "127.0.0.1:4000"}
	app := map[string]string{"content-security-policy": "media-src 'self'"}
	m.AllowMedia("gouri://localhost/index.html", app)
	if app["content-security-policy"] != "media-src 'self' "+origin {
		t.Fatalf("app page CSP = %q", app["content-security-policy"])
	}
	other := map[string]string{"Content-Security-Policy": "media-src 'self'"}
	m.AllowMedia("gouri://other/index.html", other)
	if other["Content-Security-Policy"] != "media-src 'self'" {
		t.Fatalf("non-app page CSP changed: %q", other["Content-Security-Policy"])
	}
}

// App code behind the built-in handler (BinaryRegistry handlers and the
// app's AssetProvider) runs on the GTK main thread when reached through the
// loopback, as it does when WebKit calls the gouri:// scheme, and as darwin
// and Windows call it on their UI thread. Only local files, which run no app
// code, are streamed off it.
func TestMediaLoopbackRunsAppHandlersOnMainThread(t *testing.T) {
	var onMain atomic.Bool
	var mainMu = make(chan struct{}, 1)
	dispatch := func(fn func()) {
		go func() {
			mainMu <- struct{}{}
			onMain.Store(true)
			fn()
			onMain.Store(false)
			<-mainMu
		}()
	}
	ran := make(chan string, 4)
	binaries := ipc.NewBinaryRegistry()
	binaries.Register("tone", func(context.Context, map[string]string) ([]byte, string, error) {
		if !onMain.Load() {
			ran <- "binary off main"
		} else {
			ran <- "binary"
		}
		return []byte("RIFFtone"), "audio/wav", nil
	})
	assets := mainCheckingAssets{onMain: &onMain, ran: ran}
	m := routed(protocol.NewRouter(protocol.WithBinaryRegistry(binaries), protocol.WithAssetProvider(assets)), dispatch)
	base, err := m.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	f := loopbackFixture{m: m, base: base}
	for _, c := range []struct{ path, want, body string }{
		{"binary/tone?x=1", "binary", "RIFFtone"},
		{"media/clip.ogg", "asset", "OggS"},
	} {
		code, _, body := f.do(t, loopbackReq{url: base + "gouri/" + c.path})
		if got := <-ran; got != c.want {
			t.Fatalf("%s: %s", c.path, got)
		}
		if code != 200 || body != c.body {
			t.Fatalf("%s = %d %q", c.path, code, body)
		}
	}
}

type mainCheckingAssets struct {
	onMain *atomic.Bool
	ran    chan string
}

func (a mainCheckingAssets) ServeAsset(string) ([]byte, string, error) {
	if !a.onMain.Load() {
		a.ran <- "asset off main"
	} else {
		a.ran <- "asset"
	}
	return []byte("OggS"), "audio/ogg", nil
}

// asset:// URLs (Tauri's convertFileSrc, an encodeURIComponent'd absolute
// path) reach the app's asset handler with the path encoding intact, so the
// handler's scope check sees the same URL as on the scheme.
func TestMediaLoopbackFrontsAssetScheme(t *testing.T) {
	got := make(chan string, 2)
	asset := Handler(func(_ context.Context, _, uri string, headers map[string]string, _ []byte, respond func(int, map[string]string, []byte)) {
		got <- uri
		if strings.Contains(uri, "denied") {
			respond(403, map[string]string{"Content-Type": "text/plain"}, []byte("secret"))
			return
		}
		respond(200, map[string]string{"Content-Type": "audio/wav"}, []byte("RIFF"))
	})
	m := New(Options{Handler: func(scheme string) Handler {
		if scheme == "asset" {
			return asset
		}
		return nil
	}, Dispatch: func(fn func()) { go fn() }})
	base, err := m.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	f := loopbackFixture{m: m, base: base}

	encoded := url.PathEscape("/home/user/My Music/tone.wav")
	encoded = strings.ReplaceAll(encoded, "/", "%2F")
	code, _, body := f.do(t, loopbackReq{url: base + "asset/" + encoded})
	if code != 200 || body != "RIFF" {
		t.Fatalf("asset GET = %d %q", code, body)
	}
	if u := <-got; u != "asset://localhost/"+encoded {
		t.Fatalf("asset handler saw %q, want asset://localhost/%s", u, encoded)
	}
	code, _, body = f.do(t, loopbackReq{url: base + "asset/denied.wav"})
	<-got
	if code != 403 || strings.Contains(body, "secret") {
		t.Fatalf("out-of-scope asset = %d %q", code, body)
	}
	if code, _, _ := f.do(t, loopbackReq{url: base + "gouri/clip.wav"}); code != 404 {
		t.Fatalf("gouri:// without a handler = %d, want 404", code)
	}
}

package publicassets_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	stdhttp "net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	d "github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopadapter/publicassets"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/protocol"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/protocol"
	"github.com/choism4/gouri/pkg/runtime/windows"
)

func connected(t *testing.T, cfg core.Config, opts publicassets.Options) (map[string]rt.UriSchemeProtocolHandler, *tauri.Context, *tauri.AppManager) {
	t.Helper()
	h, c, a := connectedApp(t, cfg, opts)
	return h, c, tauri.AdapterManagerForTest(a)
}
func connectedApp(t *testing.T, cfg core.Config, opts publicassets.Options) (map[string]rt.UriSchemeProtocolHandler, *tauri.Context, *tauri.App) {
	t.Helper()
	return connectedFor(t, cfg, opts, d.Settings{})
}
func connectedFor(t *testing.T, cfg core.Config, opts publicassets.Options, settings d.Settings) (map[string]rt.UriSchemeProtocolHandler, *tauri.Context, *tauri.App) {
	t.Helper()
	app, e := d.ConvertConfig(cfg, settings)
	if e != nil {
		t.Fatal(e)
	}
	ctx := &tauri.Context{
		Config: app.Config, PackageInfo: app.Package,
		TauriCrateVersion: app.TauriCrateVersion,
		TauriDependencies: app.TauriDependencies,
	}
	b, e := publicassets.Connect(opts)(tauri.AdapterBuilderForTest(&runtimetest.Fake{}), ctx, app)
	if e != nil {
		t.Fatal(e)
	}
	if settings.GOOS == "windows" {
		// The desktop app adds its browser callbacks after connecting the schemes.
		b, e = b.PrepareWebviews(func(*rt.PendingWebview, func() *tauri.Webview) {})
		if e != nil {
			t.Fatal(e)
		}
	}
	a, e := b.Build(ctx)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(a.Close)
	attrs := rt.NewWebviewAttributes(tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlCustomProtocol, Value: "gouri://localhost/"})
	dir := t.TempDir()
	attrs.DataDirectory = &dir
	p, e := rt.NewPendingWebview(attrs, "main")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(p.Close)
	if e = tauri.AdapterManagerForTest(a).PrepareWebview(a, p, "main"); e != nil {
		t.Fatal(e)
	}
	if p.URL != "gouri://localhost/" {
		t.Fatal(p.URL)
	}
	return p.UriSchemeProtocols, ctx, a
}

func request(t *testing.T, h rt.UriSchemeProtocolHandler, m, u string, headers map[string]string) http.Response[[]byte] {
	t.Helper()
	if h == nil {
		t.Fatal("missing handler")
	}
	b := http.NewRequestBuilder().Method(m).URI(u)
	for k, v := range headers {
		b.Header(k, v)
	}
	r, e := http.BuildRequest(b, []byte(nil))
	if e != nil {
		t.Fatal(e)
	}
	ch := make(chan http.Response[[]byte], 1)
	h("main", r, func(reply http.Response[[]byte]) { ch <- reply })
	select {
	case out := <-ch:
		return out
	case <-time.After(5 * time.Second):
		t.Fatal("no reply")
		panic("unreachable")
	}
}

func sameResponse(t *testing.T, got http.Response[[]byte], want *protocol.SchemeResponse) {
	t.Helper()
	if int(got.Status.Uint16()) != want.StatusCode || !bytes.Equal(got.Body, want.Data) || len(got.Headers.Iter()) != len(want.Headers) {
		t.Fatalf("response mismatch: status %d/%d bytes %d/%d headers %d/%d", got.Status.Uint16(), want.StatusCode, len(got.Body), len(want.Data), len(got.Headers.Iter()), len(want.Headers))
	}
	for k, v := range want.Headers {
		value, ok := got.Headers.GetStr(strings.ToLower(k))
		if !ok || string(value.Bytes()) != v {
			t.Errorf("different header %s", k)
		}
	}
}

func TestAdapterAssets(t *testing.T) {

	var rows []struct {
		Method, Path, Body, Inner string
		Status                    int
		Headers                   map[string]string
	}
	data, e := os.ReadFile("../testdata/assets/requests.json")
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(data, &rows); e != nil || len(rows) != 14 {
		t.Fatal(e, len(rows))
	}
	files := fstest.MapFS{"site/index.html": {Data: []byte("home")}, "site/docs.html": {Data: []byte("manual")}, "site/file a.txt": {Data: []byte("abcdef")}, "site/100%.txt": {Data: []byte("percent")}, "site/empty.txt": {}}
	provider := protocol.NewFSAssetProvider(files, protocol.WithSubDir("site"), protocol.WithSPAFallback(true), protocol.WithCacheControl("private"), protocol.WithHeaders(map[string]string{"ETag": `"v1"`}))
	cfg := core.Config{Assets: fstest.MapFS{"index.html": {Data: []byte("wrong")}}}
	cfg.App.Security.CSP = "default-src 'self'"
	router := protocol.NewRouter(protocol.WithAssetProvider(provider), protocol.WithCSP(cfg.App.Security.CSP))
	handlers, ctx, manager := connected(t, cfg, publicassets.Options{Provider: provider})
	if len(ctx.Assets.Iter()) != 5 {
		t.Fatal("wrong static store")
	}
	for _, r := range rows {
		u := "gouri://localhost" + r.Path
		old := router.Handle(context.Background(), r.Method, u, r.Headers, nil)
		got := request(t, handlers["gouri"], r.Method, u, r.Headers)
		sameResponse(t, got, old)
		if old.StatusCode != r.Status || string(old.Data) != r.Body {
			t.Errorf("%s %s public %d %q", r.Method, r.Path, old.StatusCode, old.Data)
		}
		inner := request(t, handlers["tauri"], r.Method, "tauri://localhost"+r.Path, r.Headers)
		direct := port.GetTauriResponse(manager, "gouri://localhost", false, nil, port.Request{Method: r.Method, Scheme: "tauri", URI: "tauri://localhost" + r.Path})
		want := &protocol.SchemeResponse{StatusCode: direct.Status, Headers: map[string]string{}, Data: direct.Body}
		for _, item := range direct.Headers {
			want.Headers[item.Name] = item.Value
		}
		sameResponse(t, inner, want)
		if inner.Status.Uint16() != 200 || string(inner.Body) != r.Inner {
			t.Errorf("%s %s inner %d %q", r.Method, r.Path, inner.Status.Uint16(), inner.Body)
		}
	}
}

func TestAdapterScopedAssets(t *testing.T) {

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"movie.txt", "private.txt", ".hidden"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("abcdefgh"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dot := true
	cfg := core.Config{}
	cfg.App.Security.AssetProtocol = &core.AssetProtocolConfig{Enable: true, Scope: core.FsScopeConfig{Allow: []string{filepath.Join(dir, "*")}, Deny: []string{filepath.Join(dir, "private.txt")}, RequireLiteralLeadingDot: &dot}}
	limit := protocol.RangeConfig{MaxChunkBytes: 3, ReadBufferBytes: 2}
	handlers, c, _ := connected(t, cfg, publicassets.Options{Range: limit})
	opt := *c.AssetProtocol
	opt.WindowOrigin = "gouri://localhost"
	old := protocol.NewAssetHandler(opt.Scope).WithRangeConfig(limit)
	for _, row := range []struct {
		file, method, span string
		status, inner      int
		body               string
	}{
		{"movie.txt", "GET", "bytes=1-", 206, 206, "bcd"}, {"movie.txt", "HEAD", "bytes=1-", 206, 206, ""},
		{"movie.txt", "GET", "bytes=20-", 416, 416, ""}, {"private.txt", "GET", "", 403, 403, ""}, {".hidden", "GET", "", 403, 403, ""},
		{"movie.txt", "GET", "", 200, 200, "abcdefgh"}, {"missing.txt", "GET", "", 404, 404, ""},
	} {
		path := "/" + url.PathEscape(filepath.Join(dir, row.file))
		u := "asset://localhost" + path
		h := map[string]string{"Origin": "gouri://localhost"}
		q := port.Request{Path: path, URI: u, Method: row.method}
		if row.span != "" {
			h["Range"] = row.span
			q.Headers = []port.Header{{Name: "Range", Value: row.span}}
		}
		got := request(t, handlers["asset"], row.method, u, h)
		sameResponse(t, got, old.Handle(context.Background(), row.method, u, h, nil))
		inner := port.GetAssetResponse(q, opt)
		innerBody := row.body
		if row.span == "bytes=1-" {
			innerBody = "bcdefgh"
		}
		if string(inner.Body) != innerBody {
			t.Errorf("inner bytes %q, want %q", inner.Body, innerBody)
		}
		if int(got.Status.Uint16()) != row.status || string(got.Body) != row.body || inner.Status != row.inner {
			t.Errorf("%s %s %s got %d %q inner %d", row.file, row.method, row.span, got.Status.Uint16(), got.Body, inner.Status)
		}
	}
}

type fakeUpstream struct{}

func (fakeUpstream) RoundTrip(r *stdhttp.Request) (*stdhttp.Response, error) {
	status, body := 200, r.URL.RequestURI()
	if r.Header.Get("If-None-Match") == `"rev"` {
		status, body = 304, ""
	}
	return &stdhttp.Response{StatusCode: status, Header: stdhttp.Header{"Content-Type": {"text/plain"}, "Etag": {`"rev"`}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestAdapterProxy(t *testing.T) {

	proxy, e := protocol.NewDevProxyProvider("http://example.invalid/app/", protocol.WithHTTPClient(&stdhttp.Client{Transport: fakeUpstream{}}))
	if e != nil {
		t.Fatal(e)
	}
	router := protocol.NewRouter(protocol.WithAssetProvider(proxy))
	handlers, c, _ := connected(t, core.Config{}, publicassets.Options{Provider: router})
	if c.Assets != nil {
		t.Error("proxy exposed as a static store")
	}
	for _, q := range []struct {
		method, tag, body string
		code              int
	}{{"GET", "", "/app/home?k=1", 200}, {"HEAD", "", "", 200}, {"GET", `"rev"`, "", 304}} {
		u := "gouri://localhost/home?k=1"
		h := map[string]string{"If-None-Match": q.tag}
		got := request(t, handlers["gouri"], q.method, u, h)
		sameResponse(t, got, router.Handle(context.Background(), q.method, u, h, nil))
		if int(got.Status.Uint16()) != q.code || string(got.Body) != q.body {
			t.Errorf("proxy %d %q", got.Status.Uint16(), got.Body)
		}
	}
}

func TestAdapterCustomSchemes(t *testing.T) {

	cfg := core.Config{Assets: fstest.MapFS{"index.html": {Data: []byte("configured")}}}
	custom := func(ctx context.Context, m, u string, h map[string]string, b []byte) (int, map[string]string, []byte) {
		return 202, map[string]string{"X-User": "handler"}, []byte(ipc.WindowLabelFromContext(ctx) + ":" + u)
	}
	handlers, _, _ := connected(t, cfg, publicassets.Options{Scheme: "Demo", Handler: custom, Extra: map[string]d.SchemeHandler{"other": custom}})
	for _, name := range []string{"demo", "other"} {
		u := name + "://localhost/request"
		got := request(t, handlers[name], "GET", u, nil)
		if got.Status.Uint16() != 202 || string(got.Body) != "main:"+u {
			t.Fatal("handler mismatch", name)
		}
	}
	if got := request(t, handlers["gouri"], "GET", "gouri://localhost/", nil); string(got.Body) != "configured" {
		t.Error("configured store missing")
	}
}

func TestAdapterFirstPage(t *testing.T) {

	h := func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		return 200, nil, nil
	}
	provider := protocol.NewFSAssetProvider(fstest.MapFS{})
	for _, tc := range []struct {
		name string
		opts publicassets.Options
		want bool
	}{
		{"none", publicassets.Options{}, false},
		{"name alone", publicassets.Options{Scheme: "gouri"}, false},
		{"custom", publicassets.Options{Scheme: "demo", Handler: h}, false},
		{"provider", publicassets.Options{Provider: provider}, true},
		{"primary", publicassets.Options{Scheme: " Gouri ", Handler: h}, true},
		{"extra", publicassets.Options{Scheme: "demo", Handler: h, Extra: map[string]d.SchemeHandler{"GOURI": h}}, true},
		{"binary", publicassets.Options{RouterOptions: []protocol.RouterOption{protocol.WithStaticBinary("data", []byte{1}, "application/octet-stream")}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handlers, _, _ := connected(t, core.Config{}, tc.opts)
			registered := handlers["gouri"] != nil
			w, e := d.ConvertWindow(nil, core.WindowOptions{}, d.Settings{AppScheme: tc.opts.AppScheme()})
			if e != nil || registered != tc.want || w.NoFirstPage == registered {
				t.Fatalf("registration %t, no first page %t, error %v", registered, w.NoFirstPage, e)
			}
		})
	}
}

// desktopFiles reproduces the desktop fsAssetProvider with the macOS
// extensionless route fallback. The response builder is the runtime's own.
type desktopFiles struct{ fstest.MapFS }

func (f desktopFiles) ServeAsset(name string) ([]byte, string, error) {
	data, e := fs.ReadFile(f.MapFS, name)
	if errors.Is(e, fs.ErrNotExist) && path.Ext(name) == "" {
		data, e = fs.ReadFile(f.MapFS, "index.html")
		return data, "text/html; charset=utf-8", e
	}
	return data, mime.TypeByExtension(path.Ext(name)), e
}
func TestAdapterConfiguredFiles(t *testing.T) {

	files := fstest.MapFS{"index.html": {Data: []byte("home")}, "plain": {Data: []byte("hello")}, ".unknown": {Data: []byte("world")}, "folder/index.html": {Data: []byte("nested")}}
	cfg := core.Config{Assets: files}
	cfg.App.Security.CSP = "default-src 'self'"
	handlers, _, _ := connected(t, cfg, publicassets.Options{})
	for _, name := range []string{"", "settings", "plain", ".unknown", "index.html", "missing.js"} {
		for _, m := range []string{"GET", "HEAD"} {
			for _, h := range []map[string]string{nil, {"Range": "bytes=0-2"}} {
				u := "gouri://localhost/" + name
				want := windows.BuildAssetResponseWithCSP(desktopFiles{files}, m, u, h, cfg.App.Security.CSP)
				if want.Headers == nil {
					want.Headers = map[string]string{}
				}
				// Router.Handle passes every response through ipc.AllowAppReader, which adds Vary: Origin.
				want.Headers["Vary"] = "Origin"
				got := request(t, handlers["gouri"], m, u, h)
				sameResponse(t, got, &protocol.SchemeResponse{StatusCode: want.StatusCode, Data: want.Body, Headers: want.Headers})
			}
		}
	}
	for name, code := range map[string]int{"folder": 200, "../bad": 400, "a%5Cb": 400} {
		got := request(t, handlers["gouri"], "GET", "gouri://localhost/"+name, nil)
		if int(got.Status.Uint16()) != code || code == 200 && string(got.Body) != "nested" {
			t.Errorf("%s status %d", name, got.Status.Uint16())
		}
	}
}

type testParser struct{ called bool }

func (p *testParser) Parse(s string) (string, error) { p.called = true; return s, nil }
func TestAdapterHandlerOrder(t *testing.T) {

	cfg := core.Config{Assets: fstest.MapFS{"index.html": {Data: []byte("other")}}}
	cfg.App.Security.AssetProtocol = &core.AssetProtocolConfig{Enable: true, Scope: core.FsScopeConfig{Allow: []string{t.TempDir()}}}
	parser := new(testParser)
	custom := func(c context.Context, _, _ string, _ map[string]string, _ []byte) (int, map[string]string, []byte) {
		if ipc.WindowLabelFromContext(c) != "owner" {
			return 400, nil, nil
		}
		return 202, nil, []byte("custom")
	}
	opts := publicassets.Options{Scheme: "demo", Handler: custom, Provider: protocol.NewFSAssetProvider(fstest.MapFS{}), Extra: map[string]d.SchemeHandler{" GOURI ": custom, "asset": custom}, Parser: parser, RequestContext: func(view string) (context.Context, error) {
		if view != "main" {
			return nil, errors.New("view")
		}
		return ipc.WithWindowLabel(context.Background(), "owner"), nil
	}}
	handlers, _, _ := connected(t, cfg, opts)
	if !parser.called {
		t.Fatal("missing parser")
	}
	for _, name := range []string{"demo", "gouri", "asset"} {
		req, err := http.BuildRequest(http.NewRequestBuilder().URI(name+"://localhost/"), []byte(nil))
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan bool, 1)
		handlers[name]("main", req, func(r http.Response[[]byte]) { done <- r.Status.Uint16() == 202 && string(r.Body) == "custom" })
		select {
		case ok := <-done:
			if !ok {
				t.Fatal(name)
			}
		default:
			t.Fatal("owner call did not run synchronously")
		}
	}
	opts.Provider = nil
	_, c, _ := connected(t, cfg, opts)
	if c.Assets != nil {
		t.Fatal("implicit assets installed beside explicit gouri handler")
	}
}

func TestAdapterDevMode(t *testing.T) {

	hold := make(chan struct{})
	defer close(hold)
	entered := make(chan struct{}, 2)
	h := func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		entered <- struct{}{}
		<-hold
		return 200, nil, nil
	}
	handlers, _, _ := connected(t, core.Config{}, publicassets.Options{DevMode: true, Handler: h})
	for range 2 {
		go handlers["gouri"]("main", http.NewRequest([]byte(nil)), func(http.Response[[]byte]) {})
	}
	for range 2 {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("requests did not run concurrently")
		}
	}
}

func TestAdapterOwnerQueue(t *testing.T) {

	var calls int // deliberately not protected by a lock, like a synchronous app handler
	h := func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		calls++
		return 200, nil, nil
	}
	handlers, _, a := connectedApp(t, core.Config{}, publicassets.Options{Handler: h})
	var wg sync.WaitGroup
	replies := make(chan struct{}, 8)
	for range 8 {
		wg.Go(func() {
			handlers["gouri"]("main", http.NewRequest([]byte(nil)), func(http.Response[[]byte]) { replies <- struct{}{} })
		})
	}
	wg.Wait()
	if calls != 0 {
		t.Fatal("handler ran off owner")
	}
	if e := a.RunIteration(func(*tauri.AppHandle, tauri.RunEvent) {}); e != nil {
		t.Fatal(e)
	}
	if calls != 8 || len(replies) != 8 {
		t.Fatalf("calls %d replies %d", calls, len(replies))
	}
}

func TestAdapterSchemePrecedence(t *testing.T) {
	handler := func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		return 202, nil, []byte("handler")
	}
	cfg := core.Config{Assets: fstest.MapFS{"index.html": {Data: []byte("home")}, "dir/index.html": {Data: []byte("nested")}}}
	_, c, _ := connected(t, cfg, publicassets.Options{})
	if data, ok := c.Assets.Get(tauriutils.NewAssetKey("dir")); ok || data != nil {
		t.Fatal("directory returned as a static file")
	}
	for _, o := range []publicassets.Options{{Handler: handler}, {Scheme: "demo", Handler: handler, Extra: map[string]d.SchemeHandler{"gouri": handler}}} {
		handlers, c, _ := connected(t, cfg, o)
		if c.Assets != nil {
			t.Fatal("implicit assets registered beside an explicit gouri handler")
		}
		if r := request(t, handlers["gouri"], "GET", "gouri://localhost/", nil); r.Status.Uint16() != 202 || string(r.Body) != "handler" {
			t.Fatal("configured assets took precedence")
		}
	}
	o := publicassets.Options{Scheme: "demo", Handler: handler, Extra: map[string]d.SchemeHandler{"demo": handler}}
	if _, err := publicassets.Connect(o)(tauri.AdapterBuilderForTest(&runtimetest.Fake{}), &tauri.Context{}, d.Application{}); err == nil || err.Error() != `duplicate URI scheme "demo"` {
		t.Fatalf("duplicate primary: %v", err)
	}
}

func TestAdapterBinaryDirectory(t *testing.T) {
	cfg := core.Config{Assets: fstest.MapFS{"binary/x": {Data: []byte("file")}, "binary/y": {Data: []byte("neighbor")}, "binary/z": {Data: []byte("hidden")}}}
	for _, o := range []publicassets.Options{{}, {Scheme: "demo", Handler: func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		return 204, nil, nil
	}}, {RouterOptions: []protocol.RouterOption{protocol.WithStaticBinary("x", []byte("resource"), ""), protocol.WithBinaryHandler("z", func(context.Context, map[string]string) ([]byte, string, error) { return nil, "", fs.ErrNotExist })}}} {
		h, _, _ := connected(t, cfg, o)
		check := func(method, u, span string, status uint16, body string) {
			t.Helper()
			fields := map[string]string{}
			if span != "" {
				fields["Range"] = span
			}
			r := request(t, h["gouri"], method, u, fields)
			if r.Status.Uint16() != status || string(r.Body) != body {
				t.Fatalf("%s %s: %d %q", method, u, r.Status.Uint16(), r.Body)
			}
		}
		want := "file"
		if len(o.RouterOptions) > 0 {
			want = "resource"
			if r := request(t, h["gouri"], "GET", "gouri://localhost/binary/z", nil); r.Status.Uint16() == 200 || string(r.Body) == "hidden" {
				t.Fatal("registered error fell through")
			}
		}
		check("GET", "gouri://localhost/binary/x?q=1", "", 200, want)
		check("HEAD", "gouri://localhost/binary/y", "", 200, "")
		check("GET", "gouri://localhost/binary/y", "bytes=1-3", 206, "eig")
		if r := request(t, h["gouri"], "GET", "gouri://binary/y", nil); r.Status.Uint16() != 404 {
			t.Fatal("reserved host fell through")
		}
	}
}

func TestTauriOriginKeepsNamedProviderSeparate(t *testing.T) {
	cfg := core.Config{Assets: fstest.MapFS{"index.html": {Data: []byte("application")}}}
	cfg.App.UseTauriOrigin = true
	docs := protocol.NewFSAssetProvider(fstest.MapFS{"index.html": {Data: []byte("documentation")}})
	handlers, _, _ := connected(t, cfg, publicassets.Options{Scheme: "docs", Provider: docs})
	got := request(t, handlers["tauri"], "GET", "tauri://localhost/", nil)
	if got.Status.Uint16() != 200 || string(got.Body) != "application" {
		t.Errorf("application page = %d %q", got.Status.Uint16(), got.Body)
	}
	got = request(t, handlers["docs"], "GET", "docs://localhost/", nil)
	if got.Status.Uint16() != 200 || string(got.Body) != "documentation" {
		t.Errorf("docs page = %d %q", got.Status.Uint16(), got.Body)
	}
}

func TestExistingRouterInheritsApplicationCSP(t *testing.T) {
	cfg := core.Config{}
	cfg.App.Security.CSP = "default-src 'self'"
	files := protocol.NewFSAssetProvider(fstest.MapFS{"index.html": {Data: []byte("<html>home</html>")}})
	router := protocol.NewRouter(protocol.WithAssetProvider(files))
	other := protocol.NewRouter(protocol.WithAssetProvider(files), protocol.WithCSP("default-src 'none'"))
	handlers, _, _ := connected(t, cfg, publicassets.Options{Provider: router, Providers: map[string]core.AssetProvider{"docs": router, "other": other}})
	for name, want := range map[string]string{"gouri": cfg.App.Security.CSP, "docs": cfg.App.Security.CSP, "other": "default-src 'none'"} {
		got := request(t, handlers[name], "GET", name+"://localhost/index.html", nil)
		v, ok := got.Headers.GetStr("content-security-policy")
		if got.Status.Uint16() != 200 || !ok || string(v.Bytes()) != want {
			t.Errorf("%s HTML status %d, CSP %q, want %q", name, got.Status.Uint16(), v.Bytes(), want)
		}
	}
	got := router.Handle(context.Background(), "GET", "gouri://localhost/index.html", nil, nil)
	if got.Headers["Content-Security-Policy"] != "" {
		t.Fatal("application policy changed the shared router")
	}
}

func TestConfiguredAssetWinsOverLocalRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("local"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := core.Config{Assets: fstest.MapFS{"asset/app.js": {Data: []byte("bundled")}}}
	opts := publicassets.Options{RouterOptions: []protocol.RouterOption{protocol.WithLocalFileRoot(dir)}}
	handlers, _, _ := connected(t, cfg, opts)
	got := request(t, handlers["gouri"], "GET", "gouri://localhost/asset/app.js", map[string]string{"Origin": "gouri://localhost"})
	if got.Status.Uint16() != 200 || string(got.Body) != "bundled" {
		t.Fatalf("got %d %q", got.Status.Uint16(), got.Body)
	}
}

func TestTauriAssetMimeFollowsResolvedLibrary(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version, name, data, want string
	}{
		{"2.9.3", "book.js", "/* %PDF */", "text/javascript"},
		{"2.10.0", "book.js", "/* %PDF */", "application/pdf"},
		{"2.10.2", "app.JS", "const n = 1", "text/html"},
		{"2.10.3", "app.JS", "const n = 1", "text/javascript"},
		{"2.10.3", "book.js", "/* %PDF */", "application/pdf"},
		{"2.10.4", "book.js", "/* %PDF */", "text/javascript"},
		{"", "book.js", "/* %PDF */", "text/javascript"},
	} {
		file := filepath.Join(dir, tc.name)
		data := []byte(tc.data)
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		cfg := core.Config{Assets: fstest.MapFS{tc.name: {Data: data}}}
		cfg.Build.TauriDependencies = map[string]string{"tauri/tauri-utils": tc.version}
		cfg.App.UseTauriOrigin = true
		cfg.App.Security.AssetProtocol = &core.AssetProtocolConfig{Enable: true}
		h, c, _ := connected(t, cfg, publicassets.Options{})
		c.AllowDrop(file, false, false)
		for scheme, path := range map[string]string{"asset": url.PathEscape(file), "tauri": tc.name} {
			got := request(t, h[scheme], "GET", scheme+"://localhost/"+path, nil)
			ct, _ := got.Headers.GetStr("content-type")
			if got.Status.Uint16() != 200 || string(got.Body) != tc.data || string(ct.Bytes()) != tc.want {
				t.Errorf("tauri-utils %q %s %s: got %d %q %q, want 200 %q %q", tc.version, scheme, tc.name, got.Status.Uint16(), got.Body, ct.Bytes(), tc.data, tc.want)
			}
		}
	}
}

func TestTauriAssetRangeUnitFollowsResolvedLibrary(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "text.txt")
	if err := os.WriteFile(file, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version string
		unit    string
		status  uint16
	}{
		{"0.1.5", "bytes", 206},
		{"0.1.5", "Bytes", 416},
		{"0.1.6", "Bytes", 206},
		{"", "Bytes", 206},
	} {
		cfg := core.Config{}
		cfg.Build.TauriDependencies = map[string]string{"tauri/http-range": tc.version}
		cfg.App.UseTauriOrigin = true
		cfg.App.Security.AssetProtocol = &core.AssetProtocolConfig{Enable: true}
		h, c, _ := connected(t, cfg, publicassets.Options{})
		c.AllowDrop(file, false, false)
		got := request(t, h["asset"], "GET", "asset://localhost/"+url.PathEscape(file), map[string]string{"Range": tc.unit + "=1-3"})
		if got.Status.Uint16() != tc.status || (tc.status == 206 && string(got.Body) != "ell") {
			t.Errorf("http-range %q %s: got %d %q, want %d", tc.version, tc.unit, got.Status.Uint16(), got.Body, tc.status)
		}
	}
}

func TestTauriAssetHandlerSeesLaterSelections(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "art 작품 [3].txt")
	other := filepath.Join(dir, "unselected.txt")
	for _, path := range []string{file, other} {
		if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := core.Config{}
	cfg.App.UseTauriOrigin = true
	cfg.App.Security.AssetProtocol = &core.AssetProtocolConfig{Enable: true}
	h, c, _ := connected(t, cfg, publicassets.Options{})
	read := func(path string, want int, body string) {
		t.Helper()
		r := request(t, h["asset"], "GET", "asset://localhost/"+url.PathEscape(path), map[string]string{"Range": "bytes=1-3"})
		if int(r.Status.Uint16()) != want || string(r.Body) != body {
			t.Fatalf("%s: got status %d and %q, want %d and %q", path, r.Status.Uint16(), r.Body, want, body)
		}
	}
	read(file, 403, "")
	c.AllowDrop(file, false, false)
	read(file, 206, "ell")
	read(other, 403, "")
}

func TestDynamicHTTPSAssetOrigin(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := core.Config{}
	cfg.App.UseTauriOrigin = true
	cfg.App.Security.AssetProtocol = &core.AssetProtocolConfig{Enable: true, Scope: core.FsScopeConfig{Allow: []string{file}}}
	_, _, a := connectedFor(t, cfg, publicassets.Options{}, d.Settings{GOOS: "windows"})
	page := tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlApp, Value: "index.html"}
	attrs := rt.NewWebviewAttributes(page).WithUseHTTPSScheme(true)
	attrs.DataDirectory = &dir
	p, err := rt.NewPendingWebview(attrs, "popup")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := tauri.AdapterManagerForTest(a).PrepareWebview(a, p, "popup"); err != nil {
		t.Fatal(err)
	}
	h := func(_ string, r http.Request[[]byte], reply func(http.Response[[]byte])) {
		p.UriSchemeProtocols["asset"]("popup", r, reply)
	}
	got := request(t, h, "GET", "asset://localhost/"+url.PathEscape(file), nil)
	v, ok := got.Headers.GetStr("access-control-allow-origin")
	if got.Status.Uint16() != 200 || !ok || string(v.Bytes()) != "https://tauri.localhost" {
		t.Fatalf("asset status %d, origin %q", got.Status.Uint16(), v.Bytes())
	}
}

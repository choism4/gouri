package protocol_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/choism4/gouri/internal/invokekey"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/protocol"
)

func TestFSAssetProvider_BasicAndMIME(t *testing.T) {
	t.Parallel()

	mapFS := fstest.MapFS{
		"index.html":      {Data: []byte("<!doctype html><h1>Gouri</h1>")},
		"app.js":          {Data: []byte("console.log('ok');")},
		"mod.mjs":         {Data: []byte("export default 1;")},
		"style.css":       {Data: []byte("body { margin: 0; }")},
		"manifest.json":   {Data: []byte(`{"name":"gouri"}`)},
		"logo.svg":        {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)},
		"engine.wasm":     {Data: []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}},
		"img.png":         {Data: []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}},
		"photo.jpg":       {Data: []byte{0xff, 0xd8, 0xff, 0xe0}},
		"pic.webp":        {Data: []byte("RIFF\x00\x00\x00\x00WEBP")},
		"font.woff2":      {Data: []byte("wOF2")},
		"favicon.ico":     {Data: []byte{0x00, 0x00, 0x01, 0x00}},
		"app.js.map":      {Data: []byte(`{"version":3}`)},
		"sub/nested.html": {Data: []byte("<p>nested</p>")},
		"dir/index.html":  {Data: []byte("<p>dir index</p>")},
		"binary_blob.bin": {Data: []byte{0xde, 0xad, 0xbe, 0xef}},
	}

	p := protocol.NewFSAssetProvider(mapFS)

	cases := []struct {
		reqPath  string
		wantBody string
		wantMIME string
	}{
		{"/", "<!doctype html><h1>Gouri</h1>", "text/html; charset=utf-8"},
		{"", "<!doctype html><h1>Gouri</h1>", "text/html; charset=utf-8"},
		{"/index.html", "<!doctype html><h1>Gouri</h1>", "text/html; charset=utf-8"},
		{"gouri://localhost/", "<!doctype html><h1>Gouri</h1>", "text/html; charset=utf-8"},
		{"/app.js?v=42", "console.log('ok');", "text/javascript; charset=utf-8"},
		{"/mod.mjs", "export default 1;", "text/javascript; charset=utf-8"},
		{"/style.css", "body { margin: 0; }", "text/css; charset=utf-8"},
		{"/manifest.json", `{"name":"gouri"}`, "application/json; charset=utf-8"},
		{"/logo.svg", `<svg xmlns="http://www.w3.org/2000/svg"></svg>`, "image/svg+xml"},
		{"/engine.wasm", "\x00asm\x01\x00\x00\x00", "application/wasm"},
		{"/img.png", "", "image/png"},
		{"/photo.jpg", "", "image/jpeg"},
		{"/pic.webp", "", "image/webp"},
		{"/font.woff2", "", "font/woff2"},
		{"/favicon.ico", "", "image/x-icon"},
		{"/app.js.map", `{"version":3}`, "application/json; charset=utf-8"},
		{"/sub/nested.html", "<p>nested</p>", "text/html; charset=utf-8"},
		{"/dir", "<p>dir index</p>", "text/html; charset=utf-8"},
		{"/binary_blob.bin", "\xde\xad\xbe\xef", "application/octet-stream"},
	}

	for _, tc := range cases {
		data, mimeType, err := p.ServeAsset(tc.reqPath)
		if err != nil {
			t.Fatalf("ServeAsset(%q) unexpected error: %v", tc.reqPath, err)
		}
		if mimeType != tc.wantMIME {
			t.Fatalf("ServeAsset(%q) MIME = %q, want %q", tc.reqPath, mimeType, tc.wantMIME)
		}
		if tc.wantBody != "" && string(data) != tc.wantBody {
			t.Fatalf("ServeAsset(%q) body = %q, want %q", tc.reqPath, string(data), tc.wantBody)
		}
	}

	if p.FS() == nil {
		t.Fatal("FS() returned nil")
	}
}

func TestFSAssetProvider_SPAFallbackAndSubDirAndTraversal(t *testing.T) {
	t.Parallel()

	mapFS := fstest.MapFS{
		"dist/index.html": {Data: []byte("<html>SPA</html>")},
		"dist/app.js":     {Data: []byte("window.ok = true;")},
	}

	p := protocol.NewFSAssetProvider(
		mapFS,
		protocol.WithSubDir("dist"),
		protocol.WithSPAFallback(true),
		protocol.WithCacheControl("public, max-age=60"),
		protocol.WithHeaders(map[string]string{
			"Content-Security-Policy": "default-src 'self'",
		}),
	)

	// Extensionless route falls back to dist/index.html.
	resp, err := p.ServeResponse("/settings/profile")
	if err != nil {
		t.Fatalf("SPA fallback failed: %v", err)
	}
	if string(resp.Data) != "<html>SPA</html>" {
		t.Fatalf("SPA fallback body = %q, want <html>SPA</html>", string(resp.Data))
	}
	if resp.Headers["Cache-Control"] != "public, max-age=60" {
		t.Fatalf("Cache-Control = %q, want public, max-age=60", resp.Headers["Cache-Control"])
	}
	if resp.Headers["X-Content-Type-Options"] != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", resp.Headers["X-Content-Type-Options"])
	}
	if resp.Headers["Content-Security-Policy"] != "default-src 'self'" {
		t.Fatalf("CSP header = %q", resp.Headers["Content-Security-Policy"])
	}

	// Missing asset with extension returns fs.ErrNotExist.
	for _, missing := range []string{"/missing.js", "/assets/missing.css", "/logo.png"} {
		if _, _, err := p.ServeAsset(missing); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("ServeAsset(%q) err = %v, want fs.ErrNotExist", missing, err)
		}
	}

	// Path traversal must be rejected.
	for _, badPath := range []string{
		"../../etc/passwd",
		"/../../etc/passwd",
		"sub/../../etc/passwd",
		"/%2e%2e/etc/passwd",
		"foo\\bar",
		"foo\x00bar",
	} {
		if _, _, err := p.ServeAsset(badPath); !errors.Is(err, protocol.ErrInvalidPath) {
			t.Fatalf("ServeAsset(%q) err = %v, want ErrInvalidPath", badPath, err)
		}
	}
}

func TestDevProxyProvider(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/index.html", "/app/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("X-Dev-Server", "vite")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>dev:" + r.URL.RawQuery + "</html>"))
		case "/app/echo":
			body, _ := io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Got-Custom", r.Header.Get("X-Custom"))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write(body)
		case "/app/boom":
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("dev error"))
		default:
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("missing in dev"))
		}
	}))
	defer srv.Close()

	if _, err := protocol.NewDevProxyProvider(""); !errors.Is(err, protocol.ErrInvalidDevURL) {
		t.Fatalf("empty devURL err = %v, want ErrInvalidDevURL", err)
	}
	if _, err := protocol.NewDevProxyProvider("ftp://localhost:5173"); !errors.Is(err, protocol.ErrInvalidDevURL) {
		t.Fatalf("ftp devURL err = %v, want ErrInvalidDevURL", err)
	}

	proxy, err := protocol.NewDevProxyProvider(
		srv.URL+"/app",
		protocol.WithProxyTimeout(2*time.Second),
		protocol.WithProxyHeaders(map[string]string{"X-Custom": "gouri-dev"}),
	)
	if err != nil {
		t.Fatalf("NewDevProxyProvider error: %v", err)
	}

	// ServeAsset on 200 OK
	data, mimeType, err := proxy.ServeAsset("gouri://localhost/index.html?hmr=1")
	if err != nil {
		t.Fatalf("ServeAsset error: %v", err)
	}
	if mimeType != "text/html; charset=utf-8" {
		t.Fatalf("mimeType = %q", mimeType)
	}
	if string(data) != "<html>dev:hmr=1</html>" {
		t.Fatalf("body = %q", string(data))
	}

	// ServeRequest preserving status code, headers, method, body
	resp, err := proxy.ServeRequest(context.Background(), http.MethodPost, "gouri://localhost/echo", nil, []byte(`{"ping":true}`))
	if err != nil {
		t.Fatalf("ServeRequest POST error: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("StatusCode = %d, want 201", resp.StatusCode)
	}
	if resp.Headers["X-Got-Custom"] != "gouri-dev" {
		t.Fatalf("X-Got-Custom = %q, want gouri-dev", resp.Headers["X-Got-Custom"])
	}
	if string(resp.Data) != `{"ping":true}` {
		t.Fatalf("POST body = %q", string(resp.Data))
	}

	// 404 via ServeAsset returns fs.ErrNotExist; via ServeRequest preserves 404
	if _, _, err := proxy.ServeAsset("/nope.js"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ServeAsset 404 err = %v, want fs.ErrNotExist", err)
	}
	resp404, err := proxy.ServeRequest(context.Background(), http.MethodGet, "/nope.js", nil, nil)
	if err != nil {
		t.Fatalf("ServeRequest 404 error: %v", err)
	}
	if resp404.StatusCode != http.StatusNotFound || string(resp404.Data) != "missing in dev" {
		t.Fatalf("ServeRequest 404 = %+v", resp404)
	}

	// Path traversal rejected before proxy
	if _, _, err := proxy.ServeAsset("/../../etc/passwd"); !errors.Is(err, protocol.ErrInvalidPath) {
		t.Fatalf("traversal err = %v, want ErrInvalidPath", err)
	}

	// Upstream down returns deterministic ErrUpstreamUnavailable
	srv.Close()
	if _, _, err := proxy.ServeAsset("/index.html"); !errors.Is(err, protocol.ErrUpstreamUnavailable) {
		t.Fatalf("upstream down err = %v, want ErrUpstreamUnavailable", err)
	}
}

func TestRouter_BinaryFastPathAndConfig(t *testing.T) {
	t.Parallel()

	// 4 MiB deterministic binary payload
	const payloadSize = 4 * 1024 * 1024
	payload := make([]byte, payloadSize)
	for i := range payload {
		payload[i] = byte((i*31 + 7) & 0xff)
	}

	reg := ipc.NewBinaryRegistry()
	reg.Register("frame", func(_ context.Context, q map[string]string) ([]byte, string, error) {
		if q["fmt"] == "rgba" {
			return payload, "application/octet-stream", nil
		}
		return []byte("small"), "application/x-custom", nil
	})
	reg.Register("panic", func(_ context.Context, _ map[string]string) ([]byte, string, error) {
		panic("boom")
	})

	cfg := core.Config{
		ProductName: "TestApp",
		Identifier:  "io.github.choism4.test",
		App: core.AppConfig{
			Security: core.SecurityConfig{CSP: "default-src 'self'"},
		},
		Assets: fstest.MapFS{
			"index.html":       {Data: []byte("<html>prod</html>")},
			"binary-info.json": {Data: []byte(`{"binary":true}`)},
		},
	}

	router, err := protocol.NewFromConfig(cfg, false, reg)
	if err != nil {
		t.Fatalf("NewFromConfig prod error: %v", err)
	}

	// Both gouri://localhost/binary/frame and gouri://binary/frame must serve exact 4 MiB payload.
	urls := []string{
		"gouri://localhost/binary/frame?fmt=rgba&seq=1",
		"gouri://binary/frame?fmt=rgba&seq=2",
	}
	for _, u := range urls {
		start := time.Now()
		resp := router.HandleURL(context.Background(), u)
		elapsed := time.Since(start)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d (%s)", u, resp.StatusCode, string(resp.Data))
		}
		if !bytes.Equal(resp.Data, payload) {
			t.Fatalf("%s payload mismatch (got len=%d)", u, len(resp.Data))
		}
		if resp.Headers["Cache-Control"] != "no-store" {
			t.Fatalf("%s Cache-Control = %q, want no-store", u, resp.Headers["Cache-Control"])
		}
		if resp.Headers["Access-Control-Allow-Origin"] != "" {
			t.Fatalf("%s ACAO = %q, want none", u, resp.Headers["Access-Control-Allow-Origin"])
		}
		if resp.MimeType != "application/octet-stream" {
			t.Fatalf("%s MimeType = %q", u, resp.MimeType)
		}
		t.Logf("served 4 MiB binary route %s in %s", u, elapsed)
	}

	// ServeAsset on binary route works seamlessly too.
	data, mimeType, err := router.ServeAsset("/binary/frame")
	if err != nil || string(data) != "small" || mimeType != "application/x-custom" {
		t.Fatalf("ServeAsset(/binary/frame) = (%q, %q, %v)", string(data), mimeType, err)
	}

	// CORS preflight OPTIONS on binary route
	optResp := router.Handle(context.Background(), http.MethodOptions, "gouri://localhost/binary/frame", map[string]string{"Origin": "gouri://localhost"}, nil)
	if optResp.StatusCode != http.StatusNoContent || optResp.Headers["Access-Control-Allow-Origin"] != "gouri://localhost" {
		t.Fatalf("OPTIONS binary resp = %+v", optResp)
	}

	// Empty / missing / panic / traversal binary routes
	if r400 := router.HandleURL(context.Background(), "gouri://localhost/binary/"); r400.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty binary name status = %d, want 400", r400.StatusCode)
	}
	if r404 := router.HandleURL(context.Background(), "gouri://binary/missing"); r404.StatusCode != http.StatusNotFound {
		t.Fatalf("missing binary status = %d, want 404", r404.StatusCode)
	}
	if r500 := router.HandleURL(context.Background(), "gouri://localhost/binary/panic"); r500.StatusCode != http.StatusInternalServerError {
		t.Fatalf("panic binary status = %d, want 500", r500.StatusCode)
	}
	if rTrav := router.HandleURL(context.Background(), "gouri://localhost/binary/../secret"); rTrav.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal binary status = %d, want 400", rTrav.StatusCode)
	}

	// Ensure /binary-info.json does NOT hit binary fast-path and instead serves static asset with CSP.
	assetResp := router.HandleURL(context.Background(), "gouri://localhost/binary-info.json")
	if assetResp.StatusCode != http.StatusOK || string(assetResp.Data) != `{"binary":true}` {
		t.Fatalf("/binary-info.json resp = %+v", assetResp)
	}
	if assetResp.Headers["Content-Security-Policy"] != "default-src 'self'" {
		t.Fatalf("CSP missing on prod asset response: %+v", assetResp.Headers)
	}

	// Dev mode config integration
	devSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/server.html" {
			w.Header().Set("Content-Security-Policy", "default-src 'none'")
		}
		_, _ = w.Write([]byte("<html>vite</html>"))
	}))
	defer devSrv.Close()

	devCfg := core.Config{
		ProductName: "TestApp",
		Identifier:  "io.github.choism4.test",
		Build:       core.BuildConfig{DevURL: devSrv.URL},
	}
	devCfg.App.Security.CSP = "img-src 'self'"
	devCfg.App.Security.DevCSP = "img-src 'self' data:"
	devRouter, err := protocol.NewFromConfig(devCfg, true, reg)
	if err != nil {
		t.Fatalf("NewFromConfig dev error: %v", err)
	}
	if devAsset := devRouter.HandleURL(context.Background(), "gouri://localhost/index.html"); devAsset.StatusCode != http.StatusOK || string(devAsset.Data) != "<html>vite</html>" {
		t.Fatalf("devRouter asset resp = %+v", devAsset)
	} else if got := devAsset.Headers["Content-Security-Policy"]; got != devCfg.App.Security.DevCSP {
		t.Fatalf("development CSP = %q", got)
	}
	serverPage := devRouter.HandleURL(context.Background(), "gouri://localhost/server.html")
	if got := serverPage.Headers["Content-Security-Policy"]; got != "default-src 'none'" {
		t.Fatalf("server CSP replaced: %q", got)
	}
	if devBin := devRouter.HandleURL(context.Background(), "gouri://localhost/binary/frame"); devBin.StatusCode != http.StatusOK || string(devBin.Data) != "small" {
		t.Fatalf("devRouter binary resp = %+v", devBin)
	}

	// devMode=true without DevURL returns ErrInvalidDevURL.
	if _, err := protocol.NewFromConfig(core.Config{ProductName: "X", Identifier: "x"}, true, nil); !errors.Is(err, protocol.ErrInvalidDevURL) {
		t.Fatalf("NewFromConfig devMode empty DevURL err = %v, want ErrInvalidDevURL", err)
	}
}

type customProviderStub struct{}

func (customProviderStub) ServeAsset(p string) ([]byte, string, error) {
	if p == "hello.txt" {
		return []byte("hello"), "", nil
	}
	return nil, "", fs.ErrNotExist
}

func TestRouter_CustomProviderAndFSOptions(t *testing.T) {
	t.Parallel()

	r := protocol.NewRouter(
		protocol.WithAssetProvider(customProviderStub{}),
		protocol.WithStaticBinary("blob", []byte{1, 2, 3}, ""),
		protocol.WithBinaryHandler("echo", func(_ context.Context, q map[string]string) ([]byte, string, error) {
			return []byte(q["v"]), "text/plain", nil
		}),
	)

	if r.Binaries() == nil || r.Assets() == nil {
		t.Fatal("expected non-nil Binaries() and Assets()")
	}
	if resp := r.HandleURL(context.Background(), "gouri://localhost/hello.txt"); resp.StatusCode != http.StatusOK || resp.MimeType != "text/plain; charset=utf-8" {
		t.Fatalf("custom provider resp = %+v", resp)
	}
	if resp := r.HandleURL(context.Background(), "gouri://localhost/missing.txt"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("custom provider 404 resp = %+v", resp)
	}
	if resp := r.HandleURL(context.Background(), "gouri://binary/blob"); resp.StatusCode != http.StatusOK || resp.MimeType != "application/octet-stream" {
		t.Fatalf("static binary resp = %+v", resp)
	}
	if resp := r.HandleURL(context.Background(), "gouri://localhost/binary/echo?v=42"); resp.StatusCode != http.StatusOK || string(resp.Data) != "42" {
		t.Fatalf("handler binary resp = %+v", resp)
	}

	// Nil fs.FS & invalid subDir & WithIndexFile & WithSecurityHeaders(false)
	nilFS := protocol.NewFSAssetProvider(nil)
	if _, _, err := nilFS.ServeAsset("/"); !errors.Is(err, fs.ErrInvalid) {
		t.Fatalf("nil FS err = %v, want fs.ErrInvalid", err)
	}

	badSub := protocol.NewFSAssetProvider(fstest.MapFS{}, protocol.WithSubDir("../bad"))
	if _, _, err := badSub.ServeAsset("/"); !errors.Is(err, protocol.ErrInvalidPath) {
		t.Fatalf("badSub err = %v, want ErrInvalidPath", err)
	}

	customIndex := protocol.NewFSAssetProvider(
		fstest.MapFS{"main.html": {Data: []byte("main")}},
		protocol.WithIndexFile("main.html"),
		protocol.WithSecurityHeaders(false),
	)
	resp, err := customIndex.ServeResponse("/")
	if err != nil {
		t.Fatalf("customIndex ServeResponse error: %v", err)
	}
	if string(resp.Data) != "main" {
		t.Fatalf("customIndex data = %q", string(resp.Data))
	}
	if _, hasNosniff := resp.Headers["X-Content-Type-Options"]; hasNosniff {
		t.Fatalf("expected no X-Content-Type-Options when WithSecurityHeaders(false)")
	}
}

// testConvertFileSrc mirrors js/@gouri-apps/tauri-compat/core.js convertFileSrc verbatim.
func testConvertFileSrc(filePath, proto string) string {
	if proto == "" {
		proto = "gouri"
	}
	normalized := strings.ReplaceAll(filePath, "\\", "/")
	normalized = strings.TrimLeft(normalized, "/")
	var encoded []string
	for _, seg := range strings.Split(normalized, "/") {
		if seg == "" {
			continue
		}
		escaped := url.PathEscape(seg)
		encoded = append(encoded, escaped)
	}
	return proto + "://localhost/" + strings.Join(encoded, "/")
}

func TestRouter_ConvertFileSrcEmbeddedAndLocalRoots(t *testing.T) {
	t.Parallel()

	tmpRoot := t.TempDir()
	allowedDir := filepath.Join(tmpRoot, "allowed")
	nestedDir := filepath.Join(allowedDir, "media", "sub dir")
	siblingDir := filepath.Join(tmpRoot, "allowed-sibling")
	outsideDir := filepath.Join(tmpRoot, "outside")
	for _, d := range []string{nestedDir, siblingDir, outsideDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	localSVGPath := filepath.Join(nestedDir, "vector icon.svg")
	localSVGBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="4"/></svg>`)
	localPNGPath := filepath.Join(nestedDir, "100% photo.png")
	localPNGBytes := append([]byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}, []byte("LOCAL_PNG")...)
	localWebPPath := filepath.Join(allowedDir, "cover.webp")
	localWebPBytes := []byte("RIFF\x10\x00\x00\x00WEBPVP8 LOCAL")
	outsideSecretPath := filepath.Join(outsideDir, "secret.txt")
	siblingSecretPath := filepath.Join(siblingDir, "secret.txt")

	for p, b := range map[string][]byte{
		localSVGPath:      localSVGBytes,
		localPNGPath:      localPNGBytes,
		localWebPPath:     localWebPBytes,
		outsideSecretPath: []byte("TOP_SECRET_OUTSIDE"),
		siblingSecretPath: []byte("TOP_SECRET_SIBLING"),
	} {
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Create an escaping symlink inside allowedDir pointing to outsideSecretPath.
	escapingSymlink := filepath.Join(allowedDir, "escape.txt")
	if err := os.Symlink(outsideSecretPath, escapingSymlink); err != nil {
		t.Fatalf("symlink failed: %v", err)
	}

	embeddedFS := fstest.MapFS{
		"index.html":      {Data: []byte("<html>ok</html>")},
		"icons/logo.svg":  {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)},
		"logos/brand.png": {Data: []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}},
		"logos/hero.webp": {Data: []byte("RIFF\x00\x00\x00\x00WEBP")},
		"favicon.ico":     {Data: []byte{0x00, 0x00, 0x01, 0x00}},
	}

	cfg := core.Config{
		ProductName: "AssetRouterTest",
		Identifier:  "com.example.assetrouter",
		Assets:      embeddedFS,
	}
	router, err := protocol.NewFromConfig(
		cfg,
		false,
		nil,
		protocol.WithLocalFileRoot(allowedDir),
	)
	if err != nil {
		t.Fatalf("NewFromConfig failed: %v", err)
	}

	// 1. Verify embedded nested assets via convertFileSrc URLs return exact bytes & MIME.
	embeddedCases := []struct {
		filePath string
		wantMIME string
		wantData []byte
	}{
		{"icons/logo.svg", "image/svg+xml", embeddedFS["icons/logo.svg"].Data},
		{"/logos/brand.png", "image/png", embeddedFS["logos/brand.png"].Data},
		{"logos\\hero.webp", "image/webp", embeddedFS["logos/hero.webp"].Data},
		{"favicon.ico", "image/x-icon", embeddedFS["favicon.ico"].Data},
	}
	for _, tc := range embeddedCases {
		u := testConvertFileSrc(tc.filePath, "gouri")
		resp := router.HandleURL(context.Background(), u)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s (%s) status = %d, want 200 (%s)", tc.filePath, u, resp.StatusCode, string(resp.Data))
		}
		if resp.MimeType != tc.wantMIME {
			t.Fatalf("%s MIME = %q, want %q", u, resp.MimeType, tc.wantMIME)
		}
		if !bytes.Equal(resp.Data, tc.wantData) {
			t.Fatalf("%s data mismatch", u)
		}
	}

	// 2. Verify local files via direct convertFileSrc URL AND /asset/ prefix URL.
	localCases := []struct {
		url      string
		wantMIME string
		wantData []byte
	}{
		{testConvertFileSrc(localSVGPath, "gouri"), "image/svg+xml", localSVGBytes},
		{testConvertFileSrc(localPNGPath, "gouri"), "image/png", localPNGBytes},
		{testConvertFileSrc(localWebPPath, "gouri"), "image/webp", localWebPBytes},
		{"gouri://localhost/asset/" + strings.TrimPrefix(testConvertFileSrc(localSVGPath, "gouri"), "gouri://localhost/"), "image/svg+xml", localSVGBytes},
		{"gouri://localhost/asset/cover.webp", "image/webp", localWebPBytes},
	}
	for _, tc := range localCases {
		resp := router.HandleURL(context.Background(), tc.url)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("local URL %s status = %d, want 200 (%s)", tc.url, resp.StatusCode, string(resp.Data))
		}
		if resp.MimeType != tc.wantMIME {
			t.Fatalf("local URL %s MIME = %q, want %q", tc.url, resp.MimeType, tc.wantMIME)
		}
		if !bytes.Equal(resp.Data, tc.wantData) {
			t.Fatalf("local URL %s data mismatch", tc.url)
		}

		// ServeAsset and ServeLocalAsset must agree.
		data, mimeType, err := router.ServeAsset(tc.url)
		if err != nil || mimeType != tc.wantMIME || !bytes.Equal(data, tc.wantData) {
			t.Fatalf("ServeAsset(%s) = (len=%d, %q, %v), want MIME %q", tc.url, len(data), mimeType, err, tc.wantMIME)
		}
	}

	// 3. Verify traversal & outside-root access are blocked.
	traversalURLs := []string{
		"gouri://localhost/../../etc/passwd",
		"gouri://localhost/%2e%2e/outside/secret.txt",
		"gouri://localhost/" + strings.TrimLeft(filepath.ToSlash(allowedDir), "/") + "/../outside/secret.txt",
		"gouri://localhost/asset/../outside/secret.txt",
		"gouri://localhost/asset/%2e%2e/outside/secret.txt",
	}
	for _, bad := range traversalURLs {
		resp := router.HandleURL(context.Background(), bad)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("traversal URL %s status = %d, want 400", bad, resp.StatusCode)
		}
		if _, _, err := router.ServeLocalAsset(bad); !errors.Is(err, protocol.ErrInvalidPath) {
			t.Fatalf("ServeLocalAsset(%s) err = %v, want ErrInvalidPath", bad, err)
		}
	}

	outsideURLs := []string{
		testConvertFileSrc(outsideSecretPath, "gouri"),
		testConvertFileSrc(siblingSecretPath, "gouri"),
		"gouri://localhost/asset/" + strings.TrimPrefix(testConvertFileSrc(outsideSecretPath, "gouri"), "gouri://localhost/"),
		"gouri://localhost/asset/" + strings.TrimPrefix(testConvertFileSrc(siblingSecretPath, "gouri"), "gouri://localhost/"),
		testConvertFileSrc(escapingSymlink, "gouri"),
		"gouri://localhost/asset/escape.txt",
	}
	for _, bad := range outsideURLs {
		resp := router.HandleURL(context.Background(), bad)
		if resp.StatusCode == http.StatusOK {
			t.Fatalf("outside URL %s unexpectedly succeeded with 200 OK", bad)
		}
		if bytes.Contains(resp.Data, []byte("TOP_SECRET")) {
			t.Fatalf("outside URL %s leaked secret bytes", bad)
		}
		if _, _, err := router.ServeLocalAsset(bad); !errors.Is(err, protocol.ErrForbidden) {
			t.Fatalf("ServeLocalAsset(%s) err = %v, want ErrForbidden", bad, err)
		}
	}
}

func TestRouter_HTTPRangePartialContentStreaming(t *testing.T) {
	t.Parallel()

	tmpRoot := t.TempDir()
	mediaDir := filepath.Join(tmpRoot, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 64-byte deterministic MP4-like local media payload and a 0-byte empty file.
	mediaPayload := []byte("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz+-")
	if len(mediaPayload) != 64 {
		t.Fatalf("unexpected payload length %d", len(mediaPayload))
	}
	videoPath := filepath.Join(mediaDir, "clip.mp4")
	if err := os.WriteFile(videoPath, mediaPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	emptyPath := filepath.Join(mediaDir, "empty.mp4")
	if err := os.WriteFile(emptyPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	embeddedAudio := []byte("ID3_AUDIO_EMBEDDED_PAYLOAD_0123456789")
	cfg := core.Config{
		ProductName: "RangeTestApp",
		Identifier:  "com.example.rangetest",
		Assets: fstest.MapFS{
			"index.html":       {Data: []byte("<html>ok</html>")},
			"audio/sample.mp3": {Data: embeddedAudio},
		},
	}
	router, err := protocol.NewFromConfig(cfg, false, nil, protocol.WithLocalFileRoot(mediaDir))
	if err != nil {
		t.Fatalf("NewFromConfig failed: %v", err)
	}

	localURLs := []string{
		testConvertFileSrc(videoPath, "gouri"),
		"gouri://localhost/asset/" + strings.TrimPrefix(testConvertFileSrc(videoPath, "gouri"), "gouri://localhost/"),
		"gouri://localhost/asset/clip.mp4",
	}

	// 1. Full 200 OK response includes Accept-Ranges: bytes and Content-Length.
	for _, u := range localURLs {
		resp := router.HandleURL(context.Background(), u)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d, want 200 (%s)", u, resp.StatusCode, string(resp.Data))
		}
		if resp.Headers["Accept-Ranges"] != "bytes" {
			t.Fatalf("%s Accept-Ranges = %q, want bytes", u, resp.Headers["Accept-Ranges"])
		}
		if resp.Headers["Content-Length"] != strconv.Itoa(len(mediaPayload)) {
			t.Fatalf("%s Content-Length = %q, want %d", u, resp.Headers["Content-Length"], len(mediaPayload))
		}
		if resp.Headers["Content-Type"] != "video/mp4" {
			t.Fatalf("%s Content-Type = %q, want video/mp4", u, resp.Headers["Content-Type"])
		}
		if acao, ok := resp.Headers["Access-Control-Allow-Origin"]; ok {
			t.Fatalf("%s ACAO = %q without an Origin header, want none (local files are not world-readable)", u, acao)
		}
		if !bytes.Equal(resp.Data, mediaPayload) {
			t.Fatalf("%s full payload mismatch", u)
		}
	}

	// 2. Single byte ranges (closed, open-ended, suffix, clamped, case-insensitive header).
	rangeCases := []struct {
		name      string
		headerKey string
		headerVal string
		wantRange string
		wantSlice []byte
	}{
		{
			name:      "closed 0-15",
			headerKey: "Range",
			headerVal: "bytes=0-15",
			wantRange: "bytes 0-15/64",
			wantSlice: mediaPayload[0:16],
		},
		{
			name:      "open-ended 16-",
			headerKey: "range",
			headerVal: "bytes=16-",
			wantRange: "bytes 16-63/64",
			wantSlice: mediaPayload[16:],
		},
		{
			name:      "suffix -10",
			headerKey: "RANGE",
			headerVal: "bytes=-10",
			wantRange: "bytes 54-63/64",
			wantSlice: mediaPayload[54:],
		},
		{
			name:      "clamped end 50-500",
			headerKey: "Range",
			headerVal: "bytes=50-500",
			wantRange: "bytes 50-63/64",
			wantSlice: mediaPayload[50:],
		},
		{
			name:      "suffix larger than total -500",
			headerKey: "range",
			headerVal: "bytes=-500",
			wantRange: "bytes 0-63/64",
			wantSlice: mediaPayload,
		},
	}

	for _, tc := range rangeCases {
		for _, u := range localURLs {
			resp := router.HandleURLWithHeaders(context.Background(), u, map[string]string{
				tc.headerKey: tc.headerVal,
			})
			if resp.StatusCode != http.StatusPartialContent {
				t.Fatalf("%s (%s) status = %d, want 206 (%s)", tc.name, u, resp.StatusCode, string(resp.Data))
			}
			if resp.Headers["Content-Type"] != "video/mp4" {
				t.Fatalf("%s (%s) Content-Type = %q, want video/mp4", tc.name, u, resp.Headers["Content-Type"])
			}
			if resp.Headers["Accept-Ranges"] != "bytes" {
				t.Fatalf("%s (%s) Accept-Ranges = %q, want bytes", tc.name, u, resp.Headers["Accept-Ranges"])
			}
			if resp.Headers["Content-Range"] != tc.wantRange {
				t.Fatalf("%s (%s) Content-Range = %q, want %q", tc.name, u, resp.Headers["Content-Range"], tc.wantRange)
			}
			if resp.Headers["Content-Length"] != strconv.Itoa(len(tc.wantSlice)) {
				t.Fatalf("%s (%s) Content-Length = %q, want %d", tc.name, u, resp.Headers["Content-Length"], len(tc.wantSlice))
			}
			if acao, ok := resp.Headers["Access-Control-Allow-Origin"]; ok {
				t.Fatalf("%s (%s) ACAO = %q without an Origin header, want none", tc.name, u, acao)
			}
			if !bytes.Equal(resp.Data, tc.wantSlice) {
				t.Fatalf("%s (%s) body = %q, want %q", tc.name, u, string(resp.Data), string(tc.wantSlice))
			}
		}
	}

	// 3. Embedded asset requests also support 200 Accept-Ranges and 206 Partial Content.
	emb200 := router.HandleURL(context.Background(), "gouri://localhost/audio/sample.mp3")
	if emb200.StatusCode != http.StatusOK || emb200.Headers["Accept-Ranges"] != "bytes" || emb200.Headers["Content-Length"] != strconv.Itoa(len(embeddedAudio)) {
		t.Fatalf("embedded 200 resp = %+v", emb200)
	}
	emb206 := router.HandleURLWithHeaders(context.Background(), "gouri://localhost/audio/sample.mp3", map[string]string{
		"range": "bytes=4-13",
	})
	if emb206.StatusCode != http.StatusPartialContent ||
		emb206.Headers["Content-Range"] != "bytes 4-13/37" ||
		emb206.Headers["Content-Length"] != "10" ||
		emb206.Headers["Accept-Ranges"] != "bytes" ||
		emb206.Headers["Access-Control-Allow-Origin"] != "" ||
		!bytes.Equal(emb206.Data, embeddedAudio[4:14]) {
		t.Fatalf("embedded 206 resp = %+v (data=%q)", emb206, string(emb206.Data))
	}

	// 4. Out-of-bounds or invalid ranges return 416 with Content-Range: bytes */<total>.
	invalidRanges := []string{
		"bytes=64-70",
		"bytes=64-",
		"bytes=999-1000",
		"bytes=20-10",
		"bytes=-0",
		"bytes=-",
		"bytes=abc-def",
		"items=0-10",
	}
	for _, badRange := range invalidRanges {
		resp := router.HandleURLWithHeaders(context.Background(), localURLs[0], map[string]string{
			"Range": badRange,
		})
		if resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
			t.Fatalf("Range %q status = %d, want 416", badRange, resp.StatusCode)
		}
		if resp.Headers["Content-Range"] != "bytes */64" {
			t.Fatalf("Range %q Content-Range = %q, want bytes */64", badRange, resp.Headers["Content-Range"])
		}
	}

	// 5. Range on 0-byte file returns 416 bytes */0; embedded 416 returns bytes */37.
	empty416 := router.HandleURLWithHeaders(context.Background(), "gouri://localhost/asset/empty.mp4", map[string]string{
		"Range": "bytes=0-0",
	})
	if empty416.StatusCode != http.StatusRequestedRangeNotSatisfiable || empty416.Headers["Content-Range"] != "bytes */0" {
		t.Fatalf("empty file 416 resp = %+v", empty416)
	}
	emb416 := router.HandleURLWithHeaders(context.Background(), "gouri://localhost/audio/sample.mp3", map[string]string{
		"Range": "bytes=100-200",
	})
	if emb416.StatusCode != http.StatusRequestedRangeNotSatisfiable || emb416.Headers["Content-Range"] != "bytes */37" {
		t.Fatalf("embedded 416 resp = %+v", emb416)
	}

	// 6. HEAD requests return full headers (Content-Length, Accept-Ranges, Content-Range, ACAO) with empty body.
	headLocal200 := router.Handle(context.Background(), http.MethodHead, localURLs[0], map[string]string{"Origin": "gouri://localhost"}, nil)
	if headLocal200.StatusCode != http.StatusOK ||
		headLocal200.Headers["Accept-Ranges"] != "bytes" ||
		headLocal200.Headers["Content-Length"] != strconv.Itoa(len(mediaPayload)) ||
		headLocal200.Headers["Access-Control-Allow-Origin"] != "gouri://localhost" ||
		len(headLocal200.Data) != 0 {
		t.Fatalf("HEAD local 200 resp = %+v", headLocal200)
	}
	headLocal206 := router.Handle(context.Background(), http.MethodHead, localURLs[0], map[string]string{"Range": "bytes=8-23", "Origin": "gouri://localhost"}, nil)
	if headLocal206.StatusCode != http.StatusPartialContent ||
		headLocal206.Headers["Content-Range"] != "bytes 8-23/64" ||
		headLocal206.Headers["Content-Length"] != "16" ||
		headLocal206.Headers["Accept-Ranges"] != "bytes" ||
		headLocal206.Headers["Access-Control-Allow-Origin"] != "gouri://localhost" ||
		len(headLocal206.Data) != 0 {
		t.Fatalf("HEAD local 206 resp = %+v", headLocal206)
	}
	headEmb200 := router.Handle(context.Background(), http.MethodHead, "gouri://localhost/audio/sample.mp3", nil, nil)
	if headEmb200.StatusCode != http.StatusOK ||
		headEmb200.Headers["Accept-Ranges"] != "bytes" ||
		headEmb200.Headers["Content-Length"] != strconv.Itoa(len(embeddedAudio)) ||
		headEmb200.Headers["Access-Control-Allow-Origin"] != "" ||
		len(headEmb200.Data) != 0 {
		t.Fatalf("HEAD embedded 200 resp = %+v", headEmb200)
	}
	headEmb206 := router.Handle(context.Background(), http.MethodHead, "gouri://localhost/audio/sample.mp3", map[string]string{"Range": "bytes=4-13"}, nil)
	if headEmb206.StatusCode != http.StatusPartialContent ||
		headEmb206.Headers["Content-Range"] != "bytes 4-13/37" ||
		headEmb206.Headers["Content-Length"] != "10" ||
		headEmb206.Headers["Accept-Ranges"] != "bytes" ||
		headEmb206.Headers["Access-Control-Allow-Origin"] != "" ||
		len(headEmb206.Data) != 0 {
		t.Fatalf("HEAD embedded 206 resp = %+v", headEmb206)
	}
	headEmb416 := router.Handle(context.Background(), http.MethodHead, "gouri://localhost/audio/sample.mp3", map[string]string{"Range": "bytes=100-200"}, nil)
	if headEmb416.StatusCode != http.StatusRequestedRangeNotSatisfiable ||
		headEmb416.Headers["Content-Range"] != "bytes */37" ||
		headEmb416.Headers["Accept-Ranges"] != "bytes" ||
		headEmb416.Headers["Access-Control-Allow-Origin"] != "" ||
		len(headEmb416.Data) != 0 {
		t.Fatalf("HEAD embedded 416 resp = %+v", headEmb416)
	}
}

func TestDetectMIMEStandardMediaImageFontTypes(t *testing.T) {
	want := map[string]string{
		".mp4":   "video/mp4",
		".m4v":   "video/mp4",
		".mov":   "video/quicktime",
		".webm":  "video/webm",
		".mp3":   "audio/mpeg",
		".wav":   "audio/wav",
		".m4a":   "audio/mp4",
		".aac":   "audio/aac",
		".ogg":   "audio/ogg",
		".flac":  "audio/flac",
		".png":   "image/png",
		".jpg":   "image/jpeg",
		".jpeg":  "image/jpeg",
		".webp":  "image/webp",
		".gif":   "image/gif",
		".svg":   "image/svg+xml",
		".avif":  "image/avif",
		".wasm":  "application/wasm",
		".woff2": "font/woff2",
	}
	for ext, wantMIME := range want {
		if got := protocol.DetectMIME("asset"+ext, nil); got != wantMIME {
			t.Errorf("DetectMIME(%q) = %q, want %q", "asset"+ext, got, wantMIME)
		}
	}
}

func TestRouter_NewFromConfigAutoAttachesCSPWithCustomFSAssetProvider(t *testing.T) {
	t.Parallel()
	const wantCSP = "default-src 'self' gouri: 'unsafe-inline'; connect-src 'self' gouri: 'unsafe-inline' ipc: http://ipc.localhost"
	cfg := core.Config{
		App: core.AppConfig{
			Security: core.SecurityConfig{
				CSP: "default-src 'self' gouri: 'unsafe-inline'",
			},
		},
	}
	assets := fstest.MapFS{
		"index.html": {Data: []byte("<html><body>hello</body></html>")},
		"app.js":     {Data: []byte("console.log(1)")},
	}

	// Custom NewFSAssetProvider passed via WithAssetProvider without WithHeaders must still get CSP on HTML.
	router, err := protocol.NewFromConfig(cfg, false, nil, protocol.WithAssetProvider(protocol.NewFSAssetProvider(assets)))
	if err != nil {
		t.Fatalf("NewFromConfig() error: %v", err)
	}
	htmlResp := router.HandleURL(context.Background(), "gouri://localhost/")
	if htmlResp.Headers["Content-Security-Policy"] != wantCSP {
		t.Fatalf("expected CSP %q on HTML response, got %q", wantCSP, htmlResp.Headers["Content-Security-Policy"])
	}
	jsResp := router.HandleURL(context.Background(), "gouri://localhost/app.js")
	if got := jsResp.Headers["Content-Security-Policy"]; got != "" {
		t.Fatalf("did not expect CSP header injected onto non-HTML asset, got %q", got)
	}
}

// fromOwnPage returns the headers of a request the injected script sends.
func fromOwnPage() map[string]string {
	return map[string]string{"Origin": "gouri://localhost", ipc.HeaderIPCInvokeKey: invokekey.Value()}
}

func TestRouter_IPCResponseStoreOneShot(t *testing.T) {
	t.Parallel()
	store := ipc.NewResponseStore()
	router := protocol.NewRouter(protocol.WithIPCResponseStore(store))
	if router.IPCResponses() != store {
		t.Fatal("IPCResponses() did not return configured store")
	}

	tok, ok := store.Put(ipc.ResponseEntry{
		Data:        []byte(`{"items":[1,2,3]}`),
		ContentType: "application/json; charset=utf-8",
		OK:          true,
	})
	if !ok {
		t.Fatal("store.Put failed")
	}

	resp := router.Handle(context.Background(), http.MethodPost, "gouri://__ipc_res__/"+tok, fromOwnPage(), nil)
	if resp.StatusCode != http.StatusOK || string(resp.Data) != `{"items":[1,2,3]}` {
		t.Fatalf("first HandleURL = (%d, %q), want (200, JSON)", resp.StatusCode, string(resp.Data))
	}
	if resp.Headers["Cache-Control"] != "no-store" || resp.Headers["Access-Control-Allow-Origin"] != "gouri://localhost" {
		t.Fatalf("unexpected headers: %+v", resp.Headers)
	}

	// One-shot: second fetch returns 404.
	replay := router.Handle(context.Background(), http.MethodPost, "gouri://localhost/__ipc_res__/"+tok, fromOwnPage(), nil)
	if replay.StatusCode != http.StatusNotFound {
		t.Fatalf("replay HandleURL status = %d, want 404", replay.StatusCode)
	}
}

func TestRouter_DirectIPCHandlerAndRawIPC(t *testing.T) {
	t.Parallel()

	ipcRouter := ipc.NewRouter()
	ipcRouter.SetPolicy(&ipc.IPCPolicy{
		Rules: []ipc.CapabilityRule{
			{
				ID:              "main-direct",
				Windows:         []string{"main"},
				AllowedOrigins:  []string{"gouri://localhost"},
				AllowedCommands: []string{"echo_raw", "bin_cmd"},
				DeniedCommands:  []string{"blocked_cmd"},
			},
		},
	})
	ipcRouter.Bind("echo_raw", func(ctx context.Context, args json.RawMessage) (any, error) {
		return json.RawMessage(`{"ok":true,"echo":` + string(args) + `}`), nil
	})
	ipcRouter.Bind("bin_cmd", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return ipc.NewRawBinary([]byte{1, 2, 3, 4}, "application/octet-stream"), nil
	})
	ipcRouter.Bind("blocked_cmd", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return "secret", nil
	})

	pRouter := protocol.NewRouter(protocol.WithIPCRouter(ipcRouter))
	ctx := ipc.WithNativeWindowLabel(context.Background(), "main")
	ctx = ipc.WithOrigin(ctx, "gouri://localhost")
	ctx = ipc.WithPageURL(ctx, "gouri://localhost/")

	resp := pRouter.Handle(ctx, http.MethodPost, "gouri://localhost/__ipc__/echo_raw?id=r1&w=main", fromOwnPage(), []byte(`{"n":7}`))
	if resp.StatusCode != http.StatusOK || resp.Headers[ipc.HeaderIPCStatus] != "ok" || string(resp.Data) != `{"ok":true,"echo":{"n":7}}` {
		t.Fatalf("echo_raw response mismatch: status=%d hdrs=%+v body=%q", resp.StatusCode, resp.Headers, string(resp.Data))
	}

	binResp := pRouter.Handle(ctx, http.MethodPost, "http://gouri.localhost/__ipc__/bin_cmd", fromOwnPage(), nil)
	if binResp.StatusCode != http.StatusOK || binResp.Headers[ipc.HeaderIPCBinary] != "1" || !bytes.Equal(binResp.Data, []byte{1, 2, 3, 4}) {
		t.Fatalf("bin_cmd response mismatch: status=%d hdrs=%+v body=%x", binResp.StatusCode, binResp.Headers, binResp.Data)
	}

	denied := pRouter.Handle(ctx, http.MethodPost, "gouri://localhost/__ipc__/blocked_cmd", fromOwnPage(), nil)
	if denied.Headers[ipc.HeaderIPCStatus] != "err" || !strings.Contains(string(denied.Data), ipc.ErrCodePermissionDenied) {
		t.Fatalf("blocked_cmd expected ERR_PERMISSION_DENIED, got hdrs=%+v body=%q", denied.Headers, string(denied.Data))
	}

	rawRouter := protocol.NewRouter(protocol.WithRawIPCHandler(func(_ context.Context, cmd string, _ json.RawMessage) ipc.RawIPCResponse {
		return ipc.RawIPCResponse{OK: true, Data: []byte(`{"cmd":"` + cmd + `"}`)}
	}))
	rawResp := rawRouter.Handle(ctx, http.MethodPost, "gouri://__ipc__/ping", fromOwnPage(), nil)
	if rawResp.StatusCode != http.StatusOK || rawResp.Headers[ipc.HeaderIPCStatus] != "ok" || string(rawResp.Data) != `{"cmd":"ping"}` {
		t.Fatalf("WithRawIPCHandler mismatch: status=%d hdrs=%+v body=%q", rawResp.StatusCode, rawResp.Headers, string(rawResp.Data))
	}
}

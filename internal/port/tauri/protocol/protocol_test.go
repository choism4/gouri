// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Unit tests, upstream tests, edge-case tests (including >4 GiB sparse file,
// shrinking file, magic buffer boundary, and invalid UTF-8 decoding), and
// unmodified-crate fixture replay tests for internal/port/tauri/protocol.

package protocol_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/protocol"
)

func TestEncodeURIComponentUpstream(t *testing.T) {
	input := "aZ09-_.!~*'() /\\?#&%+é"
	want := "aZ09-_.!~*'()%20%2F%5C%3F%23%26%25%2B%C3%A9"
	if got := protocol.EncodeURIComponent(input); got != want {
		t.Fatalf("EncodeURIComponent(%q) = %q, want %q", input, got, want)
	}
}

func TestOrigin(t *testing.T) {
	cases := []struct {
		scheme             string
		useHTTPS           bool
		isWindowsOrAndroid bool
		want               string
	}{
		{"tauri", false, false, "tauri://localhost"},
		{"tauri", true, false, "tauri://localhost"},
		{"tauri", false, true, "http://tauri.localhost"},
		{"tauri", true, true, "https://tauri.localhost"},
		{"asset", true, true, "https://asset.localhost"},
		{"asset", false, false, "asset://localhost"},
	}
	for _, c := range cases {
		if got := protocol.Origin(c.scheme, c.useHTTPS, c.isWindowsOrAndroid); got != c.want {
			t.Fatalf("Origin(%q, %v, %v) = %q, want %q", c.scheme, c.useHTTPS, c.isWindowsOrAndroid, got, c.want)
		}
	}
}

type stubTauriProvider struct {
	secHeaders []protocol.Header
	assets     map[string]protocol.TauriAsset
	errs       map[string]error
	lastPath   string
	lastHTTPS  bool
}

func (p *stubTauriProvider) ConfiguredSecurityHeaders() []protocol.Header {
	return p.secHeaders
}

func (p *stubTauriProvider) GetAsset(path string, useHTTPS bool) (protocol.TauriAsset, error) {
	p.lastPath = path
	p.lastHTTPS = useHTTPS
	if err, ok := p.errs[path]; ok {
		return protocol.TauriAsset{}, err
	}
	if a, ok := p.assets[path]; ok {
		return a, nil
	}
	return protocol.TauriAsset{}, errors.New("asset not found: " + path)
}

func TestGetTauriResponse(t *testing.T) {
	csp := "default-src 'self'"
	prov := &stubTauriProvider{
		secHeaders: []protocol.Header{{Name: "X-Sec", Value: "1"}},
		assets: map[string]protocol.TauriAsset{
			"/index.html": {Bytes: []byte("<h1>hi</h1>"), MimeType: "text/html", CSPHeader: &csp},
			"":            {Bytes: []byte("empty-prefix"), MimeType: "text/plain"},
		},
		errs: map[string]error{
			"/boom": errors.New("disk failure"),
		},
	}

	// Normal request with query and fragment stripped when proxyDevServer=false.
	resp := protocol.GetTauriResponse(prov, "http://tauri.localhost", false, func(req protocol.Request, r *protocol.Response) {
		r.SetHeader("x-hook", "yes")
	}, protocol.Request{URI: "tauri://localhost/index.html?a=1#frag", Scheme: "https"})
	if prov.lastPath != "/index.html" || !prov.lastHTTPS {
		t.Fatalf("GetAsset called with (%q, %v), want (/index.html, true)", prov.lastPath, prov.lastHTTPS)
	}
	if resp.Status != 200 || string(resp.Body) != "<h1>hi</h1>" {
		t.Fatalf("unexpected resp: %+v", resp)
	}
	if v, ok := resp.GetHeader("Content-Security-Policy"); !ok || v != csp {
		t.Fatalf("missing/wrong CSP header: %q %v", v, ok)
	}
	if v, ok := resp.GetHeader("x-hook"); !ok || v != "yes" {
		t.Fatalf("hook did not run: %+v", resp.Headers)
	}

	// proxyDevServer=true keeps query/fragment.
	_ = protocol.GetTauriResponse(prov, "http://tauri.localhost", true, nil, protocol.Request{
		URI:    "tauri://localhost/index.html?a=1#frag",
		Scheme: "http",
	})
	if prov.lastPath != "/index.html?a=1#frag" || prov.lastHTTPS {
		t.Fatalf("proxyDevServer=true passed (%q, %v)", prov.lastPath, prov.lastHTTPS)
	}

	// Missing tauri://localhost prefix passes "".
	resp = protocol.GetTauriResponse(prov, "http://tauri.localhost", false, nil, protocol.Request{
		URI:    "https://tauri.localhost/index.html",
		Scheme: "https",
	})
	if prov.lastPath != "" || resp.Status != 200 || string(resp.Body) != "empty-prefix" {
		t.Fatalf("missing prefix quirk mismatch: path=%q resp=%+v", prov.lastPath, resp)
	}

	// Error response -> 500 text/plain with CORS header.
	resp = protocol.GetTauriResponse(prov, "http://tauri.localhost", false, nil, protocol.Request{
		URI: "tauri://localhost/boom",
	})
	wantHdrs := []protocol.Header{
		{Name: "content-type", Value: "text/plain"},
		{Name: "Access-Control-Allow-Origin", Value: "http://tauri.localhost"},
	}
	if resp.Status != 500 || !reflect.DeepEqual(resp.Headers, wantHdrs) || string(resp.Body) != "disk failure" {
		t.Fatalf("error resp mismatch: %+v", resp)
	}
}

type stubScope struct {
	unsafeFn  func(string) bool
	allowedFn func(string) bool
}

func (s stubScope) SafePath(decodedPath string) (string, error) {
	if s.unsafeFn != nil && s.unsafeFn(decodedPath) {
		return "", errors.New("unsafe path")
	}
	if decodedPath == "" || strings.Contains(decodedPath, "UNSAFE_SENTINEL") {
		return "", errors.New("unsafe path")
	}
	cleaned := filepath.Clean(decodedPath)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) || strings.Contains(decodedPath, "/../") || strings.HasSuffix(decodedPath, "/..") || strings.HasPrefix(decodedPath, "../") {
		return "", errors.New("parent dir not allowed")
	}
	return decodedPath, nil
}

func (s stubScope) IsAllowed(safePath string) bool {
	if s.allowedFn != nil {
		return s.allowedFn(safePath)
	}
	return !strings.Contains(safePath, "DENIED_SENTINEL")
}

type stubMime struct{}

func (stubMime) Parse(magic []byte, _ string) string {
	return "application/x-stub;len=" + strconvItoa(len(magic))
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

type osAssetFS struct{}

func (osAssetFS) Open(safePath string) (protocol.AssetFile, error) {
	f, err := os.Open(safePath)
	if err != nil {
		return nil, err
	}
	return osAssetFile{f}, nil
}

type osAssetFile struct{ *os.File }

func (f osAssetFile) Size() (uint64, error) {
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return uint64(st.Size()), nil
}

// shrinkingFile reports a larger Size() than the bytes actually returned by Read().
type shrinkingFile struct {
	reportedSize uint64
	data         *bytes.Reader
	reads        int
}

func (f *shrinkingFile) Size() (uint64, error)                  { return f.reportedSize, nil }
func (f *shrinkingFile) Seek(off int64, w int) (int64, error)   { return f.data.Seek(off, w) }
func (f *shrinkingFile) Read(p []byte) (int, error)             { f.reads++; return f.data.Read(p) }
func (f *shrinkingFile) Close() error                           { return nil }

type singleFileFS struct{ f protocol.AssetFile }

func (s singleFileFS) Open(string) (protocol.AssetFile, error) { return s.f, nil }

type errFS struct{ err error }

func (e errFS) Open(string) (protocol.AssetFile, error) { return nil, e.err }

func TestAssetUTF8LossyMaximalSubpart(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"/a%E2%82", "a\uFFFD"},
		{"/a%E2%82b", "a\uFFFDb"},
		{"/a%F0%90%80b", "a\uFFFDb"},
		{"/a%C0%AFb", "a\uFFFD\uFFFDb"},
		{"/a%ED%A0%80b", "a\uFFFD\uFFFD\uFFFDb"},
		{"/a%F4%90%80%80b", "a\uFFFD\uFFFD\uFFFD\uFFFDb"},
		{"/a%FF%FEb", "a\uFFFD\uFFFDb"},
		{"/a%E2%82%ACb", "a€b"},
	}
	for _, c := range cases {
		var gotPath string
		_ = protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: c.in}, protocol.AssetOptions{
			WindowOrigin: "http://tauri.localhost",
			Scope: stubScope{unsafeFn: func(p string) bool {
				gotPath = p
				return true
			}},
			Mime: stubMime{},
			FS:   errFS{fs.ErrNotExist},
		})
		if gotPath != c.want {
			t.Fatalf("percentDecodeLossy(%q) = %q (%x), want %q (%x)", c.in, gotPath, []byte(gotPath), c.want, []byte(c.want))
		}
	}
}

func TestAssetEdgeCases(t *testing.T) {
	dir := t.TempDir()

	// Shrinking file: metadata says 10000, actual content is 50 bytes.
	sf := &shrinkingFile{reportedSize: 10000, data: bytes.NewReader(bytes.Repeat([]byte("S"), 50))}
	resp := protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/shrink.bin"}, protocol.AssetOptions{
		WindowOrigin: "http://tauri.localhost",
		Scope:        stubScope{},
		Mime:         stubMime{},
		FS:           singleFileFS{sf},
	})
	if resp.Status != 200 || len(resp.Body) != 50 {
		t.Fatalf("shrinking file status=%d bodyLen=%d", resp.Status, len(resp.Body))
	}
	if cl, _ := resp.GetHeader("content-length"); cl != "10000" {
		t.Fatalf("shrinking file content-length=%q, want 10000 (upstream quirk)", cl)
	}

	// Magic buffer reuse: len=8191 reuses magicBuf (1 read), len=8192 reads twice.
	f8191 := &shrinkingFile{reportedSize: 8191, data: bytes.NewReader(bytes.Repeat([]byte("A"), 8191))}
	_ = protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/a"}, protocol.AssetOptions{
		WindowOrigin: "http://tauri.localhost", Scope: stubScope{}, Mime: stubMime{}, FS: singleFileFS{f8191},
	})
	reads8191 := f8191.reads
	f8192 := &shrinkingFile{reportedSize: 8192, data: bytes.NewReader(bytes.Repeat([]byte("A"), 8192))}
	_ = protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/b"}, protocol.AssetOptions{
		WindowOrigin: "http://tauri.localhost", Scope: stubScope{}, Mime: stubMime{}, FS: singleFileFS{f8192},
	})
	if reads8192 := f8192.reads; reads8192 <= reads8191 {
		t.Fatalf("expected len=8192 to perform extra read (8191=%d, 8192=%d)", reads8191, reads8192)
	}

	// Permission denied -> 403.
	resp = protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/secret"}, protocol.AssetOptions{
		WindowOrigin: "http://tauri.localhost", Scope: stubScope{}, Mime: stubMime{}, FS: errFS{fs.ErrPermission},
	})
	if resp.Status != 403 {
		t.Fatalf("permission denied status=%d, want 403", resp.Status)
	}

	// randomBoundary length and alphabet check on real multipart response.
	p := filepath.Join(dir, "multi.bin")
	if err := os.WriteFile(p, bytes.Repeat([]byte("a"), 1000), 0o600); err != nil {
		t.Fatal(err)
	}
	resp = protocol.GetAssetResponse(protocol.Request{
		Method:  "GET",
		Path:    "/" + p,
		Headers: []protocol.Header{{Name: "range", Value: "bytes=0-9, 20-29"}},
	}, protocol.AssetOptions{
		WindowOrigin: "http://tauri.localhost",
		Scope:        stubScope{},
		Mime:         stubMime{},
		FS:           osAssetFS{},
	})
	if resp.Status != 206 {
		t.Fatalf("multi-range status=%d, want 206", resp.Status)
	}
	ct, _ := resp.GetHeader("content-type")
	boundary, ok := strings.CutPrefix(ct, "multipart/byteranges; boundary=")
	if !ok || len(boundary) < 30 || len(boundary) > 60 {
		t.Fatalf("unexpected multipart boundary: %q", ct)
	}
	for i := 0; i < len(boundary); i++ {
		c := boundary[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			t.Fatalf("boundary contains non-lowercase-hex char: %q", boundary)
		}
	}
	if !bytes.HasSuffix(resp.Body, []byte("\r\n--"+boundary+"--\r\n")) {
		t.Fatalf("multipart body missing closing boundary")
	}
}

func TestAssetSparseOver4GiB(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sparse4g.bin")
	const sparseLen int64 = (1 << 32) + 8192
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("START-MARKER-0123456789")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek((1<<32)-16, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("CROSS-4G-BOUNDARY-MARKER-ABCDEF")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(sparseLen-16, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("END-OF-SPARSE-4G")); err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(sparseLen); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	opts := protocol.AssetOptions{
		WindowOrigin: "http://tauri.localhost",
		Scope:        stubScope{},
		Mime:         stubMime{},
		FS:           osAssetFS{},
	}
	// Open range from 0 is capped at AssetMaxLen (1000 * 1024).
	resp := protocol.GetAssetResponse(protocol.Request{
		Method:  "GET",
		Path:    "/" + p,
		Headers: []protocol.Header{{Name: "range", Value: "bytes=0-"}},
	}, opts)
	if resp.Status != 206 || uint64(len(resp.Body)) != protocol.AssetMaxLen {
		t.Fatalf("open range on >4GiB status=%d len=%d", resp.Status, len(resp.Body))
	}
	if cr, _ := resp.GetHeader("content-range"); cr != "bytes 0-1023999/4294975488" {
		t.Fatalf("content-range=%q", cr)
	}
	// Range crossing 4 GiB boundary.
	resp = protocol.GetAssetResponse(protocol.Request{
		Method:  "GET",
		Path:    "/" + p,
		Headers: []protocol.Header{{Name: "range", Value: "bytes=4294967280-4294967310"}},
	}, opts)
	if resp.Status != 206 || string(resp.Body) != "CROSS-4G-BOUNDARY-MARKER-ABCDEF" {
		t.Fatalf("cross-4G status=%d body=%q", resp.Status, string(resp.Body))
	}
	// Beyond end -> 416 with only content-range.
	resp = protocol.GetAssetResponse(protocol.Request{
		Method:  "GET",
		Path:    "/" + p,
		Headers: []protocol.Header{{Name: "range", Value: "bytes=4294975488-"}},
	}, opts)
	wantHdr := []protocol.Header{{Name: "content-range", Value: "bytes */4294975488"}}
	if resp.Status != 416 || !reflect.DeepEqual(resp.Headers, wantHdr) || len(resp.Body) != 0 {
		t.Fatalf("beyond-4G resp=%+v", resp)
	}
}

type stubIsoProvider struct {
	secHeaders []protocol.Header
	assets     map[string][]byte
	cspOut     string
	lastBase   string
}

func (p *stubIsoProvider) ConfiguredSecurityHeaders() []protocol.Header { return p.secHeaders }
func (p *stubIsoProvider) GetAsset(key string) ([]byte, bool) {
	b, ok := p.assets[key]
	return b, ok
}
func (p *stubIsoProvider) SetCSP(html string, base string) (string, string) {
	p.lastBase = base
	if p.cspOut != "" {
		return html, p.cspOut
	}
	return html, base
}
func (p *stubIsoProvider) RenderTemplate(html string, key [32]byte, origin string) (string, error) {
	if strings.Contains(html, "RENDER_ERROR") {
		return "", errors.New("forced render error")
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode("RENDERED[" + origin + ";len=" + strconvItoa(len(key)) + "]" + html)
	raw := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	// Match serialize_to_javascript::Serialized with default options.
	var b strings.Builder
	b.WriteString("JSON.parse('")
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' || raw[i] == '\'' {
			b.WriteByte('\\')
		}
		b.WriteByte(raw[i])
	}
	b.WriteString("')")
	return b.String(), nil
}

func TestProtocolModFixture(t *testing.T) {
	const expectedRows = 391
	f, err := os.Open("testdata/protocol_mod.jsonl.gz")
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	defer gz.Close()

	type row struct {
		Kind   string `json:"kind"`
		In     string `json:"in"`
		Scheme string `json:"scheme"`
		HTTPS  bool   `json:"https"`
		Out    string `json:"out"`
	}
	sc := bufio.NewScanner(gz)
	n := 0
	for sc.Scan() {
		var r row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("row %d: %v", n, err)
		}
		switch r.Kind {
		case "encode":
			if got := protocol.EncodeURIComponent(r.In); got != r.Out {
				t.Fatalf("row %d EncodeURIComponent(%q)=%q want=%q", n, r.In, got, r.Out)
			}
		case "origin":
			// Upstream fixture ran on macOS (isWindowsOrAndroid = false).
			if got := protocol.Origin(r.Scheme, r.HTTPS, false); got != r.Out {
				t.Fatalf("row %d Origin(%q, %v)=%q want=%q", n, r.Scheme, r.HTTPS, got, r.Out)
			}
		default:
			t.Fatalf("row %d unknown kind %q", n, r.Kind)
		}
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n != expectedRows {
		t.Fatalf("protocol_mod rows: got %d, want %d", n, expectedRows)
	}
}

func TestProtocolTauriFixture(t *testing.T) {
	const expectedRows = 104
	f, err := os.Open("testdata/protocol_tauri.jsonl.gz")
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	defer gz.Close()

	type row struct {
		URI       string      `json:"uri"`
		HdrMode   uint8       `json:"hdr_mode"`
		CSP       bool        `json:"csp"`
		Hook      bool        `json:"hook"`
		AssetCall []any       `json:"asset_call"`
		Status    int         `json:"status"`
		Headers   [][2]string `json:"headers"`
		Body      string      `json:"body"`
	}
	sc := bufio.NewScanner(gz)
	n := 0
	for sc.Scan() {
		var r row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("row %d: %v", n, err)
		}
		var secHdrs []protocol.Header
		if r.HdrMode == 1 {
			secHdrs = []protocol.Header{{Name: "X-Custom", Value: "1"}, {Name: "X-Second", Value: "two"}}
		}
		var cspPtr *string
		if r.CSP {
			s := "default-src 'self'"
			cspPtr = &s
		}
		assets := map[string]protocol.TauriAsset{}
		for _, p := range []string{"/", "/index.html", "/a%20b/c.js", "/../secret", ""} {
			assets[p] = protocol.TauriAsset{Bytes: []byte("body:" + p), MimeType: "text/html", CSPHeader: cspPtr}
		}
		prov := &stubTauriProvider{secHeaders: secHdrs, assets: assets}
		var hook protocol.WebResourceRequestHandler
		if r.Hook {
			hook = func(_ protocol.Request, resp *protocol.Response) {
				resp.SetHeader("x-hook", "yes")
			}
		}
		scheme := ""
		if i := strings.Index(r.URI, "://"); i > 0 {
			scheme = r.URI[:i]
		}
		uri := r.URI
		// Rust's http::Uri::to_string() appends "/" to an authority-only URI like "tauri://localhost".
		if i := strings.Index(uri, "://"); i >= 0 && !strings.ContainsRune(uri[i+3:], '/') {
			uri += "/"
		}
		resp := protocol.GetTauriResponse(prov, "http://tauri.localhost", false, hook, protocol.Request{URI: uri, Scheme: scheme})
		if resp.Status != r.Status || string(resp.Body) != r.Body {
			t.Fatalf("row %d (%s) status/body got=(%d,%q) want=(%d,%q)", n, r.URI, resp.Status, resp.Body, r.Status, r.Body)
		}
		if len(r.AssetCall) == 2 {
			if prov.lastPath != r.AssetCall[0].(string) || prov.lastHTTPS != r.AssetCall[1].(bool) {
				t.Fatalf("row %d asset_call got=(%q,%v) want=%v", n, prov.lastPath, prov.lastHTTPS, r.AssetCall)
			}
		}
		assertHeadersMatch(t, n, resp.Headers, r.Headers)
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n != expectedRows {
		t.Fatalf("protocol_tauri rows: got %d, want %d", n, expectedRows)
	}
}

func TestProtocolIsolationFixture(t *testing.T) {
	const expectedRows = 336
	f, err := os.Open("testdata/protocol_isolation.jsonl.gz")
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	defer gz.Close()

	type row struct {
		URI       string      `json:"uri"`
		AssetMode uint8       `json:"asset_mode"`
		HTTPS     bool        `json:"https"`
		HdrMode   uint8       `json:"hdr_mode"`
		BaseCSP   *string     `json:"base_csp"`
		Status    int         `json:"status"`
		Headers   [][2]string `json:"headers"`
		Body      string      `json:"body"`
	}
	sc := bufio.NewScanner(gz)
	n := 0
	for sc.Scan() {
		var r row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("row %d: %v", n, err)
		}
		var secHdrs []protocol.Header
		if r.HdrMode == 1 {
			secHdrs = []protocol.Header{{Name: "X-Iso", Value: "ok"}}
		}
		assets := map[string][]byte{}
		if r.AssetMode == 0 {
			assets["index.html"] = []byte("<html>ok</html>")
		} else if r.AssetMode == 2 {
			assets["index.html"] = []byte("RENDER_ERROR")
		}
		prov := &stubIsoProvider{secHeaders: secHdrs, assets: assets, cspOut: "default-src 'none'; frame-src test"}
		if r.AssetMode == 2 {
			prov.cspOut = "RENDER_ERROR"
		}
		path := extractURIPath(r.URI)
		var key [32]byte
		for i := range key {
			key[i] = 0x42
		}
		resp := protocol.GetIsolationResponse(prov, "tauri", key, "http://tauri.localhost", r.HTTPS, false, protocol.Request{Path: path})
		if resp.Status != r.Status || string(resp.Body) != r.Body {
			t.Fatalf("row %d (%s mode=%d) status/body got=(%d,%q) want=(%d,%q)", n, r.URI, r.AssetMode, resp.Status, resp.Body, r.Status, r.Body)
		}
		if r.BaseCSP != nil && prov.lastBase != *r.BaseCSP {
			t.Fatalf("row %d base_csp got=%q want=%q", n, prov.lastBase, *r.BaseCSP)
		}
		assertHeadersMatch(t, n, resp.Headers, r.Headers)
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n != expectedRows {
		t.Fatalf("protocol_isolation rows: got %d, want %d", n, expectedRows)
	}
}

func TestProtocolAssetFixture(t *testing.T) {
	const expectedRows = 647
	f, err := os.Open("testdata/protocol_asset.jsonl.gz")
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	defer gz.Close()

	dir := t.TempDir()
	makePattern := func(n int) []byte {
		b := make([]byte, n)
		for i := 0; i < n; i++ {
			b[i] = byte((i*31 + 7) & 0xFF)
		}
		return b
	}
	mustWrite := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	subDir := filepath.Join(dir, "subdir")
	if err := os.MkdirAll(subDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sparsePath := filepath.Join(dir, "sparse_4g.bin")
	const sparseLen int64 = (1 << 32) + 8192
	{
		sf, err := os.Create(sparsePath)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = sf.Write([]byte("START-MARKER-0123456789"))
		_, _ = sf.Seek((1<<32)-16, io.SeekStart)
		_, _ = sf.Write([]byte("CROSS-4G-BOUNDARY-MARKER-ABCDEF"))
		_, _ = sf.Seek(sparseLen-16, io.SeekStart)
		_, _ = sf.Write([]byte("END-OF-SPARSE-4G"))
		if err := sf.Truncate(sparseLen); err != nil {
			t.Fatal(err)
		}
		_ = sf.Close()
	}
	paths := map[string]string{
		"empty":     mustWrite("empty.bin", nil),
		"f100":      mustWrite("f100.bin", makePattern(100)),
		"f8191":     mustWrite("f8191.bin", makePattern(8191)),
		"f8192":     mustWrite("f8192.bin", makePattern(8192)),
		"f8193":     mustWrite("f8193.bin", makePattern(8193)),
		"fmax":      mustWrite("fmax.bin", makePattern(1_024_000)),
		"fover":     mustWrite("fover.bin", makePattern(1_024_050)),
		"fbig":      mustWrite("fbig.bin", makePattern(2_500_000)),
		"sparse_4g": sparsePath,
		"dir":       subDir,
		"missing":   filepath.Join(dir, "does_not_exist.bin"),
		"denied":    filepath.Join(dir, "DENIED_SENTINEL.bin"),
		"unsafe":    filepath.Join(dir, "UNSAFE_SENTINEL.bin"),
		"dotdot":    dir + "/sub/../f100.bin",
		"empty_uri": "",
	}
	opts := protocol.AssetOptions{
		WindowOrigin: "http://tauri.localhost",
		Scope:        stubScope{},
		Mime:         stubMime{},
		FS:           osAssetFS{},
		Boundary:     func() (string, error) { return "<BOUNDARY>", nil },
	}

	type row struct {
		File       string      `json:"file"`
		Method     string      `json:"method"`
		RangeHex   *string     `json:"range_hex"`
		Status     int         `json:"status"`
		Headers    [][2]string `json:"headers"`
		BoundaryOK bool        `json:"boundary_ok"`
		BodyLen    int         `json:"body_len"`
		BodySHA256 string      `json:"body_sha256"`
	}
	sc := bufio.NewScanner(gz)
	n := 0
	for sc.Scan() {
		var r row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("row %d: %v", n, err)
		}
		if !r.BoundaryOK {
			t.Fatalf("row %d upstream boundary invalid", n)
		}
		var reqPath string
		if rawEnc, ok := strings.CutPrefix(r.File, "enc:"); ok {
			reqPath = "/" + rawEnc
		} else if p, ok := paths[r.File]; ok {
			if p != "" {
				reqPath = "/" + p
			}
		} else {
			t.Fatalf("row %d unknown file tag %q", n, r.File)
		}
		var hdrs []protocol.Header
		if r.RangeHex != nil {
			raw, err := hex.DecodeString(*r.RangeHex)
			if err != nil {
				t.Fatalf("row %d bad range_hex: %v", n, err)
			}
			hdrs = append(hdrs, protocol.Header{Name: "range", Value: string(raw)})
		}
		resp := protocol.GetAssetResponse(protocol.Request{
			Method:  r.Method,
			Path:    reqPath,
			Headers: hdrs,
		}, opts)
		if resp.Status != r.Status {
			t.Fatalf("row %d (file=%s method=%s range=%v) status=%d want=%d (headers=%v)", n, r.File, r.Method, ptrStr(r.RangeHex), resp.Status, r.Status, resp.Headers)
		}
		assertHeadersMatch(t, n, resp.Headers, r.Headers)
		if r.File == "dir" {
			// Error message wording differs between Go ("read ...: is a directory") and Rust ("Is a directory (os error 21)").
			if !strings.Contains(strings.ToLower(string(resp.Body)), "is a directory") {
				t.Fatalf("row %d (dir) expected 'is a directory' error body, got %q", n, string(resp.Body))
			}
		} else {
			sum := sha256.Sum256(resp.Body)
			gotSHA := hex.EncodeToString(sum[:])
			if len(resp.Body) != r.BodyLen || gotSHA != r.BodySHA256 {
				t.Fatalf("row %d (file=%s method=%s range=%v) body len/sha got=(%d,%s) want=(%d,%s)",
					n, r.File, r.Method, ptrStr(r.RangeHex), len(resp.Body), gotSHA, r.BodyLen, r.BodySHA256)
			}
		}
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n != expectedRows {
		t.Fatalf("protocol_asset rows: got %d, want %d", n, expectedRows)
	}
}

func ptrStr(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func extractURIPath(uri string) string {
	if i := strings.IndexAny(uri, "?#"); i >= 0 {
		uri = uri[:i]
	}
	if i := strings.Index(uri, "://"); i >= 0 {
		rest := uri[i+3:]
		if j := strings.IndexByte(rest, '/'); j >= 0 {
			return rest[j:]
		}
		return ""
	}
	return ""
}

// assertHeadersMatch compares header sets case-insensitively by name (matching http::HeaderMap semantics).
func assertHeadersMatch(t *testing.T, rowIdx int, got []protocol.Header, want [][2]string) {
	t.Helper()
	gotMap := map[string][]string{}
	for _, h := range got {
		k := strings.ToLower(h.Name)
		gotMap[k] = append(gotMap[k], h.Value)
	}
	wantMap := map[string][]string{}
	for _, h := range want {
		k := strings.ToLower(h[0])
		wantMap[k] = append(wantMap[k], h[1])
	}
	if !reflect.DeepEqual(gotMap, wantMap) {
		t.Fatalf("row %d headers mismatch:\n  got:  %v\n  want: %v", rowIdx, gotMap, wantMap)
	}
}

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
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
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

// osAssetFS implements AssetFS using os.Open. On Unix, opening a directory
// succeeds and Read returns EISDIR (500). On Windows, Go's os.Open uses
// FILE_FLAG_BACKUP_SEMANTICS and succeeds on directories (unlike Rust's
// std::fs::File::open), so we explicitly Stat and return fs.ErrPermission on
// Windows to match the AssetFS contract.
type osAssetFS struct{}

func (osAssetFS) Open(safePath string) (protocol.AssetFile, error) {
	if runtime.GOOS == "windows" {
		st, err := os.Stat(safePath)
		if err != nil {
			return nil, err
		}
		if st.IsDir() {
			return nil, fs.ErrPermission
		}
	}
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
	closed       bool
}

func (f *shrinkingFile) Size() (uint64, error)                { return f.reportedSize, nil }
func (f *shrinkingFile) Seek(off int64, w int) (int64, error) { return f.data.Seek(off, w) }
func (f *shrinkingFile) Read(p []byte) (int, error)           { f.reads++; return f.data.Read(p) }
func (f *shrinkingFile) Close() error                         { f.closed = true; return nil }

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

func TestAssetResponsesByTauriVersion(t *testing.T) {
	for _, tc := range []struct {
		version, headBody string
		expose            bool
		missing           int
	}{
		{"2.0.0", "test", false, 500},
		{"2.0.2", "test", false, 500},
		{"2.0.3", "", false, 500},
		{"2.0.4", "", false, 500},
		{"2.0.5", "", true, 500},
		{"2.9.5", "", true, 500},
		{"2.10.0", "", true, 404},
		{"2.13.1", "", true, 404},
		{"", "", true, 404},
	} {
		t.Run(tc.version, func(t *testing.T) {
			base := protocol.AssetOptions{WindowOrigin: "tauri://localhost", Scope: stubScope{}, Mime: stubMime{}}
			opts := base.WithTauriVersion(tc.version)
			file := func() protocol.AssetFS {
				return singleFileFS{&shrinkingFile{reportedSize: 4, data: bytes.NewReader([]byte("test"))}}
			}
			opts.FS = file()
			head := protocol.GetAssetResponse(protocol.Request{Method: "HEAD", Path: "/book"}, opts)
			if n, _ := head.GetHeader("content-length"); head.Status != 200 || string(head.Body) != tc.headBody || n != "4" {
				t.Fatalf("HEAD: %+v", head)
			}
			opts.FS = file()
			req := protocol.Request{Method: "GET", Path: "/book", Headers: []protocol.Header{{Name: "range", Value: "bytes=1-2"}}}
			part := protocol.GetAssetResponse(req, opts)
			if expose, _ := part.GetHeader("access-control-expose-headers"); (expose == "content-range") != tc.expose || part.Status != 206 || string(part.Body) != "es" {
				t.Fatalf("partial response: %+v", part)
			}
			if s, _ := part.GetHeader("content-range"); s != "bytes 1-2/4" {
				t.Fatalf("content range: %q", s)
			}
			opts.FS = errFS{&fs.PathError{Op: "open", Path: "/private/book", Err: syscall.ENOENT}}
			missing := protocol.GetAssetResponse(req, opts)
			if missing.Status != tc.missing || strings.Contains(string(missing.Body), "/private") {
				t.Fatalf("missing: %+v", missing)
			}
			if tc.missing == 500 && !strings.HasSuffix(string(missing.Body), "(os error 2)") {
				t.Fatalf("missing OS error: %q", missing.Body)
			}
			req.Path = "/DENIED_SENTINEL"
			if denied := protocol.GetAssetResponse(req, opts); denied.Status != 403 || len(denied.Body) != 0 {
				t.Fatalf("denied: %+v", denied)
			}
		})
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

// Stub note: the real IsolationJavascriptRuntime leaves HTML intact and
// replaces only template placeholders (e.g. __ORIGIN__ -> JSON.parse('"..."')).
// Because serialize_to_javascript::Serialized has no public raw constructor
// outside the crate, the comparator's stub crate wraps the rendered string in
// Serialized::new; this stub mirrors that fixture format strictly for replay.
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
		if r.File == "dir" {
			// Directory open behavior differs by OS (matching Rust std::fs::File::open):
			// - Unix opens the dir and Read fails with EISDIR (500, text/plain, path stripped).
			// - Windows fails at File::open with PermissionDenied (403, empty body).
			if runtime.GOOS == "windows" {
				if resp.Status != 403 || len(resp.Body) != 0 {
					t.Fatalf("row %d (dir windows) status=%d body=%q, want (403, empty)", n, resp.Status, string(resp.Body))
				}
				assertHeadersMatch(t, n, resp.Headers, [][2]string{{"access-control-allow-origin", "http://tauri.localhost"}})
				n++
				continue
			}
			if resp.Status != r.Status {
				t.Fatalf("row %d (dir unix) status=%d want=%d", n, resp.Status, r.Status)
			}
			assertHeadersMatch(t, n, resp.Headers, r.Headers)
			bodyStr := string(resp.Body)
			if !strings.Contains(strings.ToLower(bodyStr), "is a directory") {
				t.Fatalf("row %d (dir) expected 'is a directory' error body, got %q", n, bodyStr)
			}
			if strings.Contains(bodyStr, dir) {
				t.Fatalf("row %d (dir) 500 error body leaked full directory path: %q", n, bodyStr)
			}
		} else {
			if resp.Status != r.Status {
				t.Fatalf("row %d (file=%s method=%s range=%v) status=%d want=%d (headers=%v)", n, r.File, r.Method, ptrStr(r.RangeHex), resp.Status, r.Status, resp.Headers)
			}
			assertHeadersMatch(t, n, resp.Headers, r.Headers)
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

func TestAssetRangeHeaderToStrRule(t *testing.T) {
	data := bytes.Repeat([]byte("Z"), 52)
	opts := func(d []byte) protocol.AssetOptions {
		return protocol.AssetOptions{
			WindowOrigin: "http://tauri.localhost",
			Scope:        stubScope{},
			Mime:         stubMime{},
			FS:           singleFileFS{&shrinkingFile{reportedSize: uint64(len(d)), data: bytes.NewReader(d)}},
		}
	}
	// HeaderValue::to_str rejects non-ASCII and CTL bytes (except HTAB).
	for _, badRange := range []string{"bytes=0-1é", "bytes=0-1\x7f", "bytes=0-1\n", "\xff\xfe"} {
		resp := protocol.GetAssetResponse(protocol.Request{
			Method:  "GET",
			Path:    "/file.bin",
			Headers: []protocol.Header{{Name: "range", Value: badRange}},
		}, opts(data))
		if resp.Status != 200 || len(resp.Body) != 52 {
			t.Fatalf("Range=%q got status=%d len=%d, want (200, 52)", badRange, resp.Status, len(resp.Body))
		}
	}
	// HTAB (0x09) IS accepted by HeaderValue::to_str and trimmed by http-range.
	resp := protocol.GetAssetResponse(protocol.Request{
		Method:  "GET",
		Path:    "/file.bin",
		Headers: []protocol.Header{{Name: "range", Value: "bytes=\t0-1\t"}},
	}, opts(data))
	if resp.Status != 206 || len(resp.Body) != 2 {
		t.Fatalf("Range with HTAB got status=%d len=%d, want (206, 2)", resp.Status, len(resp.Body))
	}
}

func TestInvalidHeaderValuesRejected(t *testing.T) {
	badVals := []string{"a\nb", "a\rb", "a\x00b", "a\x7fb"}
	for _, bad := range badVals {
		// tauri.rs: configured security header with invalid value -> 500 "failed to parse header value".
		prov := &stubTauriProvider{
			secHeaders: []protocol.Header{{Name: "Access-Control-Allow-Headers", Value: bad}},
			assets:     map[string]protocol.TauriAsset{"/": {Bytes: []byte("ok"), MimeType: "text/html"}},
		}
		resp := protocol.GetTauriResponse(prov, "http://tauri.localhost", false, nil, protocol.Request{URI: "tauri://localhost/"})
		if resp.Status != 500 || string(resp.Body) != "failed to parse header value" {
			t.Fatalf("tauri bad hdr %q got status=%d body=%q", bad, resp.Status, string(resp.Body))
		}
		if _, hasBad := resp.GetHeader("Access-Control-Allow-Headers"); hasBad {
			t.Fatalf("tauri leaked invalid header %q", bad)
		}

		// isolation.rs: invalid security header -> 500 with NO headers and body "failed to get response".
		isoProv := &stubIsoProvider{
			secHeaders: []protocol.Header{{Name: "Access-Control-Allow-Headers", Value: bad}},
			assets:     map[string][]byte{"index.html": []byte("<html></html>")},
		}
		isoResp := protocol.GetIsolationResponse(isoProv, "tauri", [32]byte{}, "http://tauri.localhost", false, false, protocol.Request{Path: "/"})
		if isoResp.Status != 500 || len(isoResp.Headers) != 0 || string(isoResp.Body) != "failed to get response" {
			t.Fatalf("isolation bad hdr %q got status=%d headers=%v body=%q", bad, isoResp.Status, isoResp.Headers, string(isoResp.Body))
		}

		// asset.rs: invalid mime type header value -> 500 "failed to parse header value".
		assetResp := protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/f"}, protocol.AssetOptions{
			WindowOrigin: "http://tauri.localhost",
			Scope:        stubScope{},
			Mime:         fixedMime{bad},
			FS:           singleFileFS{&shrinkingFile{reportedSize: 4, data: bytes.NewReader([]byte("abcd"))}},
		})
		if assetResp.Status != 500 || string(assetResp.Body) != "failed to parse header value" {
			t.Fatalf("asset bad mime %q got status=%d body=%q", bad, assetResp.Status, string(assetResp.Body))
		}
		// asset.rs: invalid windowOrigin omits Access-Control-Allow-Origin from 500 response.
		origResp := protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/f"}, protocol.AssetOptions{
			WindowOrigin: bad,
			Scope:        stubScope{},
			Mime:         stubMime{},
			FS:           singleFileFS{&shrinkingFile{reportedSize: 4, data: bytes.NewReader([]byte("abcd"))}},
		})
		if origResp.Status != 500 || len(origResp.Headers) != 1 || origResp.Headers[0].Name != "content-type" {
			t.Fatalf("asset bad origin %q got %+v", bad, origResp)
		}

		// tauri.rs: invalid windowOrigin -> 500 "failed to parse header value" and omits Access-Control-Allow-Origin.
		tOrigResp := protocol.GetTauriResponse(&stubTauriProvider{
			assets: map[string]protocol.TauriAsset{"/": {Bytes: []byte("ok"), MimeType: "text/html"}},
		}, bad, false, nil, protocol.Request{URI: "tauri://localhost/"})
		if tOrigResp.Status != 500 || string(tOrigResp.Body) != "failed to parse header value" || len(tOrigResp.Headers) != 1 || tOrigResp.Headers[0].Name != "content-type" {
			t.Fatalf("tauri bad origin %q got %+v", bad, tOrigResp)
		}

		// tauri.rs: invalid asset MIME type -> 500 "failed to parse header value".
		tMimeResp := protocol.GetTauriResponse(&stubTauriProvider{
			assets: map[string]protocol.TauriAsset{"/": {Bytes: []byte("ok"), MimeType: bad}},
		}, "http://tauri.localhost", false, nil, protocol.Request{URI: "tauri://localhost/"})
		if tMimeResp.Status != 500 || string(tMimeResp.Body) != "failed to parse header value" {
			t.Fatalf("tauri bad mime %q got %+v", bad, tMimeResp)
		}

		// tauri.rs: invalid asset CSP header -> 500 "failed to parse header value".
		badCSP := bad
		tCSPResp := protocol.GetTauriResponse(&stubTauriProvider{
			assets: map[string]protocol.TauriAsset{"/": {Bytes: []byte("ok"), MimeType: "text/html", CSPHeader: &badCSP}},
		}, "http://tauri.localhost", false, nil, protocol.Request{URI: "tauri://localhost/"})
		if tCSPResp.Status != 500 || string(tCSPResp.Body) != "failed to parse header value" {
			t.Fatalf("tauri bad csp %q got %+v", bad, tCSPResp)
		}

		// isolation.rs: invalid CSP header -> 500 with NO headers and "failed to get response".
		isoCSPResp := protocol.GetIsolationResponse(&stubIsoProvider{
			assets: map[string][]byte{"index.html": []byte("<html></html>")},
			cspOut: bad,
		}, "tauri", [32]byte{}, "http://tauri.localhost", false, false, protocol.Request{Path: "/"})
		if isoCSPResp.Status != 500 || len(isoCSPResp.Headers) != 0 || string(isoCSPResp.Body) != "failed to get response" {
			t.Fatalf("isolation bad csp %q got %+v", bad, isoCSPResp)
		}
	}

	// obs-text bytes (>= 0x80) ARE accepted by http::HeaderValue::from_str.
	obsVal := "val\x80ok"
	tObs := protocol.GetTauriResponse(&stubTauriProvider{
		secHeaders: []protocol.Header{{Name: "X-Obs", Value: obsVal}},
		assets:     map[string]protocol.TauriAsset{"/": {Bytes: []byte("ok"), MimeType: "text/html"}},
	}, "http://tauri.localhost", false, nil, protocol.Request{URI: "tauri://localhost/"})
	if tObs.Status != 200 {
		t.Fatalf("tauri obs-text rejected: %+v", tObs)
	}
	if v, ok := tObs.GetHeader("X-Obs"); !ok || v != obsVal {
		t.Fatalf("tauri obs-text value got=(%q,%v), want %q", v, ok, obsVal)
	}
	iObs := protocol.GetIsolationResponse(&stubIsoProvider{
		secHeaders: []protocol.Header{{Name: "X-Obs", Value: obsVal}},
		assets:     map[string][]byte{"index.html": []byte("<html></html>")},
	}, "tauri", [32]byte{}, "http://tauri.localhost", false, false, protocol.Request{Path: "/"})
	if iObs.Status != 200 {
		t.Fatalf("isolation obs-text rejected: %+v", iObs)
	}
	aObs := protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/f"}, protocol.AssetOptions{
		WindowOrigin: obsVal,
		Scope:        stubScope{},
		Mime:         stubMime{},
		FS:           singleFileFS{&shrinkingFile{reportedSize: 4, data: bytes.NewReader([]byte("abcd"))}},
	})
	if aObs.Status != 200 {
		t.Fatalf("asset obs-text rejected: %+v", aObs)
	}
}

type fixedMime struct{ v string }

func (f fixedMime) Parse([]byte, string) string { return f.v }

type captureLogHandler struct {
	level slog.Level
	msg   string
}

func (h *captureLogHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureLogHandler) Handle(_ context.Context, r slog.Record) error {
	h.level = r.Level
	h.msg = r.Message
	return nil
}
func (h *captureLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureLogHandler) WithGroup(string) slog.Handler      { return h }

func TestAssetErrorLogLines(t *testing.T) {
	ch := &captureLogHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(ch))
	defer slog.SetDefault(prev)

	cases := []struct {
		name string
		path string
		opts protocol.AssetOptions
		want string
	}{
		{"invalid", "/UNSAFE_SENTINEL", protocol.AssetOptions{WindowOrigin: "o", Scope: stubScope{}, Mime: stubMime{}, FS: errFS{fs.ErrNotExist}}, `tauri: asset protocol path "UNSAFE_SENTINEL" is not valid:`},
		{"disallowed", "/DENIED_SENTINEL", protocol.AssetOptions{WindowOrigin: "o", Scope: stubScope{}, Mime: stubMime{}, FS: errFS{fs.ErrNotExist}}, "tauri: asset protocol not configured to allow the path: DENIED_SENTINEL"},
		{"missing", "/nope.txt", protocol.AssetOptions{WindowOrigin: "o", Scope: stubScope{}, Mime: stubMime{}, FS: errFS{fs.ErrNotExist}}, "tauri: File does not exist at path: nope.txt"},
		{"permission", "/priv.txt", protocol.AssetOptions{WindowOrigin: "o", Scope: stubScope{}, Mime: stubMime{}, FS: errFS{fs.ErrPermission}}, `tauri: Missing OS permission to access path "priv.txt":`},
	}
	for _, c := range cases {
		ch.level = 0
		ch.msg = ""
		_ = protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: c.path}, c.opts)
		if ch.level != slog.LevelError || !strings.Contains(ch.msg, c.want) {
			t.Fatalf("%s: level=%v msg=%q, want ERROR containing %q", c.name, ch.level, ch.msg, c.want)
		}
	}
}

type captureMime struct{ gotPath string }

func (c *captureMime) Parse(_ []byte, decodedPath string) string {
	c.gotPath = decodedPath
	return "text/plain"
}

type errReadFile struct {
	err    error
	closed bool
}

func (f *errReadFile) Size() (uint64, error)          { return 10, nil }
func (f *errReadFile) Seek(int64, int) (int64, error) { return 0, nil }
func (f *errReadFile) Read([]byte) (int, error)       { return 0, f.err }
func (f *errReadFile) Close() error                   { f.closed = true; return nil }

func TestAssetSurvivingMutationsAndCapacity(t *testing.T) {
	// 1. No double decoding before scope check: %252e%252e must reach SafePath as %2e%2e, NOT ..
	var scopeSaw string
	_ = protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/%252e%252e/secret"}, protocol.AssetOptions{
		WindowOrigin: "http://tauri.localhost",
		Scope: stubScope{unsafeFn: func(p string) bool {
			scopeSaw = p
			return true
		}},
		Mime: stubMime{},
		FS:   errFS{fs.ErrNotExist},
	})
	if scopeSaw != "%2e%2e/secret" {
		t.Fatalf("SafePath saw %q, want %%2e%%2e/secret (must decode exactly once)", scopeSaw)
	}

	// 2. MIME parser receives the decoded path.
	cm := &captureMime{}
	sf := &shrinkingFile{reportedSize: 10, data: bytes.NewReader([]byte("0123456789"))}
	_ = protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/dir/a%20b.txt"}, protocol.AssetOptions{
		WindowOrigin: "http://tauri.localhost",
		Scope:        stubScope{},
		Mime:         cm,
		FS:           singleFileFS{sf},
	})
	if cm.gotPath != "dir/a b.txt" {
		t.Fatalf("Mime.Parse got path %q, want %q", cm.gotPath, "dir/a b.txt")
	}

	// 3. File is ALWAYS closed (GET, HEAD, 416, read error).
	if !sf.closed {
		t.Fatal("file was not closed after GET")
	}
	sfHead := &shrinkingFile{reportedSize: 10000, data: bytes.NewReader(bytes.Repeat([]byte("A"), 10000))}
	_ = protocol.GetAssetResponse(protocol.Request{Method: "HEAD", Path: "/h"}, protocol.AssetOptions{
		WindowOrigin: "o", Scope: stubScope{}, Mime: stubMime{}, FS: singleFileFS{sfHead},
	})
	if !sfHead.closed {
		t.Fatal("file was not closed after HEAD")
	}
	sf416 := &shrinkingFile{reportedSize: 10, data: bytes.NewReader([]byte("0123456789"))}
	_ = protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/r", Headers: []protocol.Header{{Name: "range", Value: "bytes=99-"}}}, protocol.AssetOptions{
		WindowOrigin: "o", Scope: stubScope{}, Mime: stubMime{}, FS: singleFileFS{sf416},
	})
	if !sf416.closed {
		t.Fatal("file was not closed after 416")
	}
	ef := &errReadFile{err: &fs.PathError{Op: "read", Path: "/secret/private/dir", Err: errors.New("is a directory")}}
	errResp := protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/d"}, protocol.AssetOptions{
		WindowOrigin: "o", Scope: stubScope{}, Mime: stubMime{}, FS: singleFileFS{ef},
	})
	if !ef.closed {
		t.Fatal("file was not closed after read error")
	}
	if errResp.Status != 500 || string(errResp.Body) != "is a directory" {
		t.Fatalf("PathError sanitization failed: status=%d body=%q", errResp.Status, string(errResp.Body))
	}

	// 4. Exact capacity reservation in readAllCap (no exponential buffer doubling).
	big := bytes.Repeat([]byte("X"), 30000)
	sfBig := &shrinkingFile{reportedSize: 30000, data: bytes.NewReader(big)}
	bigResp := protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/big"}, protocol.AssetOptions{
		WindowOrigin: "o", Scope: stubScope{}, Mime: stubMime{}, FS: singleFileFS{sfBig},
	})
	if len(bigResp.Body) != 30000 || cap(bigResp.Body) != 30000 {
		t.Fatalf("full GET len=%d cap=%d, want (30000, 30000)", len(bigResp.Body), cap(bigResp.Body))
	}
	sfRng := &shrinkingFile{reportedSize: 30000, data: bytes.NewReader(big)}
	rngResp := protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/big", Headers: []protocol.Header{{Name: "range", Value: "bytes=10-10009"}}}, protocol.AssetOptions{
		WindowOrigin: "o", Scope: stubScope{}, Mime: stubMime{}, FS: singleFileFS{sfRng},
	})
	if len(rngResp.Body) != 10000 || cap(rngResp.Body) != 10000 {
		t.Fatalf("range GET len=%d cap=%d, want (10000, 10000)", len(rngResp.Body), cap(rngResp.Body))
	}

	// 5. File that grows by 1 byte after Size() (>= AssetMagicLen, so full-read branch runs) keeps the last byte.
	grown := append(bytes.Repeat([]byte("G"), 8192), '!')
	sfGrow := &shrinkingFile{reportedSize: 8192, data: bytes.NewReader(grown)}
	growResp := protocol.GetAssetResponse(protocol.Request{Method: "GET", Path: "/grow"}, protocol.AssetOptions{
		WindowOrigin: "o", Scope: stubScope{}, Mime: stubMime{}, FS: singleFileFS{sfGrow},
	})
	if growResp.Status != 200 || !bytes.Equal(growResp.Body, grown) {
		t.Fatalf("grown file got status=%d len=%d last=%q, want (200, 8193, '!')", growResp.Status, len(growResp.Body), growResp.Body[len(growResp.Body)-1])
	}
	if cl, _ := growResp.GetHeader("content-length"); cl != "8192" {
		t.Fatalf("grown file content-length=%q, want 8192", cl)
	}
}

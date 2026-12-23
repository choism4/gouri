package linux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestResolveLibrariesOrderPrefer41(t *testing.T) {
	var opened []string
	available := map[string]uintptr{
		"libglib-2.0.so.0":            0x101,
		"libgobject-2.0.so.0":         0x102,
		"libgio-2.0.so.0":             0x103,
		"libgdk-3.so.0":               0x104,
		"libgtk-3.so.0":               0x105,
		"libwebkit2gtk-4.1.so.0":      0x106,
		"libjavascriptcoregtk-4.1.so.0": 0x107,
		"libsoup-3.0.so.0":            0x108,
		"libwebkit2gtk-4.0.so.0":      0x206,
		"libjavascriptcoregtk-4.0.so.0": 0x207,
		"libsoup-2.4.so.0":            0x208,
	}

	res, err := resolveLibraries(func(name string) (uintptr, error) {
		opened = append(opened, name)
		if h, ok := available[name]; ok {
			return h, nil
		}
		return 0, errors.New("not found")
	})
	if err != nil {
		t.Fatalf("resolveLibraries() error: %v", err)
	}
	if res.WebKitABI != WebKitABI41 {
		t.Fatalf("WebKitABI = %q, want %q", res.WebKitABI, WebKitABI41)
	}
	if res.WebKitName != "libwebkit2gtk-4.1.so.0" {
		t.Fatalf("WebKitName = %q, want libwebkit2gtk-4.1.so.0", res.WebKitName)
	}
	if res.JSCName != "libjavascriptcoregtk-4.1.so.0" {
		t.Fatalf("JSCName = %q, want libjavascriptcoregtk-4.1.so.0", res.JSCName)
	}
	if res.SoupName != "libsoup-3.0.so.0" {
		t.Fatalf("SoupName = %q, want libsoup-3.0.so.0", res.SoupName)
	}
	for _, name := range opened {
		if strings.Contains(name, "4.0") || strings.Contains(name, "2.4") {
			t.Fatalf("should not probe 4.0/2.4 libraries when 4.1 succeeds, saw %q (all=%v)", name, opened)
		}
	}
}

func TestResolveLibrariesFallbackTo40(t *testing.T) {
	var opened []string
	available := map[string]uintptr{
		"libglib-2.0.so.0":              0x101,
		"libgobject-2.0.so.0":           0x102,
		"libgio-2.0.so.0":               0x103,
		"libgdk-3.so.0":                 0x104,
		"libgtk-3.so.0":                 0x105,
		"libwebkit2gtk-4.0.so.0":        0x206,
		"libjavascriptcoregtk-4.0.so.0": 0x207,
		"libsoup-2.4.so.0":              0x208,
	}

	res, err := resolveLibraries(func(name string) (uintptr, error) {
		opened = append(opened, name)
		if h, ok := available[name]; ok {
			return h, nil
		}
		return 0, errors.New("not found")
	})
	if err != nil {
		t.Fatalf("resolveLibraries() error: %v", err)
	}
	if res.WebKitABI != WebKitABI40 {
		t.Fatalf("WebKitABI = %q, want %q", res.WebKitABI, WebKitABI40)
	}
	if res.WebKitName != "libwebkit2gtk-4.0.so.0" {
		t.Fatalf("WebKitName = %q, want libwebkit2gtk-4.0.so.0", res.WebKitName)
	}
	if res.JSCName != "libjavascriptcoregtk-4.0.so.0" {
		t.Fatalf("JSCName = %q, want libjavascriptcoregtk-4.0.so.0", res.JSCName)
	}
	if res.SoupName != "libsoup-2.4.so.0" {
		t.Fatalf("SoupName = %q, want libsoup-2.4.so.0", res.SoupName)
	}

	// Verify 4.1 was tried BEFORE 4.0.
	idx41, idx40 := -1, -1
	for i, name := range opened {
		if name == "libwebkit2gtk-4.1.so.0" && idx41 < 0 {
			idx41 = i
		}
		if name == "libwebkit2gtk-4.0.so.0" && idx40 < 0 {
			idx40 = i
		}
	}
	if idx41 < 0 || idx40 < 0 || idx41 >= idx40 {
		t.Fatalf("expected 4.1 tried before 4.0, got order: %v", opened)
	}
}

func TestResolveLibrariesActionableMissingError(t *testing.T) {
	// Missing WebKitGTK after GTK core succeeds.
	available := map[string]uintptr{
		"libglib-2.0.so.0":    0x101,
		"libgobject-2.0.so.0": 0x102,
		"libgio-2.0.so.0":     0x103,
		"libgdk-3.so.0":       0x104,
		"libgtk-3.so.0":       0x105,
	}
	_, err := resolveLibraries(func(name string) (uintptr, error) {
		if h, ok := available[name]; ok {
			return h, nil
		}
		return 0, errors.New("cannot open shared object file")
	})
	if err == nil {
		t.Fatal("expected error when WebKitGTK libraries are missing")
	}
	if !errors.Is(err, ErrLibraryMissing) {
		t.Fatalf("expected errors.Is(err, ErrLibraryMissing), got %v", err)
	}
	msg := err.Error()
	for _, want := range []string{
		"libwebkit2gtk-4.1.so.0",
		"libwebkit2gtk-4.0.so.0",
		"apt-get install",
		"dnf install",
		"pacman -S",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing actionable hint %q in error:\n%s", want, msg)
		}
	}

	// Missing GTK3.
	_, errGTK := resolveLibraries(func(string) (uintptr, error) {
		return 0, errors.New("no such file")
	})
	if !errors.Is(errGTK, ErrLibraryMissing) {
		t.Fatalf("expected ErrLibraryMissing for missing core GTK libs, got %v", errGTK)
	}
}

type mockSchemeTask struct {
	url         string
	method      string
	headers     map[string]string
	body        []byte
	windowLabel string

	statusCode  int
	respHeaders map[string]string
	respBody    []byte
	failErr     error
	responded   bool
}

func (m *mockSchemeTask) URL() string                { return m.url }
func (m *mockSchemeTask) Method() string             { return m.method }
func (m *mockSchemeTask) Headers() map[string]string { return m.headers }
func (m *mockSchemeTask) Body() []byte               { return m.body }
func (m *mockSchemeTask) WindowLabel() string        { return m.windowLabel }
func (m *mockSchemeTask) Raw() uintptr               { return 0 }

func (m *mockSchemeTask) Respond(statusCode int, headers map[string]string, body []byte) error {
	m.responded = true
	m.statusCode = statusCode
	m.respHeaders = headers
	m.respBody = append([]byte(nil), body...)
	return nil
}

func (m *mockSchemeTask) Fail(err error) {
	m.failErr = err
}

func TestAssetProviderSchemeHandlerRangeHeadAndMIME(t *testing.T) {
	media := []byte("0123456789abcdef0123456789abcdef")
	fsys := fstest.MapFS{
		"index.html": {Data: []byte("<html>ok</html>")},
		"clip.mp4":   {Data: media},
		"empty.mp4":  {Data: []byte{}},
	}
	h := &assetProviderSchemeHandler{provider: &fsAssetProvider{fsys: fsys}}

	// 200 OK includes Accept-Ranges: bytes and CORS headers.
	t200 := &mockSchemeTask{url: "gouri://localhost/clip.mp4", method: http.MethodGet}
	h.StartURLSchemeTask(t200)
	if !t200.responded || t200.statusCode != http.StatusOK || !bytes.Equal(t200.respBody, media) {
		t.Fatalf("200 response = %+v", t200)
	}
	if t200.respHeaders["Accept-Ranges"] != "bytes" ||
		t200.respHeaders["Content-Length"] != "32" ||
		t200.respHeaders["Content-Type"] != "video/mp4" ||
		t200.respHeaders["Access-Control-Allow-Origin"] != "*" {
		t.Fatalf("unexpected 200 headers: %+v", t200.respHeaders)
	}

	// 206 single range, open-ended, suffix.
	cases := []struct {
		name      string
		rangeHdr  string
		wantRange string
		wantBody  []byte
	}{
		{"single", "bytes=0-7", "bytes 0-7/32", media[0:8]},
		{"open-ended", "bytes=20-", "bytes 20-31/32", media[20:]},
		{"suffix", "bytes=-6", "bytes 26-31/32", media[26:]},
	}
	for _, tc := range cases {
		task := &mockSchemeTask{
			url:     "gouri://localhost/clip.mp4",
			method:  http.MethodGet,
			headers: map[string]string{"Range": tc.rangeHdr},
		}
		h.StartURLSchemeTask(task)
		if task.statusCode != http.StatusPartialContent ||
			task.respHeaders["Content-Range"] != tc.wantRange ||
			task.respHeaders["Accept-Ranges"] != "bytes" ||
			task.respHeaders["Access-Control-Allow-Origin"] != "*" ||
			!bytes.Equal(task.respBody, tc.wantBody) {
			t.Fatalf("%s 206 mismatch: status=%d headers=%v body=%q", tc.name, task.statusCode, task.respHeaders, string(task.respBody))
		}
	}

	// 416 out of range & empty file.
	t416 := &mockSchemeTask{
		url:     "gouri://localhost/clip.mp4",
		method:  http.MethodGet,
		headers: map[string]string{"Range": "bytes=99-120"},
	}
	h.StartURLSchemeTask(t416)
	if t416.statusCode != http.StatusRequestedRangeNotSatisfiable ||
		t416.respHeaders["Content-Range"] != "bytes */32" ||
		t416.respHeaders["Accept-Ranges"] != "bytes" {
		t.Fatalf("416 mismatch: %+v", t416)
	}

	tEmpty := &mockSchemeTask{
		url:     "gouri://localhost/empty.mp4",
		method:  http.MethodGet,
		headers: map[string]string{"Range": "bytes=0-0"},
	}
	h.StartURLSchemeTask(tEmpty)
	if tEmpty.statusCode != http.StatusRequestedRangeNotSatisfiable || tEmpty.respHeaders["Content-Range"] != "bytes */0" {
		t.Fatalf("empty 416 mismatch: %+v", tEmpty)
	}

	// HEAD 200 and HEAD 206 return headers with empty body.
	tHead := &mockSchemeTask{url: "gouri://localhost/clip.mp4", method: http.MethodHead}
	h.StartURLSchemeTask(tHead)
	if tHead.statusCode != http.StatusOK || tHead.respHeaders["Content-Length"] != "32" || len(tHead.respBody) != 0 {
		t.Fatalf("HEAD 200 mismatch: status=%d headers=%v bodyLen=%d", tHead.statusCode, tHead.respHeaders, len(tHead.respBody))
	}

	tHeadRange := &mockSchemeTask{
		url:     "gouri://localhost/clip.mp4",
		method:  http.MethodHead,
		headers: map[string]string{"Range": "bytes=4-11"},
	}
	h.StartURLSchemeTask(tHeadRange)
	if tHeadRange.statusCode != http.StatusPartialContent ||
		tHeadRange.respHeaders["Content-Length"] != "8" ||
		tHeadRange.respHeaders["Content-Range"] != "bytes 4-11/32" ||
		len(tHeadRange.respBody) != 0 {
		t.Fatalf("HEAD 206 mismatch: status=%d headers=%v bodyLen=%d", tHeadRange.statusCode, tHeadRange.respHeaders, len(tHeadRange.respBody))
	}

	// 404 missing asset.
	t404 := &mockSchemeTask{url: "gouri://localhost/missing.js", method: http.MethodGet}
	h.StartURLSchemeTask(t404)
	if t404.statusCode != http.StatusNotFound {
		t.Fatalf("404 mismatch: status=%d", t404.statusCode)
	}

	// MIME detection parity.
	for ext, want := range map[string]string{
		".html":  "text/html; charset=utf-8",
		".js":    "text/javascript; charset=utf-8",
		".css":   "text/css; charset=utf-8",
		".mp4":   "video/mp4",
		".webm":  "video/webm",
		".wasm":  "application/wasm",
		".woff2": "font/woff2",
		".svg":   "image/svg+xml",
	} {
		if got := detectSchemeMIME("file"+ext, ""); got != want {
			t.Errorf("detectSchemeMIME(%q) = %q, want %q", ext, got, want)
		}
	}
}

func TestSchemeHandlerBinaryFastPathAndLocalFiles(t *testing.T) {
	binaries := ipc.NewBinaryRegistry()
	binaries.RegisterStatic("frame", []byte("BIN-PAYLOAD-0123456789"), "application/octet-stream")
	binaries.Register("echo", func(_ context.Context, query map[string]string) ([]byte, string, error) {
		return []byte("q=" + query["k"]), "text/plain; charset=utf-8", nil
	})

	rootDir := t.TempDir()
	localFile := filepath.Join(rootDir, "sample.txt")
	if err := os.WriteFile(localFile, []byte("hello-local-asset"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := &assetProviderSchemeHandler{
		binaries:   binaries,
		localRoots: makeLocalFileRoots([]string{rootDir}),
	}

	// gouri://localhost/binary/frame
	tBin1 := &mockSchemeTask{url: "gouri://localhost/binary/frame", method: http.MethodGet}
	h.StartURLSchemeTask(tBin1)
	if tBin1.statusCode != http.StatusOK || string(tBin1.respBody) != "BIN-PAYLOAD-0123456789" {
		t.Fatalf("binary localhost route = status %d body %q", tBin1.statusCode, string(tBin1.respBody))
	}

	// gouri://binary/echo?k=val with Range header
	tBin2 := &mockSchemeTask{
		url:     "gouri://binary/echo?k=hello",
		method:  http.MethodGet,
		headers: map[string]string{"Range": "bytes=2-6"},
	}
	h.StartURLSchemeTask(tBin2)
	if tBin2.statusCode != http.StatusPartialContent || string(tBin2.respBody) != "hello" {
		t.Fatalf("binary range route = status %d body %q", tBin2.statusCode, string(tBin2.respBody))
	}

	// Path traversal rejected on binary route.
	tTrav := &mockSchemeTask{url: "gouri://localhost/binary/../secret", method: http.MethodGet}
	h.StartURLSchemeTask(tTrav)
	if tTrav.statusCode != http.StatusBadRequest {
		t.Fatalf("binary traversal status = %d, want 400", tTrav.statusCode)
	}

	// Local file root serving (200 & 206).
	localURL := "gouri://localhost/" + strings.TrimPrefix(filepath.ToSlash(localFile), "/")
	tLocal := &mockSchemeTask{url: localURL, method: http.MethodGet}
	h.StartURLSchemeTask(tLocal)
	if tLocal.statusCode != http.StatusOK || string(tLocal.respBody) != "hello-local-asset" {
		t.Fatalf("local file 200 = status %d body %q", tLocal.statusCode, string(tLocal.respBody))
	}

	tLocalRange := &mockSchemeTask{
		url:     localURL,
		method:  http.MethodGet,
		headers: map[string]string{"Range": "bytes=6-10"},
	}
	h.StartURLSchemeTask(tLocalRange)
	if tLocalRange.statusCode != http.StatusPartialContent || string(tLocalRange.respBody) != "local" {
		t.Fatalf("local file 206 = status %d body %q", tLocalRange.statusCode, string(tLocalRange.respBody))
	}
}

func TestJSBridgeParityAndJSONSafety(t *testing.T) {
	scripts := buildWindowInitScripts("inspector", []string{ipc.BridgeScript()})
	// label, defaultInternalsScript, the shared __TAURI_INTERNALS__ script, bridge.
	if len(scripts) != 4 {
		t.Fatalf("buildWindowInitScripts len = %d, want 4", len(scripts))
	}
	if scripts[2] != ipc.TauriInternalsScript() {
		t.Fatal("third init script is not ipc.TauriInternalsScript()")
	}
	if scripts[0] != `window.__GOURI_WINDOW_LABEL__ = "inspector";` {
		t.Fatalf("label script = %q", scripts[0])
	}

	// Verify required bridge shims exist in defaultInternalsScript.
	for _, needle := range []string{
		"window.ipc",
		"window.webkit.messageHandlers.gouri.postMessage",
		"window.__GOURI_INTERNALS__",
		"global.__TAURI_INTERNALS__ = internals",
		"transformCallback",
		"convertFileSrc",
		"currentWindow",
		"currentWebview",
		"currentWindowLabel",
	} {
		if !strings.Contains(defaultInternalsScript+ipc.TauriInternalsScript(), needle) {
			t.Errorf("defaultInternalsScript missing %q", needle)
		}
	}

	// Null vs empty slice vs NaN/Infinity safety in buildResolveJS and buildEmitJS.
	type payloadWithFloats struct {
		Items []string `json:"items"`
		Good  float64  `json:"good"`
		BadNaN float64 `json:"badNaN"`
		PosInf float64 `json:"posInf"`
		NegInf float64 `json:"negInf"`
		Text  string   `json:"text"`
	}
	sample := payloadWithFloats{
		Items:  nil,
		Good:   3.5,
		BadNaN: math.NaN(),
		PosInf: math.Inf(1),
		NegInf: math.Inf(-1),
		Text:   "line1\u2028line2\u2029",
	}

	resolveJS, err := buildResolveJS(core.NewInvokeResponse("req_1", sample))
	if err != nil {
		t.Fatalf("buildResolveJS() error: %v", err)
	}
	if strings.Contains(resolveJS, "\u2028") || strings.Contains(resolveJS, "\u2029") {
		t.Fatalf("resolveJS contains unescaped line separator: %q", resolveJS)
	}
	if !strings.Contains(resolveJS, `"items":[]`) {
		t.Fatalf("expected nil slice normalized to [], got: %s", resolveJS)
	}
	if !strings.Contains(resolveJS, `"badNaN":null`) || !strings.Contains(resolveJS, `"posInf":null`) || !strings.Contains(resolveJS, `"negInf":null`) {
		t.Fatalf("expected NaN/±Inf sanitized to null, got: %s", resolveJS)
	}

	// Nil data preserves JSON null.
	nilResolveJS, err := buildResolveJS(core.NewInvokeResponse("req_2", nil))
	if err != nil {
		t.Fatalf("buildResolveJS(nil) error: %v", err)
	}
	if !strings.Contains(nilResolveJS, `"data":null`) {
		t.Fatalf("expected \"data\":null, got: %s", nilResolveJS)
	}

	// Emit with nil payload preserves detail: null.
	emitNilJS, err := buildEmitJS("ping", nil)
	if err != nil {
		t.Fatalf("buildEmitJS(nil) error: %v", err)
	}
	if emitNilJS != `window.dispatchEvent(new CustomEvent("gouri://ping", { detail: null }));` {
		t.Fatalf("emitNilJS = %q", emitNilJS)
	}

	// Emit with NaN/Infinity sanitizes safely without failing.
	emitFloatJS, err := buildEmitJS("metrics", map[string]any{
		"nan": math.NaN(),
		"inf": math.Inf(1),
		"ok":  42,
	})
	if err != nil {
		t.Fatalf("buildEmitJS(float) error: %v", err)
	}
	if !strings.Contains(emitFloatJS, `"nan":null`) || !strings.Contains(emitFloatJS, `"inf":null`) {
		t.Fatalf("emitFloatJS did not sanitize NaN/Inf: %s", emitFloatJS)
	}

	// validateScriptMessageJSON rejects top-level scalars & invalid JSON, accepts objects/arrays.
	if got := validateScriptMessageJSON([]byte(`{"id":"1","cmd":"ping"}`)); got == nil {
		t.Fatal("expected valid JSON object to be accepted")
	}
	for _, rejected := range []string{"42", "null", "true", `"str"`, "not-json", ""} {
		if got := validateScriptMessageJSON([]byte(rejected)); got != nil {
			t.Errorf("validateScriptMessageJSON(%q) = %q, want nil", rejected, string(got))
		}
	}
}

func TestSmokeTestWiringAndURLResolution(t *testing.T) {
	if enabled, _ := parseSmokeTestConfig(nil, "", ""); enabled {
		t.Fatal("expected smoke test disabled by default")
	}
	if enabled, d := parseSmokeTestConfig([]string{"--smoke-test"}, "", ""); !enabled || d != 10*time.Second {
		t.Fatalf("flag --smoke-test = (%v, %v), want (true, 10s)", enabled, d)
	}
	if enabled, d := parseSmokeTestConfig([]string{"--smoke-test=false"}, "", ""); enabled || d != 0 {
		t.Fatalf("flag --smoke-test=false = (%v, %v), want (false, 0)", enabled, d)
	}
	if enabled, d := parseSmokeTestConfig(nil, "1", "3s"); !enabled || d != 3*time.Second {
		t.Fatalf("env smoke test = (%v, %v), want (true, 3s)", enabled, d)
	}

	cfg := core.Config{
		ProductName: "TestApp",
		Identifier:  "com.example.test",
		Version:     "0.2.0",
		Build:       core.BuildConfig{DevURL: "http://localhost:1420"},
	}

	// Production ignores Build.DevURL.
	if got := resolveWindowInitialURL(core.WindowOptions{}, cfg, true, false, false, true, "", ""); got != defaultGouriEntryURL {
		t.Fatalf("prod initial URL = %q, want %q", got, defaultGouriEntryURL)
	}
	// Smoke-test ignores Build.DevURL even with GOURI_DEV=1.
	if got := resolveWindowInitialURL(core.WindowOptions{}, cfg, true, true, true, true, "", "1"); got != defaultGouriEntryURL {
		t.Fatalf("smoke initial URL = %q, want %q", got, defaultGouriEntryURL)
	}
	// Dev mode uses Build.DevURL.
	if got := resolveWindowInitialURL(core.WindowOptions{}, cfg, true, false, false, true, "", "1"); got != "http://localhost:1420" {
		t.Fatalf("dev initial URL = %q, want http://localhost:1420", got)
	}
	// GOURI_DEV_URL overrides even in smoke-test.
	if got := resolveWindowInitialURL(core.WindowOptions{}, cfg, true, true, false, true, "http://127.0.0.1:9999", ""); got != "http://127.0.0.1:9999" {
		t.Fatalf("env dev URL = %q, want http://127.0.0.1:9999", got)
	}
	// Relative URL resolves against active base URL.
	if got := resolveWindowInitialURL(core.WindowOptions{URL: "/panel"}, cfg, true, false, true, true, "", ""); got != "http://localhost:1420/panel" {
		t.Fatalf("relative dev URL = %q, want http://localhost:1420/panel", got)
	}
	if got := resolveWindowInitialURL(core.WindowOptions{URL: "?window=prefs"}, cfg, true, false, false, true, "", ""); got != "gouri://localhost/?window=prefs" {
		t.Fatalf("relative prod URL = %q, want gouri://localhost/?window=prefs", got)
	}

	// index.html is the base URL itself.
	if got := resolveWindowInitialURL(core.WindowOptions{URL: "index.html"}, cfg, true, false, false, true, "", ""); got != defaultGouriEntryURL {
		t.Fatalf("index.html = %q, want %q", got, defaultGouriEntryURL)
	}
	if got := resolveWindowInitialURL(core.WindowOptions{URL: "index.html"}, cfg, true, false, true, true, "", ""); got != "http://localhost:1420" {
		t.Fatalf("index.html in dev = %q, want http://localhost:1420", got)
	}

	// Window label extraction fallback chain.
	if got := extractWindowLabelFromIPC([]byte(`{"windowLabel":"aux"}`), "main"); got != "aux" {
		t.Fatalf("extractWindowLabelFromIPC explicit = %q, want aux", got)
	}
	if got := extractWindowLabelFromIPC([]byte(`{"id":"1"}`), "inspector"); got != "inspector" {
		t.Fatalf("extractWindowLabelFromIPC fallback = %q, want inspector", got)
	}
	if got := extractWindowLabelFromIPC([]byte(`bad`), ""); got != core.DefaultWindowLabel {
		t.Fatalf("extractWindowLabelFromIPC default = %q, want %q", got, core.DefaultWindowLabel)
	}
}

type sampleLinuxAPI struct{}

func (s *sampleLinuxAPI) Ping() string { return "pong" }

func (s *sampleLinuxAPI) Greet(_ context.Context, args struct {
	Name string `json:"name"`
}) (string, error) {
	return "hello " + args.Name, nil
}

func TestBindStructMethodsDialogAndAcceleratorHelpers(t *testing.T) {
	bound := make(map[string]core.InvokeHandler)
	if err := bindStructMethods(&sampleLinuxAPI{}, func(cmd string, h core.InvokeHandler) {
		bound[cmd] = h
	}); err != nil {
		t.Fatalf("bindStructMethods error: %v", err)
	}
	if res, err := bound["ping"](context.Background(), nil); err != nil || res != "pong" {
		t.Fatalf("ping = (%v, %v)", res, err)
	}
	if res, err := bound["greet"](context.Background(), json.RawMessage(`{"name":"Linux"}`)); err != nil || res != "hello Linux" {
		t.Fatalf("greet = (%v, %v)", res, err)
	}

	// Dialog filter normalization.
	gotPatterns := normalizeFilterPatterns([]string{"png", ".jpg", "*.webp", "*", "png"})
	wantPatterns := []string{"*.png", "*.jpg", "*.webp", "*"}
	if len(gotPatterns) != len(wantPatterns) {
		t.Fatalf("patterns = %v, want %v", gotPatterns, wantPatterns)
	}
	for i := range wantPatterns {
		if gotPatterns[i] != wantPatterns[i] {
			t.Fatalf("patterns[%d] = %q, want %q", i, gotPatterns[i], wantPatterns[i])
		}
	}

	// Dialog default path splitting.
	tmpDir := t.TempDir()
	dir, file := splitDialogDefaultPath(tmpDir, true)
	if dir != tmpDir || file != "" {
		t.Fatalf("splitDialogDefaultPath(dir) = (%q, %q), want (%q, \"\")", dir, file, tmpDir)
	}
	dir, file = splitDialogDefaultPath(filepath.Join(tmpDir, "out.json"), true)
	if dir != tmpDir || file != "out.json" {
		t.Fatalf("splitDialogDefaultPath(file) = (%q, %q), want (%q, out.json)", dir, file, tmpDir)
	}

	// GTK accelerator conversion.
	for accel, want := range map[string]string{
		"CmdOrCtrl+S":   "<Control>s",
		"Shift+Ctrl+Z":  "<Shift><Control>z",
		"Alt+F4":        "<Alt>F4",
		"Cmd++":         "<Control>plus",
		"Escape":        "Escape",
	} {
		if got := parseGTKAccelerator(accel); got != want {
			t.Errorf("parseGTKAccelerator(%q) = %q, want %q", accel, got, want)
		}
	}
}

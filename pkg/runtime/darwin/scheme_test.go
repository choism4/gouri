//go:build darwin && !ios

package darwin

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/choism4/gouri/internal/invokekey"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	pureobjc "github.com/ebitengine/purego/objc"
)

type mockSchemeTask struct {
	url         string
	method      string
	headers     map[string]string
	body        []byte
	windowLabel string
	rawID       pureobjc.ID

	mu          sync.Mutex
	statusCode  int
	respHeaders map[string]string
	respBody    []byte
	failErr     error
	responded   bool
	doneCh      chan struct{}
}

func (m *mockSchemeTask) URL() string                { return m.url }
func (m *mockSchemeTask) Method() string             { return m.method }
func (m *mockSchemeTask) Headers() map[string]string { return m.headers }
func (m *mockSchemeTask) Body() []byte               { return m.body }
func (m *mockSchemeTask) WindowLabel() string        { return m.windowLabel }
func (m *mockSchemeTask) Raw() pureobjc.ID           { return m.rawID }

func (m *mockSchemeTask) Respond(statusCode int, headers map[string]string, body []byte) error {
	m.mu.Lock()
	m.responded = true
	m.statusCode = statusCode
	m.respHeaders = headers
	m.respBody = append([]byte(nil), body...)
	ch := m.doneCh
	m.mu.Unlock()
	if ch != nil {
		close(ch)
	}
	return nil
}

func (m *mockSchemeTask) Fail(err error) {
	m.mu.Lock()
	m.failErr = err
	ch := m.doneCh
	m.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

func TestAssetProviderSchemeHandlerRangeHeadAndMIME(t *testing.T) {
	media := []byte("0123456789abcdef0123456789abcdef")
	fsys := fstest.MapFS{
		"clip.mp4": {Data: media},
		"empty.mp4": {Data: []byte{}},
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
		t200.respHeaders["Access-Control-Allow-Origin"] != "" {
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
			task.respHeaders["Access-Control-Allow-Origin"] != "" ||
			!bytes.Equal(task.respBody, tc.wantBody) {
			t.Fatalf("%s 206 mismatch: status=%d headers=%v body=%q", tc.name, task.statusCode, task.respHeaders, string(task.respBody))
		}
	}

	// 416 invalid range and 0-byte range.
	t416 := &mockSchemeTask{
		url:     "gouri://localhost/clip.mp4",
		method:  http.MethodGet,
		headers: map[string]string{"Range": "bytes=99-120"},
	}
	h.StartURLSchemeTask(t416)
	if t416.statusCode != http.StatusRequestedRangeNotSatisfiable ||
		t416.respHeaders["Content-Range"] != "bytes */32" ||
		t416.respHeaders["Accept-Ranges"] != "bytes" ||
		t416.respHeaders["Access-Control-Allow-Origin"] != "" {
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

	// HEAD request returns headers with empty body.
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

	// Standard media/image/font MIME types.
	wantMIMEs := map[string]string{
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
	for ext, want := range wantMIMEs {
		if got := detectSchemeMIME("file"+ext, ""); got != want {
			t.Errorf("detectSchemeMIME(%q) = %q, want %q", ext, got, want)
		}
	}
}

func TestIPCResponseSchemeHandlerDirectAsyncCancelAndPolicy(t *testing.T) {
	router := ipc.NewRouter()
	router.SetPolicy(&ipc.IPCPolicy{
		Rules: []ipc.CapabilityRule{
			{
				ID:              "main-rule",
				Windows:         []string{"main"},
				AllowedOrigins:  []string{"gouri://localhost", "http://localhost:*"},
				AllowedCommands: []string{"fast_json", "fast_bin", "slow_cmd"},
				DeniedCommands:  []string{"denied_cmd"},
			},
		},
	})

	startedCh := make(chan struct{}, 1)
	canceledCh := make(chan struct{}, 1)

	router.Bind("fast_json", func(ctx context.Context, args json.RawMessage) (any, error) {
		return json.RawMessage(`{"win":"` + ipc.WindowLabelFromContext(ctx) + `","args":` + string(args) + `}`), nil
	})
	router.Bind("fast_bin", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return ipc.NewRawBinary([]byte{5, 6, 7}, "application/octet-stream"), nil
	})
	router.Bind("slow_cmd", func(ctx context.Context, _ json.RawMessage) (any, error) {
		select {
		case startedCh <- struct{}{}:
		default:
		}
		<-ctx.Done()
		select {
		case canceledCh <- struct{}{}:
		default:
		}
		return nil, ctx.Err()
	})
	router.Bind("denied_cmd", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return "secret", nil
	})

	store := ipc.NewResponseStore()
	app := &App{
		logger:       slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)),
		handlers:     make(map[string]core.InvokeHandler),
		ipcPolicy:    router.Policy(),
		ipcResponses: store,
		router: func(ctx context.Context, raw []byte) (string, error) {
			resp := router.HandleRaw(ctx, raw)
			return ipc.FormatResolveJSContext(ctx, resp)
		},
	}

	h := &ipcResponseSchemeHandler{app: app, store: store}

	// 1. Direct JSON via WithRouter capture (zero ResponseStore usage, zero evalJS).
	t1 := &mockSchemeTask{
		url:         "gouri://localhost/__ipc__/fast_json?id=g1&w=spoofed",
		body:        []byte(`{"n":9}`),
		method:      http.MethodPost,
		headers:     map[string]string{"Origin": "gouri://localhost", ipc.HeaderIPCInvokeKey: invokekey.Value()},
		windowLabel: "main",
		rawID:       101,
		doneCh:      make(chan struct{}),
	}
	h.StartURLSchemeTask(t1)
	select {
	case <-t1.doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fast_json response")
	}
	if t1.statusCode != http.StatusOK || t1.respHeaders[ipc.HeaderIPCStatus] != "ok" || string(t1.respBody) != `{"win":"main","args":{"n":9}}` {
		t.Fatalf("fast_json mismatch: status=%d hdrs=%+v body=%q", t1.statusCode, t1.respHeaders, string(t1.respBody))
	}
	if store.Len() != 0 {
		t.Fatalf("expected 0 entries in ResponseStore, got %d", store.Len())
	}

	// 2. Direct RawBinary from dev server origin http://localhost:5173.
	t2 := &mockSchemeTask{
		url:         "gouri://__ipc__/fast_bin?id=g2&w=main",
		method:      http.MethodPost,
		headers:     map[string]string{"Origin": "http://localhost:5173", ipc.HeaderIPCInvokeKey: invokekey.Value()},
		windowLabel: "main",
		rawID:       102,
		doneCh:      make(chan struct{}),
	}
	h.StartURLSchemeTask(t2)
	select {
	case <-t2.doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fast_bin response")
	}
	if t2.statusCode != http.StatusOK || t2.respHeaders[ipc.HeaderIPCBinary] != "1" || !bytes.Equal(t2.respBody, []byte{5, 6, 7}) {
		t.Fatalf("fast_bin mismatch: status=%d hdrs=%+v body=%x", t2.statusCode, t2.respHeaders, t2.respBody)
	}

	// 3. Policy denial and remote origin rejection.
	tDenied := &mockSchemeTask{
		url:         "gouri://localhost/__ipc__/denied_cmd",
		method:      http.MethodPost,
		headers:     map[string]string{"Origin": "gouri://localhost", ipc.HeaderIPCInvokeKey: invokekey.Value()},
		windowLabel: "main",
		rawID:       103,
		doneCh:      make(chan struct{}),
	}
	h.StartURLSchemeTask(tDenied)
	<-tDenied.doneCh
	if tDenied.respHeaders[ipc.HeaderIPCStatus] != "err" || !strings.Contains(string(tDenied.respBody), ipc.ErrCodePermissionDenied) {
		t.Fatalf("denied_cmd mismatch: hdrs=%+v body=%q", tDenied.respHeaders, string(tDenied.respBody))
	}

	tRemote := &mockSchemeTask{
		url:         "gouri://__ipc__/fast_json",
		method:      http.MethodPost,
		headers:     map[string]string{"Origin": "https://untrusted.example", ipc.HeaderIPCInvokeKey: invokekey.Value()},
		windowLabel: "main",
		rawID:       104,
		doneCh:      make(chan struct{}),
	}
	h.StartURLSchemeTask(tRemote)
	<-tRemote.doneCh
	if tRemote.respHeaders[ipc.HeaderIPCStatus] != "err" || !strings.Contains(string(tRemote.respBody), ipc.ErrCodePermissionDenied) {
		t.Fatalf("remote origin mismatch: hdrs=%+v body=%q", tRemote.respHeaders, string(tRemote.respBody))
	}

	// 4. Non-blocking async dispatch + StopURLSchemeTask cancellation.
	tSlow := &mockSchemeTask{
		url:         "gouri://localhost/__ipc__/slow_cmd",
		method:      http.MethodPost,
		headers:     map[string]string{"Origin": "gouri://localhost", ipc.HeaderIPCInvokeKey: invokekey.Value()},
		windowLabel: "main",
		rawID:       105,
		doneCh:      make(chan struct{}),
	}
	start := time.Now()
	h.StartURLSchemeTask(tSlow)
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("StartURLSchemeTask blocked main thread for %v", elapsed)
	}
	select {
	case <-startedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("slow_cmd did not start")
	}
	h.StopURLSchemeTask(tSlow)
	select {
	case <-canceledCh:
	case <-time.After(2 * time.Second):
		t.Fatal("StopURLSchemeTask did not cancel slow_cmd context")
	}
	if tSlow.responded {
		t.Fatal("canceled task must not invoke Respond")
	}
}

//go:build darwin

package darwin

import (
	"bytes"
	"net/http"
	"testing"
	"testing/fstest"

	pureobjc "github.com/ebitengine/purego/objc"
)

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
func (m *mockSchemeTask) Raw() pureobjc.ID           { return 0 }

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
		t416.respHeaders["Access-Control-Allow-Origin"] != "*" {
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

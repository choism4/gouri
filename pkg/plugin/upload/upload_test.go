package upload

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// sink records what the plugin evaluates in the calling window.
type sink struct {
	mu     sync.Mutex
	label  string
	frames []string
}

func (s *sink) eval(label, js string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.label = label
	s.frames = append(s.frames, js)
	return nil
}

var msgRE = regexp.MustCompile(`\{message:(\{[^}]*\}),index:(\d+)\}`)

func (s *sink) progress(t *testing.T) (msgs []ProgressPayload, ended bool) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.frames {
		if strings.Contains(f, "{end:true") {
			ended = true
			continue
		}
		m := msgRE.FindStringSubmatch(f)
		if m == nil {
			t.Fatalf("unexpected channel frame %q", f)
		}
		var p ProgressPayload
		if err := json.Unmarshal([]byte(m[1]), &p); err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, p)
	}
	return msgs, ended
}

func newRouter(t *testing.T, p *Plugin, capability string) *ipc.Router {
	t.Helper()
	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	if capability != "" {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "default.json"), []byte(capability), 0o644); err != nil {
			t.Fatal(err)
		}
		pol, err := ipc.ParseTauriCapabilitiesDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		r.SetPolicy(pol)
	}
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func call(r *ipc.Router, cmd string, args map[string]any) core.InvokeResponse {
	raw, _ := json.Marshal(args)
	ctx := ipc.WithOrigin(ipc.WithNativeWindowLabel(context.Background(), "main"), "gouri://localhost")
	return r.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: cmd, Args: raw})
}

func args(url, path string, extra map[string]any) map[string]any {
	a := map[string]any{"id": 1, "url": url, "filePath": path, "headers": map[string]string{}, "onProgress": "__CHANNEL__:7"}
	for k, v := range extra {
		a[k] = v
	}
	return a
}

type seen struct {
	method, body, contentLength, acceptEncoding, header string
}

func recordServer(t *testing.T, status int, reply string, got *seen) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		b, _ := io.ReadAll(r.Body)
		*got = seen{method: r.Method, body: string(b), contentLength: r.Header.Get("Content-Length"),
			acceptEncoding: r.Header.Get("Accept-Encoding"), header: r.Header.Get("X-Test")}
		if r.ContentLength >= 0 {
			got.contentLength = itoa(r.ContentLength)
		}
		w.Header().Set("Content-Length", itoa(int64(len(reply))))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// Upstream tests should_upload_file_with_{post,put,patch}_method: the file is
// the body, Content-Length is its size, the response text is returned and
// progress adds up to the file size before the channel ends.
func TestUploadMethodsBodyAndProgress(t *testing.T) {
	file := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(file, []byte("Hello from file! :)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"", "POST", "PUT", "PATCH"} {
		var got seen
		srv := recordServer(t, 200, "upload successful", &got)
		s := &sink{}
		r := newRouter(t, New(WithWindowEval(s.eval)), "")
		extra := map[string]any{"headers": map[string]string{"X-Test": "v"}}
		if method != "" {
			extra["method"] = method
		}
		resp := call(r, CmdUpload, args(srv.URL+"/upload_test", file, extra))
		if !resp.OK {
			t.Fatalf("%q: %s", method, resp.Error)
		}
		want := method
		if want == "" {
			want = "POST"
		}
		if resp.Data != "upload successful" || got.method != want || got.body != "Hello from file! :)\n" || got.contentLength != "20" || got.header != "v" {
			t.Fatalf("%q: data=%v seen=%+v", method, resp.Data, got)
		}
		msgs, ended := s.progress(t)
		if !ended || len(msgs) == 0 || s.label != "main" {
			t.Fatalf("%q: msgs=%v ended=%v label=%q", method, msgs, ended, s.label)
		}
		var sum uint64
		for _, m := range msgs {
			sum += m.Progress
			if m.Total != 20 || m.ProgressTotal != sum {
				t.Fatalf("%q: progress %+v (running sum %d)", method, m, sum)
			}
		}
		if sum != 20 {
			t.Fatalf("%q: progress sums to %d", method, sum)
		}
	}
}

// should_error_on_upload_if_status_not_success and
// should_error_on_upload_if_file_not_found, plus an unknown method.
func TestUploadErrors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "upload.txt")
	_ = os.WriteFile(file, []byte("x"), 0o644)
	var got seen
	srv := recordServer(t, 500, "boom", &got)
	r := newRouter(t, New(), "")

	resp := call(r, CmdUpload, args(srv.URL, file, nil))
	if resp.OK || !strings.Contains(resp.Error, "request failed with status code 500: boom") {
		t.Fatalf("status error = %+v", resp)
	}
	got = seen{}
	resp = call(r, CmdUpload, args(srv.URL, filepath.Join(t.TempDir(), "missing.txt"), nil))
	if resp.OK || got.method != "" {
		t.Fatalf("missing file: %+v, request sent: %+v", resp, got)
	}
	resp = call(r, CmdUpload, args(srv.URL, file, map[string]any{"method": "GET"}))
	if resp.OK || !strings.Contains(resp.Error, "unknown variant `GET`") {
		t.Fatalf("method GET = %+v", resp)
	}
	resp = call(r, CmdUpload, map[string]any{"url": srv.URL, "filePath": file, "onProgress": "__CHANNEL__:7"})
	if resp.OK || !strings.Contains(resp.Error, "headers") {
		t.Fatalf("missing headers = %+v", resp)
	}
}

// should_download_file_successfully: GET without a body, POST with one, the
// file holds the response and total is the Content-Length.
func TestDownloadWritesFileWithProgress(t *testing.T) {
	dir := t.TempDir()
	payload := strings.Repeat("0123456789", 10000)
	for _, body := range []any{nil, "q=1"} {
		var got seen
		srv := recordServer(t, 200, payload, &got)
		s := &sink{}
		r := newRouter(t, New(WithWindowEval(s.eval)), "")
		out := filepath.Join(dir, "download.txt")
		extra := map[string]any{"headers": map[string]string{"X-Test": "h"}}
		if body != nil {
			extra["body"] = body
		}
		resp := call(r, CmdDownload, args(srv.URL+"/mock_test", out, extra))
		if !resp.OK || resp.Data != nil {
			t.Fatalf("download: %+v", resp)
		}
		wantMethod, wantBody := "GET", ""
		if body != nil {
			wantMethod, wantBody = "POST", "q=1"
		}
		if got.method != wantMethod || got.body != wantBody || got.header != "h" {
			t.Fatalf("request = %+v", got)
		}
		b, err := os.ReadFile(out)
		if err != nil || string(b) != payload {
			t.Fatalf("file has %d bytes, err %v", len(b), err)
		}
		msgs, ended := s.progress(t)
		if !ended || len(msgs) == 0 {
			t.Fatalf("msgs=%d ended=%v", len(msgs), ended)
		}
		last := msgs[len(msgs)-1]
		if last.ProgressTotal != uint64(len(payload)) || last.Total != uint64(len(payload)) {
			t.Fatalf("last progress %+v", last)
		}
	}
}

// should_error_on_download_if_status_not_success: no file is created.
func TestDownloadErrorStatusCreatesNoFile(t *testing.T) {
	var got seen
	srv := recordServer(t, 400, "bad", &got)
	out := filepath.Join(t.TempDir(), "download.txt")
	resp := call(newRouter(t, New(), ""), CmdDownload, args(srv.URL, out, nil))
	if resp.OK || !strings.Contains(resp.Error, "request failed with status code 400: bad") {
		t.Fatalf("download = %+v", resp)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("file exists after a failed download: %v", err)
	}
}

// Upstream reqwest has no gzip feature: download saves the bytes the server
// sent and reports the wire Content-Length, without asking for compression.
func TestDownloadKeepsEncodedBody(t *testing.T) {
	var accept string
	var gz strings.Builder
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte("hello hello hello"))
	_ = zw.Close()
	srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		accept = r.Header.Get("Accept-Encoding")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = io.WriteString(w, gz.String())
	}))
	defer srv.Close()
	out := filepath.Join(t.TempDir(), "d.gz")
	resp := call(newRouter(t, New(), ""), CmdDownload, args(srv.URL, out, nil))
	if !resp.OK {
		t.Fatal(resp.Error)
	}
	b, _ := os.ReadFile(out)
	if accept != "" || string(b) != gz.String() {
		t.Fatalf("Accept-Encoding %q, saved %q", accept, b)
	}
}

// A host with no channel sender still transfers; progress is best effort
// upstream.
func TestTransferWithoutChannelSender(t *testing.T) {
	var got seen
	srv := recordServer(t, 201, "ok", &got)
	file := filepath.Join(t.TempDir(), "f")
	_ = os.WriteFile(file, []byte("abc"), 0o644)
	resp := call(newRouter(t, New(), ""), CmdUpload, args(srv.URL, file, nil))
	if !resp.OK || resp.Data != "ok" || got.body != "abc" {
		t.Fatalf("upload = %+v, seen %+v", resp, got)
	}
}

// TransferStats: speed is recomputed once 500 ms have accumulated, with the
// same integer arithmetic as upstream (len / ms * 1024).
func TestTransferStatsSpeed(t *testing.T) {
	clock := time.Unix(0, 0)
	now := func() time.Time { return clock }
	s := newProgress(nil, now, 0)
	clock = clock.Add(200 * time.Millisecond)
	s.record(1000)
	if s.speed != 0 || s.transferred != 1000 {
		t.Fatalf("after 200ms: %+v", s)
	}
	clock = clock.Add(400 * time.Millisecond)
	s.record(5000)
	// 6000 bytes over 600 ms: 6000/600*1024.
	if s.speed != 10*1024 || s.transferred != 6000 || s.accumulatedLen != 0 || s.accumulatedTime != 0 {
		t.Fatalf("after 600ms: %+v", s)
	}
}

// upload:default grants both commands; deny-download removes one.
func TestCommandsFollowUpstreamCapabilities(t *testing.T) {
	var got seen
	srv := recordServer(t, 200, "ok", &got)
	file := filepath.Join(t.TempDir(), "f")
	_ = os.WriteFile(file, []byte("abc"), 0o644)
	r := newRouter(t, New(), `{"identifier":"default","windows":["main"],"permissions":["upload:default","upload:deny-download"]}`)
	if resp := call(r, CmdUpload, args(srv.URL, file, nil)); !resp.OK {
		t.Fatalf("upload denied: %s", resp.Error)
	}
	if resp := call(r, CmdDownload, args(srv.URL, filepath.Join(t.TempDir(), "o"), nil)); resp.OK {
		t.Fatal("upload:deny-download did not deny download")
	}
	r = newRouter(t, New(), `{"identifier":"default","windows":["main"],"permissions":["core:default"]}`)
	if resp := call(r, CmdUpload, args(srv.URL, file, nil)); resp.OK {
		t.Fatal("upload allowed without an upload permission")
	}
}

// Another port of the same host is another origin, which net/http does not see as one.
func TestRedirectKeepsSecretsAtTheirOrigin(t *testing.T) {
	var got nethttp.Header
	other := httptest.NewServer(nethttp.HandlerFunc(func(_ nethttp.ResponseWriter, r *nethttp.Request) { got = r.Header.Clone() }))
	defer other.Close()
	first := httptest.NewServer(nethttp.RedirectHandler(other.URL, nethttp.StatusFound))
	defer first.Close()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{CmdDownload, CmdUpload} {
		got = nil
		extra := map[string]any{"headers": map[string]string{"Authorization": "secret", "Cookie": "secret", "X-Other": "1"}}
		if resp := call(newRouter(t, New(), ""), cmd, args(first.URL, file, extra)); !resp.OK {
			t.Fatal(cmd, resp.Error)
		}
		if got.Get("Authorization") != "" || got.Get("Cookie") != "" || got.Get("X-Other") != "1" {
			t.Errorf("%s: %v", cmd, got)
		}
	}
}

// The page and the log of the application get these texts. A password in an address stays out of them.
func TestErrorsHideThePasswordOfAnAddress(t *testing.T) {
	r := newRouter(t, New(), "")
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{CmdDownload, CmdUpload} {
		for _, address := range []string{"http://user:hunter2@127.0.0.1:1/x", "http://user:hunter2/@127.0.0.1:1/x"} {
			answer := call(r, command, args(address, file, nil))
			if answer.OK || strings.Contains(answer.Error, "hunter2") || strings.Contains(answer.Error, "user") {
				t.Errorf("%s of %s: %s", command, address, answer.Error)
			}
		}
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauripluginupload

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/plugincommand/plugintest"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// call gives the JSON of the answer, or the text of the error after "error ".
func call(t *testing.T, command string, args map[string]any) (string, []progressPayload) {
	t.Helper()
	var events []progressPayload
	p := &plugintest.Page{Plugin: Init(), Event: func(data string) {
		var e progressPayload
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			t.Error(data, err)
		}
		events = append(events, e)
	}}
	for name, value := range map[string]any{"headers": map[string]string{}, "onProgress": plugintest.Channel} {
		if _, ok := args[name]; !ok {
			args[name] = value
		}
	}
	return p.Call(t, command, args), events
}

func TestUpload(t *testing.T) {
	big := strings.Repeat("0123456789abcdef", 1200) // 19,200 bytes
	dir := t.TempDir()
	file := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	var seen string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = fmt.Sprintf("%s %s %d %d %v %q %q", r.Method, r.URL.Path, len(body), r.ContentLength, r.TransferEncoding, r.Header.Values("X-A"), r.Header.Get("Content-Type"))
		switch r.URL.Path {
		case "/bad":
			w.WriteHeader(500)
			_, _ = w.Write([]byte("no \xff\xe2\x82 room"))
		case "/see", "/again":
			http.Redirect(w, r, "/ok", map[string]int{"/see": 302, "/again": 307}[r.URL.Path])
		default:
			_, _ = w.Write([]byte("upload \xffsuccessful"))
		}
	}))
	defer s.Close()

	for _, c := range []struct {
		path, content string
		args          map[string]any
		want, seen    string
		events        []uint64
	}{
		{"/ok", "upload file contents", nil, `"upload �successful"`, `POST /ok 20 20 [] [] ""`, []uint64{20}},
		{"/ok", "a", map[string]any{"method": "PUT", "headers": map[string]string{"x-a": "b", "Content-Type": "text/x"}}, `"upload �successful"`, `PUT /ok 1 1 [] ["b"] "text/x"`, []uint64{1}},
		{"/ok", big, map[string]any{"method": "PATCH"}, `"upload �successful"`, `PATCH /ok 19200 19200 [] [] ""`, []uint64{8192, 8192, 2816}},
		{"/ok", "", nil, `"upload �successful"`, `POST /ok 0 0 [] [] ""`, nil},
		{"/bad", "a", nil, "error request failed with status code 500: no �� room", `POST /bad 1 1 [] [] ""`, []uint64{1}},
		{"/see", "a", nil, `"upload �successful"`, `GET /ok 0 0 [] [] ""`, []uint64{1}},
		{"/again", "a", nil, "error request failed with status code 307: ", `POST /again 1 1 [] [] ""`, []uint64{1}},
	} {
		args := map[string]any{"url": s.URL + c.path, "filePath": file("up", c.content)}
		for k, v := range c.args {
			args[k] = v
		}
		got, events := call(t, "upload", args)
		if got != c.want || seen != c.seen {
			t.Errorf("%s: %s\nwant %s\nthe server has %s\nwant %s", c.path, got, c.want, seen, c.seen)
		}
		var chunks []uint64
		total := uint64(0)
		for _, e := range events {
			chunks = append(chunks, e.Progress)
			if total += e.Progress; e.ProgressTotal != total || e.Total != uint64(len(c.content)) {
				t.Errorf("%s: %+v", c.path, e)
			}
		}
		if !slices.Equal(chunks, c.events) {
			t.Errorf("%s: chunks %v, want %v", c.path, chunks, c.events)
		}
	}

	missing := filepath.Join(dir, "missing")
	notFound := "error No such file or directory (os error 2)"
	folder := "error error sending request for url (" + s.URL + "/ok)"
	if runtime.GOOS == "windows" {
		notFound, folder = "error The system cannot find the file specified. (os error 2)", "error Access is denied. (os error 5)"
	}
	here := file("up", "a")
	for want, args := range map[string]map[string]any{
		notFound:              {"url": s.URL, "filePath": missing},
		folder:                {"url": s.URL + "/ok", "filePath": dir},
		"error builder error": {"url": "x", "filePath": here},
		"error builder error for url (ftp://a.b/)":                                     {"url": "ftp://a.b", "filePath": here},
		"error error sending request for url (http://127.0.0.1:1/)":                    {"url": "http://127.0.0.1:1", "filePath": here},
		"error unknown variant `GET`, expected one of `POST`, `PUT`, `PATCH`":          {"url": s.URL, "filePath": here, "method": "GET"},
		"error invalid args `headers` for command `upload`: invalid type: integer `1`": {"url": s.URL, "filePath": here, "headers": map[string]any{"a": 1}},
	} {
		if got, _ := call(t, "upload", args); !strings.Contains(got, strings.TrimPrefix(want, "error ")) || !strings.HasPrefix(got, "error ") {
			t.Errorf("%v: %s, want %s", args, got, want)
		}
	}
	for name, value := range map[string]string{"a b": "c", "a": "\n", "b": "é"} {
		if got, _ := call(t, "upload", map[string]any{"url": s.URL, "filePath": here, "headers": map[string]string{name: value}}); got != "error builder error" {
			t.Errorf("%q: %s", name, got)
		}
	}
}

func TestDownload(t *testing.T) {
	target := filepath.Join(t.TempDir(), "down")
	var seen string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = fmt.Sprintf("%s %s %q", r.Method, r.URL.Path, body)
		switch r.URL.Path {
		case "/bad":
			w.WriteHeader(400)
			_, _ = w.Write([]byte("why"))
		case "/chunked":
			_, _ = w.Write([]byte("a"))
			w.(http.Flusher).Flush()
			_, _ = w.Write([]byte("b"))
		case "/short":
			w.Header().Set("Content-Length", "9")
			_, _ = w.Write([]byte("mocked"))
		case "/empty":
		default:
			_, _ = w.Write([]byte("mocked response body"))
		}
	}))
	defer s.Close()
	for _, c := range []struct {
		path       string
		body       any
		want, seen string
		content    string
		total      uint64
	}{
		{"/mock_test", nil, "null", `GET /mock_test ""`, "mocked response body", 20},
		{"/form", "a=1", "null", `POST /form "a=1"`, "mocked response body", 20},
		{"/chunked", nil, "null", `GET /chunked ""`, "ab", 0},
		{"/empty", "", "null", `POST /empty ""`, "", 0},
		{"/bad", nil, "error request failed with status code 400: why", `GET /bad ""`, "-", 0},
		{"/short", nil, "error error decoding response body", `GET /short ""`, "", 9},
	} {
		if err := os.WriteFile(target, []byte("-"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, events := call(t, "download", map[string]any{"url": s.URL + c.path, "filePath": target, "body": c.body})
		if got != c.want || seen != c.seen {
			t.Errorf("%s: %s, want %s; the server has %s, want %s", c.path, got, c.want, seen, c.seen)
		}
		if content, err := os.ReadFile(target); err != nil || c.path != "/short" && string(content) != c.content {
			t.Errorf("%s: the file has %q, %v", c.path, content, err)
		}
		sum := uint64(0)
		for _, e := range events {
			if sum += e.Progress; e.Total != c.total || e.ProgressTotal != sum {
				t.Errorf("%s: %+v", c.path, e)
			}
		}
		if got == "null" && sum != uint64(len(c.content)) {
			t.Errorf("%s: %d bytes in %v", c.path, sum, events)
		}
	}
	if got, _ := call(t, "download", map[string]any{"url": s.URL, "filePath": filepath.Join(target, "x", "y")}); !strings.Contains(got, "(os error ") {
		t.Errorf("a file that cannot be made: %s", got)
	}
}

func TestProgressVersions(t *testing.T) {
	for _, tc := range []struct {
		version           string
		getOnly, postOnly bool
		first, second     string
	}{
		{"2.0.0", true, true, `{"progress":4,"total":4}`, `{"progress":2,"total":6}`},
		{"2.1.0", true, true, `{"progress":4,"total":4,"transferSpeed":0}`, `{"progress":2,"total":6,"transferSpeed":0}`},
		{"2.2.0", true, true, `{"progress":4,"progressTotal":4,"total":4,"transferSpeed":0}`, `{"progress":2,"progressTotal":6,"total":6,"transferSpeed":0}`},
		{"2.2.1", false, true, `{"progress":4,"progressTotal":4,"total":4,"transferSpeed":0}`, `{"progress":2,"progressTotal":6,"total":6,"transferSpeed":0}`},
		{"2.3.0", false, true, `{"progress":4,"progressTotal":4,"total":4,"transferSpeed":0}`, `{"progress":2,"progressTotal":6,"total":6,"transferSpeed":0}`},
		{"2.3.1", false, true, `{"progress":4,"progressTotal":4,"total":6,"transferSpeed":0}`, `{"progress":2,"progressTotal":6,"total":6,"transferSpeed":0}`},
		{"2.4.0", false, false, `{"progress":4,"progressTotal":4,"total":6,"transferSpeed":0}`, `{"progress":2,"progressTotal":6,"total":6,"transferSpeed":0}`},
	} {
		t.Run(tc.version, func(t *testing.T) {
			api := apiForVersion(tc.version)
			if api.getOnly != tc.getOnly || api.postOnly != tc.postOnly {
				t.Fatal(api)
			}
			var got []string
			ch := ipc.NewChannel(func(v ipc.InvokeResponseBody) error {
				got = append(got, v.JSON)
				return nil
			})
			defer ch.Close()
			p := progress{channel: ch, api: api, upload: true, total: 6, stats: startTransfer()}
			p.stats.now = func() time.Time { return p.stats.startTime }
			p.chunk(4)
			p.chunk(2)
			if want := []string{tc.first, tc.second}; !slices.Equal(got, want) {
				t.Fatalf("upload: %q, want %q", got, want)
			}
			p.upload = false
			p.stats = startTransfer()
			p.stats.now = func() time.Time { return p.stats.startTime }
			p.chunk(4)
			if want := strings.Replace(tc.first, `"total":4`, `"total":6`, 1); len(got) != 3 || got[2] != want {
				t.Fatalf("download: %q, want %q", got, want)
			}
		})
	}
}

func TestTransferStats(t *testing.T) {
	now := time.Unix(0, 0)
	s := startTransfer()
	s.startTime, s.now = now, func() time.Time { return now }
	for i, step := range []struct {
		after        time.Duration
		chunk, speed uint64
	}{
		{0, 1000, 0}, {499 * time.Millisecond, 1000, 0}, {900 * time.Microsecond, 1000, 0}, {time.Millisecond, 97000, 200 * 1024},
		{100 * time.Millisecond, 5, 200 * 1024}, {400 * time.Millisecond, 5, 0}, {time.Second, 1999, 1024},
	} {
		now = now.Add(step.after)
		if s.recordChunkTransfer(step.chunk); s.transferSpeed != step.speed {
			t.Errorf("step %d: %d bytes per second, want %d", i, s.transferSpeed, step.speed)
		}
	}
	if s.totalTransferred != 102009 {
		t.Error(s.totalTransferred)
	}
}

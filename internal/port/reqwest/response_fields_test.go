package reqwest

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/url"
)

// A JS fetch sees the origin server's headers. net/http may synthesize
// Cache-Control or consume Connection and Trailer while decoding the body.
func TestDirectHTTPResponseFields(t *testing.T) {
	const pragma = "Pragma: no-cache\r\n"
	const explicit = "Cache-Control: no-cache\r\n"
	const declare = "Trailer: X-First\r\ntrailer: X-Second, X-Last\r\n"
	const chunk = "Transfer-Encoding: chunked\r\n"
	const data = "2\r\nok\r\n0\r\nX-First: one\r\nX-Second: two\r\n\r\n"
	const hints = "HTTP/1.1 103 Early Hints\r\nCache-Control: public\r\nLink: </a>\r\n\r\n"
	const conn = "Connection: close\r\n"
	long := "X-Fill: " + strings.Repeat("a", initialRead+128) + "\r\n"
	for _, tc := range []struct {
		name, proto, prefix, fields string
		cache                       []string
		trailer, closed             bool
	}{
		{"pragma", "1.1", "", pragma, nil, false, false},
		{"older", "1.0", "", pragma, nil, false, false},
		{"explicit", "1.1", "", pragma + explicit, []string{"no-cache"}, false, false},
		{"late field", "1.1", "", pragma + long + explicit, []string{"no-cache"}, false, false},
		{"empty value", "1.1", "", pragma + "Cache-Control:\r\n", []string{""}, false, false},
		{"multiple", "1.1", "", pragma + "Cache-Control: no-store\r\nCache-Control: private\r\n", []string{"no-store", "private"}, false, false},
		{"interim", "1.1", hints, pragma, nil, false, false},
		{"connection", "1.1", "", conn, nil, false, true},
		{"trailer", "1.1", "", chunk + declare, nil, true, false},
		{"together", "1.1", hints, pragma + long + chunk + declare + conn, nil, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			end := "Content-Length: 2\r\n\r\nok"
			if tc.trailer {
				end = "\r\n" + data
			}
			s := newServer(t, func(string) string { return tc.prefix + "HTTP/" + tc.proto + " 200 OK\r\n" + tc.fields + end })
			u, err := url.Parse("http://" + s.address + "/")
			if err != nil {
				t.Fatal(err)
			}
			r, err := (&Client{NoProxy: true}).Do(t.Context(), Request{Method: "GET", URL: u})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Body.Close()
			if got := r.Header.Values("Cache-Control"); !slices.Equal(got, tc.cache) {
				t.Errorf("Cache-Control %q, want %q", got, tc.cache)
			}
			if got := r.Header.Get("Connection"); (got == "close") != tc.closed {
				t.Errorf("Connection %q", got)
			}
			if tc.trailer {
				if got := r.Header.Values("Trailer"); !slices.Equal(got, []string{"X-First", "X-Second, X-Last"}) {
					t.Errorf("Trailer %q", got)
				}
				if r.Header.Get("X-First") != "" {
					t.Error("trailing value appeared in the response headers")
				}
			}
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != "ok" {
				t.Fatalf("read body %q, error %v", body, err)
			}
			if tc.trailer && (r.Trailer.Get("X-First") != "one" || r.Trailer.Get("X-Second") != "two") {
				t.Errorf("trailers after body %v", r.Trailer)
			}
		})
	}
}

func TestDirectHTTPFieldsAcrossReads(t *testing.T) {
	const hints = "HTTP/1.1 103 Early Hints\r\nCache-Control: no-cache\r\nTrailer: X-Unrelated\r\n\r\n"
	const head = "HTTP/1.1 200 OK\r\nPragma: no-cache\r\nCoNNection:\tclose  \r\nTrailer: X-One\r\nTrailer: X-Two\r\nTransfer-Encoding: chunked\r\n\r\n"
	const body = "0\r\nCache-Control: private\r\n\r\n"
	wire := []byte(hints + head + body)
	for i := 0; i <= len(wire); i++ {
		var h responseHead
		h.observe(wire[:i])
		h.observe(wire[i:])
		got := http.Header{"Pragma": {"no-cache"}, "Cache-Control": {"no-cache"}}
		h.restore(got)
		if got.Get("Connection") != "close" || !slices.Equal(got.Values("Trailer"), []string{"X-One", "X-Two"}) || got.Get("Cache-Control") != "" {
			t.Fatalf("split at %d: %v", i, got)
		}
	}
	for _, block := range []string{"HTTP/1.1 200 OK\r\nConnection: close\r\n", "HTTP/2 200\r\n\r\n"} {
		var h responseHead
		h.observe([]byte(block))
		got := http.Header{"Pragma": {"no-cache"}, "Cache-Control": {"no-cache"}}
		h.restore(got)
		if got.Get("Connection") != "" || got.Get("Cache-Control") != "no-cache" {
			t.Fatalf("incomplete or unsupported header changed: %v", got)
		}
	}
}

package reqwest

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/url"
)

// Hyper's Client::decoder checks the response status and method before
// rejecting Transfer-Encoding on HTTP/1.0. net/http discards that field.
func TestHTTP10TransferEncoding(t *testing.T) {
	const chunked = "tRaNsFeR-EnCoDiNg: chunked\r\n"
	for _, tc := range []struct {
		method, status, fields, data string
		reject                       bool
	}{
		{"GET", "200 OK", chunked, "2\r\nok\r\n0\r\n\r\n", true},
		{"GET", "200 OK", "X-Other: Transfer-Encoding: chunked\r\nContent-Length: 2\r\n", "ok", false},
		{"GET", "200 OK", "Content-Length: 26\r\n", "Transfer-Encoding: chunked", false},
		{"GET", "200 OK", "X-Long: " + strings.Repeat("a", initialRead+36) + "\r\n" + chunked, "", true},
		{"GET", "200 OK", "Transfer-Encoding: identity\r\nContent-Length: 0\r\n", "", true},
		{"GET", "302 Found", "Location: /target\r\n" + chunked, "0\r\n\r\n", true},
		{"HEAD", "200 OK", chunked, "", false},
		{"GET", "204 No Content", chunked, "", false},
		{"GET", "304 Not Modified", chunked, "", false},
	} {
		t.Run(tc.method+" "+tc.status, func(t *testing.T) {
			s := newServer(t, func(path string) string {
				if path == "/target" {
					return ok
				}
				return "HTTP/1.0 " + tc.status + "\r\n" + tc.fields + "\r\n" + tc.data
			})
			u, err := url.Parse("http://" + s.address + "/start")
			if err != nil {
				t.Fatal(err)
			}
			result, err := (&Client{NoProxy: true}).Do(t.Context(), Request{Method: tc.method, URL: u})
			if result != nil {
				defer result.Body.Close()
			}
			if tc.reject {
				var failed *Error
				if !errors.As(err, &failed) || failed.Kind != Sending || failed.URL != u.String() || result != nil {
					t.Fatalf("response %v, error %v", result != nil, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.fields == chunked && result.Header.Get("Transfer-Encoding") != "chunked" {
				t.Fatalf("missing transfer encoding in %v", result.Header)
			}
			data, err := io.ReadAll(result.Body)
			if err != nil || string(data) != tc.data {
				t.Errorf("body %q with error %v", data, err)
			}
		})
	}
}

func TestHTTP10HeadAcrossReads(t *testing.T) {
	const hints = "HTTP/1.1 103 Early Hints\r\nLink: /abc\r\n\r\n"
	const final = "HTTP/1.0 200 OK\r\nTransfer-Encoding:\tchunked \r\n\r\n"
	const body = "Transfer-Encoding: skip\r\n"
	wire := []byte(hints + final + body)
	for i := 0; i <= len(wire); i++ {
		var h responseHead
		h.observe(wire[:i])
		h.observe(wire[i:])
		if h.state != headDone || len(h.transfer) != 1 || h.transfer[0] != "chunked" {
			t.Fatalf("split at %d: %+v", i, h)
		}
	}
}

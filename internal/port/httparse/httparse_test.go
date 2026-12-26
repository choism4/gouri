// SPDX-License-Identifier: Apache-2.0 OR MIT

package httparse

import (
	"fmt"
	"strings"
	"testing"
)

// The cases are those of httparse 1.10.1 for responses with its default settings.
func TestParseResponse(t *testing.T) {
	for in, want := range map[string]string{
		"HTTP/1.1 200 OK\r\n\r\n":                                `1 200 "OK" []`,
		"HTTP/1.0 403 Forbidden\nServer: foobar.example.com\n\n": `0 403 "Forbidden" [Server="foobar.example.com"]`,
		"HTTP/1.1 200 \r\n\r\n":                                  `1 200 "" []`,
		"HTTP/1.1 200\r\n\r\n":                                   `1 200 "" []`,
		"HTTP/1.1 200\r\nFoo: bar\r\n\r\n":                       `1 200 "" [Foo="bar"]`,
		"HTTP/1.1 101 Switching Protocols\r\n\r\n":               `1 101 "Switching Protocols" []`,
		"HTTP/1.1 200 X\xFFZ\r\n\r\n":                            `1 200 "" []`,
		"HTTP/1.1 200 X\x00Z\r\n\r\n":                            "invalid response status",
		"HTTP/1.0 200\nContent-type: text/html\n\n":              `0 200 "" [Content-type="text/html"]`,
		"HTTP/1.1 200 OK\r\nAccess-Control-Allow-Credentials : true\r\nBread: b\r\n\r\n": "invalid header name",
		"HTTP/1.1 200 OK\r\nA: b\r\n c\r\n\r\n":                                          "invalid header name",
		"HTTP/1.1 200 OK\r\n A: b\r\n\r\n":                                               "invalid header name",
		"HTTP/1.1  200  OK\r\n\r\n":                                                      "invalid response status",
		"HTTP/1.1 200 OK\r\n: hello\r\n\r\n":                                             "invalid header name",
		"HTTP/1.1 200 OK\r\nBread baguette\r\n\r\n":                                      "invalid header name",
		"HTTP/1.1 200 OK\r\nEmpty:\r\nLine: \t \r\nTail: a b \t\r\n\r\nbody":             `1 200 "OK" [Empty="" Line="" Tail="a b"]`,
		"HTTP/1.1 200 OK\r\nA: b\x01\r\n\r\n":                                            "invalid header value",
		"HTTP/1.1 200 OK\r\nA: \x01\r\n\r\n":                                             "invalid header value",
		"HTTP/1.1 200 OK\r\nA: b\rc\r\n\r\n":                                             "invalid header value",
		"HTTP/1.1 200 OK\r\n\rx":                                                         "invalid new line",
		"\rx":                                                                            "invalid new line",
		"\r\n\nHTTP/1.1 200 OK\r\n\r\n":                                                  `1 200 "OK" []`,
		"HTTP/1.1 200\rx":                                                                "invalid response status",
		"HTTP/1.1 20x OK\r\n\r\n":                                                        "invalid response status",
		"HTTP/1.1 2001 OK\r\n\r\n":                                                       "invalid response status",
		"HTTP/1.1 200 OK\rx":                                                             "invalid response status",
		"HTTP/2.0 200 OK\r\n\r\n":                                                        "invalid HTTP version",
		"HTTP/1.2 200 OK\r\n\r\n":                                                        "invalid HTTP version",
		"HTTP/1.1x200 OK\r\n\r\n":                                                        "invalid HTTP version",
		"HTTP/1.":                                                                        "partial",
		"HTTQ":                                                                           "invalid HTTP version",
		"HTTP/1.1 200 OK\r\na: 1\r\nb: 2\r\nc: 3\r\n\r\n":                                "too many headers",
	} {
		r, size, err := ParseResponse([]byte(in), 2)
		if want == `1 200 "OK" [Empty="" Line="" Tail="a b"]` {
			r, size, err = ParseResponse([]byte(in), 3)
		}
		headers := make([]string, len(r.Headers))
		for i, h := range r.Headers {
			headers[i] = fmt.Sprintf("%s=%q", h.Name, h.Value)
		}
		got := fmt.Sprintf("%d %d %q [%s]", r.Minor, r.Code, r.Reason, strings.Join(headers, " "))
		switch {
		case err != nil:
			got = err.Error()
		case size == 0:
			got = "partial"
		case strings.TrimSuffix(in, "body") != in[:size]:
			t.Errorf("%q: %d bytes", in, size)
		}
		if got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
		if err == nil && size > 0 {
			for i := range size { // no beginning of a response is a response or an error
				if _, n, err := ParseResponse([]byte(in[:i]), 3); n != 0 || err != nil {
					t.Errorf("%q: %d %v", in[:i], n, err)
				}
			}
		}
	}
}

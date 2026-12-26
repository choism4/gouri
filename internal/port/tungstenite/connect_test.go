// SPDX-License-Identifier: MIT OR Apache-2.0

package tungstenite

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log"
	"net"
	nethttp "net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/http"
)

func TestAcceptKey(t *testing.T) {
	if got := acceptKey("dGhlIHNhbXBsZSBub25jZQ=="); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Error(got)
	}
}

func set(t *testing.T, r *Request, name, value string) {
	t.Helper()
	v, err := http.ParseHeaderValue(value)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Insert(http.MustParseHeaderName(name), v)
}

func TestGenerateRequest(t *testing.T) {
	r, err := NewRequest("ws://me:secret@localhost:3012/getCaseCount?a=b#c")
	if err != nil {
		t.Fatal(err)
	}
	set(t, r, "sec-websocket-key", "A70tsIbeMZUbJHh5BWFw6Q==")
	for _, h := range [][2]string{{"x-a", "é"}, {"ORIGIN", "null"}, {"Sec-Websocket-protocol", "one, two"}} {
		set(t, r, h[0], h[1])
	}
	got, key, err := generateRequest(r)
	want := "GET /getCaseCount?a=b HTTP/1.1\r\nHost: localhost:3012\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Key: A70tsIbeMZUbJHh5BWFw6Q==\r\nSec-WebSocket-Protocol: one, two\r\nOrigin: null\r\nx-a: é\r\n\r\n"
	if err != nil || string(got) != want || key != "A70tsIbeMZUbJHh5BWFw6Q==" {
		t.Errorf("%q %v\nwant %q", got, err, want)
	}
	set(t, r, "upgrade", "é\"")
	if _, _, err := generateRequest(r); err == nil || err.Error() != `UTF-8 encoding error: failed to convert header to a str for header name 'Upgrade' with value: "\xc3\xa9\""` {
		t.Error(err)
	}
	r.Header.RemoveStr("Upgrade")
	if _, _, err := generateRequest(r); err == nil || err.Error() != "WebSocket protocol error: Missing, duplicated or incorrect header upgrade" {
		t.Error(err)
	}
}

// answer runs a server that gives one connection to f.
func answer(t *testing.T, f func(net.Conn, *bufio.Reader)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer l.Close()
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		f(c, bufio.NewReader(c))
	}()
	return l.Addr().String()
}

func connect(address string, change func(*Request), security *tls.Config) (*Conn, error) {
	r, err := NewRequest(address)
	if err != nil {
		return nil, err
	}
	if change != nil {
		change(r)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return Connect(ctx, r, DefaultConfig(), security)
}

func TestConnectErrors(t *testing.T) {
	// The answer has KEY where the right key belongs.
	const good = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: WebSocket\r\nConnection: upgrade\r\nSec-WebSocket-Accept: KEY\r\n"
	for _, c := range []struct{ answer, protocol, want string }{
		{good + "\r\n\x81\x02hi", "", "1 \"hi\"\nWebSocket protocol error: Connection reset without closing handshake"},
		{good + "Sec-WebSocket-Protocol: two\r\n\r\n", "one, two", "WebSocket protocol error: Connection reset without closing handshake"},
		{good + "Sec-WebSocket-Protocol: three\r\n\r\n", "one, two", "WebSocket protocol error: SubProtocol error: Server sent an invalid subprotocol"},
		{good + "Sec-WebSocket-Protocol: one\r\n\r\n", "", "WebSocket protocol error: SubProtocol error: Server sent a subprotocol but none was requested"},
		{good + "\r\n", "one", "WebSocket protocol error: SubProtocol error: Server sent no subprotocol"},
		{strings.Replace(good, "KEY", "KEY=", 1) + "\r\n", "", `WebSocket protocol error: Key mismatch in "Sec-WebSocket-Accept" header`},
		{strings.Replace(good, "upgrade", "keep-alive, Upgrade", 1) + "\r\n", "", `WebSocket protocol error: No "Connection: upgrade" header`},
		{strings.Replace(good, "WebSocket", "h2c", 1) + "\r\n", "", `WebSocket protocol error: No "Upgrade: websocket" header`},
		{"HTTP/1.1 404 Nowhere\r\n\r\n", "", "HTTP error: 404 Not Found"},
		{"HTTP/1.1 599 Odd\r\n\r\n", "", "HTTP error: 599 <unknown status code>"},
		{"HTTP/1.1 099 Odd\r\n\r\n", "", "HTTP format error: invalid status code"},
		{"HTTP/1.0 101 OK\r\n\r\n", "", "WebSocket protocol error: HTTP version must be 1.1 or higher"},
		{"SSH-2.0-OpenSSH_9.9\r\n", "", "WebSocket protocol error: httparse error: invalid HTTP version"},
		{"HTTP/1.1 101 OK\r\n" + strings.Repeat("a: b\r\n", 125) + "\r\n", "", "Space limit exceeded: Too many headers"},
		{"HTTP/1.1 101 OK\r\n" + strings.Repeat("a: "+strings.Repeat("b", 1000)+"\r\n", 70) + "\r\n", "", "Attack attempt detected"},
		{"HTTP/1.1 101 OK\r\n", "", "WebSocket protocol error: Handshake not finished"},
	} {
		address := answer(t, func(conn net.Conn, r *bufio.Reader) {
			request, err := nethttp.ReadRequest(r)
			if err != nil {
				return
			}
			_, _ = io.WriteString(conn, strings.Replace(c.answer, "KEY", acceptKey(request.Header.Get("Sec-WebSocket-Key")), 1))
		})
		conn, err := connect("ws://"+address, func(r *Request) {
			if c.protocol != "" {
				set(t, r, "Sec-WebSocket-Protocol", c.protocol)
			}
		}, nil)
		var got string
		if err != nil {
			got = err.Error()
		} else {
			got = readAll(conn)
		}
		if got != c.want {
			t.Errorf("%.80q: %s\nwant %s", c.answer, got, c.want)
		}
	}

	refused, missing := "Connection refused (os error 61)", "failed to lookup address information: nodename nor servname provided, or not known"
	switch runtime.GOOS {
	case "linux":
		refused, missing = "Connection refused (os error 111)", "failed to lookup address information: Name or service not known"
	case "windows":
		refused, missing = "(os error 10061)", "(os error 11001)"
	}
	for address, want := range map[string]string{
		"":                    "HTTP format error: empty string",
		"ws://a b":            "HTTP format error: invalid uri character",
		"/a":                  "URL error: No host name in the URL",
		"ws://a@":             "HTTP format error: invalid authority",
		"localhost":           "URL error: URL scheme not supported",
		"http://localhost":    "URL error: URL scheme not supported",
		"http://127.0.0.1:1":  "IO error: " + refused,
		"ws://127.0.0.1:1":    "IO error: " + refused,
		"ws://gouri.invalid/": "IO error: " + missing,
	} {
		if _, err := connect(address, nil, nil); err == nil || err.Error() != want && (runtime.GOOS != "windows" || !strings.HasSuffix(err.Error(), want[len("IO error: "):])) {
			if address == "ws://gouri.invalid/" && err != nil && strings.Contains(err.Error(), "Temporary failure") {
				continue // there is no network
			}
			t.Errorf("%q: %v, want %s", address, err, want)
		}
	}
}

func TestSecureConnection(t *testing.T) {
	s := httptest.NewUnstartedServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		conn, _, err := nethttp.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n\x81\x02hi", acceptKey(r.Header.Get("Sec-WebSocket-Key")))
		if r.URL.Path == "/cut" {
			_ = conn.(*tls.Conn).NetConn().Close()
		}
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()
	pool := x509.NewCertPool()
	pool.AddCert(s.Certificate())
	trusted := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	port := s.Listener.Addr().(*net.TCPAddr).Port
	for path, want := range map[string]string{
		"":     "WebSocket protocol error: Connection reset without closing handshake",
		"/cut": "IO error: peer closed connection without sending TLS close_notify: https://docs.rs/rustls/latest/rustls/manual/_03_howto/index.html#unexpected-eof",
	} {
		c, err := connect(fmt.Sprintf("wss://127.0.0.1:%d%s", port, path), nil, trusted)
		if err != nil {
			t.Fatal(err)
		}
		if got := readAll(c); got != "1 \"hi\"\n"+want {
			t.Error(got)
		}
	}
	if trusted.ServerName != "" {
		t.Error("the configuration of the caller has changed")
	}
	if _, err := connect(fmt.Sprintf("wss://127.0.0.1:%d", port), nil, nil); err == nil || err.Error() != "IO error: invalid peer certificate: UnknownIssuer" {
		t.Error(err)
	}
	other := trusted.Clone()
	other.ServerName = "other.example"
	if _, err := connect(fmt.Sprintf("wss://127.0.0.1:%d", port), nil, other); err == nil ||
		!strings.HasPrefix(err.Error(), `IO error: invalid peer certificate: certificate not valid for name "other.example"; certificate is only valid for DnsName("`) {
		t.Error(err)
	}
	start, end := s.Certificate().NotBefore.Unix(), s.Certificate().NotAfter.Unix()
	for now, want := range map[int64]string{
		start - 60: fmt.Sprintf("certificate not valid yet: verification time %d (UNIX), but certificate is not valid before %d (60 seconds in future)", start-60, start),
		end + 60:   fmt.Sprintf("certificate expired: verification time %d (UNIX), but certificate is not valid after %d (60 seconds ago)", end+60, end),
	} {
		other := trusted.Clone()
		other.Time = func() time.Time { return time.Unix(now, 0) }
		if _, err := connect(fmt.Sprintf("wss://127.0.0.1:%d", port), nil, other); err == nil || err.Error() != "IO error: invalid peer certificate: "+want {
			t.Errorf("%v, want %s", err, want)
		}
	}
	plain := answer(t, func(c net.Conn, r *bufio.Reader) {
		_, _ = io.WriteString(c, "HTTP/1.1 400 Bad Request\r\n\r\n")
		_, _ = io.Copy(io.Discard, r) // Windows drops the answer if the connection is closed before the request was read.
	})
	if _, err := connect("wss://"+plain, nil, nil); err == nil || err.Error() != "IO error: received corrupt message of type InvalidContentType" {
		t.Error(err)
	}
	silent := answer(t, func(c net.Conn, r *bufio.Reader) { _, _ = r.ReadByte() })
	if _, err := connect("wss://"+silent, nil, nil); err == nil || err.Error() != "IO error: tls handshake eof" &&
		!strings.Contains(err.Error(), "reset by peer") && !strings.HasSuffix(err.Error(), "(os error 10053)") && !strings.HasSuffix(err.Error(), "(os error 10054)") {
		t.Error(err)
	}
}

// The other side takes nothing before it is read, as an echo with large messages does.
func TestReadingWhileSending(t *testing.T) {
	const size = 8 << 20
	address := answer(t, func(conn net.Conn, r *bufio.Reader) {
		request, err := nethttp.ReadRequest(r)
		if err != nil {
			return
		}
		fmt.Fprintf(conn, "HTTP/1.1 101 S\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n\x89\x00", acceptKey(request.Header.Get("Sec-WebSocket-Key")))
		for range 2 {
			_, _ = conn.Write(append([]byte{0x82, 127, 0, 0, 0, 0, 0, size >> 16, 0, 0}, make([]byte, size)...))
		}
		_, _ = io.CopyN(io.Discard, r, 2*size)
		_, _ = conn.Write([]byte{0x88, 0})
		_, _ = io.Copy(io.Discard, r)
	})
	c, err := connect("ws://"+address, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	sent := make(chan error, 2)
	for range 2 {
		go func() { sent <- c.Send(Message{Kind: Binary, Data: make([]byte, size)}) }()
	}
	read := 0
	for {
		m, err := c.Read()
		if err != nil {
			t.Fatal(err)
		}
		if m.Kind == Close {
			break
		}
		read += len(m.Data)
	}
	if err := <-sent; err != nil || <-sent != nil || read != 2*size {
		t.Error(read, err)
	}
}

func TestValidServerName(t *testing.T) {
	for name, want := range map[string]bool{
		"localhost": true, "a.b.": true, "xn--9t4b11yi5a.com": true, "a_b.c": true, "1.a": true, "127.0.0.1": true, "::1": true, "a-b": true,
		"": false, ".": false, "a..b": false, "-a": false, "a-": false, "a-.b": false, "1.2": false, "1.2.": false, "a.1": false, "a b": false, "한": false,
		"::1%eth0": false, strings.Repeat("a", 63): true, strings.Repeat("a", 64): false, strings.Repeat("a.", 127): false,
	} {
		if got := validServerName(name); got != want {
			t.Errorf("%q: %t", name, got)
		}
	}
}

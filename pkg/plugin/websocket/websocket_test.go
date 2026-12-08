package websocket_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	nethttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin/websocket"
)

// --- a minimal RFC 6455 test server -------------------------------------

type srvConn struct {
	nc net.Conn
	br *bufio.Reader
	mu sync.Mutex
}

func (c *srvConn) write(op byte, fin bool, payload []byte, masked bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b0 := op
	if fin {
		b0 |= 0x80
	}
	hdr := []byte{b0}
	mbit := byte(0)
	if masked {
		mbit = 0x80
	}
	switch l := len(payload); {
	case l < 126:
		hdr = append(hdr, mbit|byte(l))
	case l <= 0xFFFF:
		hdr = append(hdr, mbit|126, byte(l>>8), byte(l))
	default:
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(l))
		hdr = append(append(hdr, mbit|127), b[:]...)
	}
	if masked {
		hdr = append(hdr, 0, 0, 0, 0)
	}
	_, _ = c.nc.Write(append(hdr, payload...))
}

// read returns the next client frame; client frames must be masked.
func (c *srvConn) read(t *testing.T) (byte, []byte) {
	var h [2]byte
	if _, err := io.ReadFull(c.br, h[:]); err != nil {
		return 0xFF, nil
	}
	if h[1]&0x80 == 0 {
		t.Errorf("client frame is not masked")
	}
	l := uint64(h[1] & 0x7F)
	if l == 126 {
		var b [2]byte
		_, _ = io.ReadFull(c.br, b[:])
		l = uint64(binary.BigEndian.Uint16(b[:]))
	} else if l == 127 {
		var b [8]byte
		_, _ = io.ReadFull(c.br, b[:])
		l = binary.BigEndian.Uint64(b[:])
	}
	var mask [4]byte
	_, _ = io.ReadFull(c.br, mask[:])
	p := make([]byte, l)
	_, _ = io.ReadFull(c.br, p)
	for i := range p {
		p[i] ^= mask[i%4]
	}
	return h[0] & 0x0F, p
}

type server struct {
	*httptest.Server
	mu      sync.Mutex
	headers []nethttp.Header
	uris    []string
}

func newServer(t *testing.T, handle func(*srvConn)) *server {
	s := &server{}
	s.Server = httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		s.mu.Lock()
		s.headers = append(s.headers, r.Header.Clone())
		s.uris = append(s.uris, r.RequestURI)
		s.mu.Unlock()
		if r.URL.Path == "/reject" {
			nethttp.Error(w, "no", 403)
			return
		}
		key := r.Header.Get("Sec-WebSocket-Key")
		h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		nc, brw, err := w.(nethttp.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " +
			base64.StdEncoding.EncodeToString(h[:]) + "\r\n\r\n")
		_ = brw.Flush()
		c := &srvConn{nc: nc, br: brw.Reader}
		defer nc.Close()
		handle(c)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *server) wsURL(path string) string {
	return "ws" + strings.TrimPrefix(s.URL, "http") + path
}

// echo answers text with text, binary with binary, and scripts a few cases.
func echo(t *testing.T) func(*srvConn) {
	return func(c *srvConn) {
		for {
			op, p := c.read(t)
			switch op {
			case 0x1:
				switch string(p) {
				case "fragments":
					c.write(0x1, false, []byte("hel"), false)
					c.write(0x9, true, []byte("mid"), false) // control frame between fragments
					c.write(0x0, true, []byte("lo"), false)
				case "ping-me":
					c.write(0x9, true, []byte{1, 2}, false)
				case "close-me":
					c.write(0x8, true, append([]byte{0x0F, 0xA1}, "bye"...), false)
				case "masked":
					c.write(0x1, true, []byte("x"), true)
				default:
					c.write(0x1, true, p, false)
				}
			case 0x2:
				c.write(0x2, true, p, false)
			case 0xA:
				c.write(0x1, true, []byte("got pong "+strconv.Itoa(len(p))), false)
			case 0x8:
				c.write(0x8, true, p, false)
				return
			default:
				return
			}
		}
	}
}

// --- IPC plumbing ---------------------------------------------------------

type sink struct {
	mu   sync.Mutex
	msgs []string
	ends int
	cond *sync.Cond
}

var (
	msgRe = regexp.MustCompile(`runCallback\(\d+,\{message:(.*),index:\d+\}\);\}\}\)\(\);$`)
	endRe = regexp.MustCompile(`runCallback\(\d+,\{end:true,index:\d+\}\)`)
)

func newSink() *sink {
	s := &sink{}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func (s *sink) eval(_ string, js string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if endRe.MatchString(js) {
		s.ends++
		return nil
	}
	if m := msgRe.FindStringSubmatch(js); m != nil {
		var v json.RawMessage
		if err := json.Unmarshal([]byte(m[1]), &v); err == nil {
			var c bytes.Buffer
			_ = json.Compact(&c, v)
			s.msgs = append(s.msgs, c.String())
		}
	}
	return nil
}

func (s *sink) wait(t *testing.T, n int) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.msgs) < n {
		if time.Now().After(deadline) {
			t.Fatalf("got %d channel messages %v, want %d", len(s.msgs), s.msgs, n)
		}
		s.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
		s.mu.Lock()
	}
	return append([]string(nil), s.msgs...)
}

func (s *sink) waitEnd(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		ends := s.ends
		s.mu.Unlock()
		if ends > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the channel was never ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func router(t *testing.T, p *websocket.Plugin, capability string) *ipc.Router {
	t.Helper()
	r := ipc.NewRouter()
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

func call(r *ipc.Router, cmd string, args any) core.InvokeResponse {
	raw, _ := json.Marshal(args)
	ctx := ipc.WithOrigin(ipc.WithNativeWindowLabel(context.Background(), "main"), "gouri://localhost")
	return r.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: cmd, Args: raw})
}

func connect(t *testing.T, r *ipc.Router, url string, config any) uint32 {
	t.Helper()
	args := map[string]any{"url": url, "onMessage": "__CHANNEL__:5"}
	if config != nil {
		args["config"] = config
	}
	resp := call(r, websocket.CmdConnect, args)
	if !resp.OK {
		t.Fatalf("connect(%s): %s", url, resp.Error)
	}
	b, _ := json.Marshal(resp.Data)
	id, _ := strconv.ParseUint(string(b), 10, 32)
	return uint32(id)
}

func send(t *testing.T, r *ipc.Router, id uint32, typ string, data any) core.InvokeResponse {
	t.Helper()
	return call(r, websocket.CmdSend, map[string]any{"id": id, "message": map[string]any{"type": typ, "data": data}})
}

// --- tests ------------------------------------------------------------------

func TestWebSocketMessagesRoundTrip(t *testing.T) {
	srv := newServer(t, echo(t))
	s := newSink()
	r := router(t, websocket.New(websocket.WithWindowEval(s.eval)), `{"identifier":"default","windows":["main"],"permissions":["websocket:default"]}`)

	id := connect(t, r, srv.wsURL("/chat?room=1"), map[string]any{"headers": [][2]string{{"Authorization", "Bearer t"}}})
	if got := srv.headers[0].Get("Authorization"); got != "Bearer t" {
		t.Fatalf("Authorization header = %q", got)
	}
	for _, step := range []struct {
		typ  string
		data any
	}{
		{"Text", "hello"},
		{"Binary", []int{0, 255, 7}},
		{"Text", "fragments"},
		{"Text", "ping-me"},
		{"Pong", []int{9, 9, 9}},
	} {
		if resp := send(t, r, id, step.typ, step.data); !resp.OK {
			t.Fatalf("send %v: %s", step, resp.Error)
		}
		time.Sleep(20 * time.Millisecond) // keep the server's replies in order
	}
	// Pings are delivered and also answered automatically (the echo server
	// reports each pong it gets), like tungstenite.
	got := s.wait(t, 8)
	want := map[string]int{
		`{"type":"Text","data":"hello"}`:       2, // echo + reassembled fragments
		`{"type":"Binary","data":[0,255,7]}`:   1,
		`{"type":"Ping","data":[109,105,100]}`: 1, // control frame between fragments
		`{"type":"Ping","data":[1,2]}`:         1,
		`{"type":"Text","data":"got pong 3"}`:  2, // auto pong to "mid" + the explicit Pong
		`{"type":"Text","data":"got pong 2"}`:  1, // auto pong to [1,2]
	}
	for _, m := range got {
		want[m]--
	}
	for m, n := range want {
		if n != 0 {
			t.Fatalf("message %s count off by %d (all: %v)", m, n, got)
		}
	}

	// The server's close is echoed, delivered, and the connection removed.
	send(t, r, id, "Text", "close-me")
	got = s.wait(t, 9)
	if got[8] != `{"type":"Close","data":{"code":4001,"reason":"bye"}}` {
		t.Fatalf("close message = %s", got[8])
	}
	s.waitEnd(t)
	if resp := send(t, r, id, "Text", "x"); resp.OK || !strings.Contains(resp.Error, "connection not found for the given id") {
		t.Fatalf("send after close: %+v", resp)
	}
}

func TestWebSocketClientDisconnectAndErrors(t *testing.T) {
	srv := newServer(t, echo(t))
	s := newSink()
	r := router(t, websocket.New(websocket.WithWindowEval(s.eval)), "")

	id := connect(t, r, srv.wsURL("/"), nil)
	if resp := send(t, r, id, "Close", map[string]any{"code": 1000, "reason": "Disconnected by client"}); !resp.OK {
		t.Fatal(resp.Error)
	}
	got := s.wait(t, 1)
	if got[0] != `{"type":"Close","data":{"code":1000,"reason":"Disconnected by client"}}` {
		t.Fatalf("close reply = %s", got[0])
	}
	s.waitEnd(t)

	// A masked server frame is a protocol error; its text is the message.
	s2 := newSink()
	r2 := router(t, websocket.New(websocket.WithWindowEval(s2.eval)), "")
	id2 := connect(t, r2, srv.wsURL("/"), nil)
	send(t, r2, id2, "Text", "masked")
	if got := s2.wait(t, 1); !strings.Contains(got[0], "Received a masked frame from server") {
		t.Fatalf("masked frame: %v", got)
	}

	// maxMessageSize applies to received messages.
	s3 := newSink()
	r3 := router(t, websocket.New(websocket.WithWindowEval(s3.eval)), "")
	id3 := connect(t, r3, srv.wsURL("/"), map[string]any{"maxMessageSize": 4})
	send(t, r3, id3, "Text", "too long")
	if got := s3.wait(t, 1); !strings.Contains(got[0], "Message too long") {
		t.Fatalf("maxMessageSize: %v", got)
	}

	for _, bad := range []string{"http://example.com/", "ftp://x/", "not a url", srv.wsURL("/reject")} {
		if resp := call(r, websocket.CmdConnect, map[string]any{"url": bad, "onMessage": "__CHANNEL__:1"}); resp.OK {
			t.Errorf("connect(%q) succeeded", bad)
		}
	}
	if resp := send(t, r, 12345, "Text", "x"); resp.OK || !strings.Contains(resp.Error, "connection not found for the given id: 12345") {
		t.Fatalf("unknown id: %+v", resp)
	}
}

// Upstream has no URL scope here: websocket:default allows any URL. When a
// capability attaches URL entries, Gouri enforces them.
func TestWebSocketCapabilityScope(t *testing.T) {
	srv := newServer(t, echo(t))
	s := newSink()
	open := router(t, websocket.New(websocket.WithWindowEval(s.eval)), `{"identifier":"default","windows":["main"],"permissions":["websocket:default"]}`)
	connect(t, open, srv.wsURL("/anything"), nil)

	scoped := router(t, websocket.New(websocket.WithWindowEval(s.eval)), `{"identifier":"default","windows":["main"],"permissions":[
	  {"identifier":"websocket:allow-connect","allow":[{"url":"`+srv.wsURL("/ok/*")+`"}],"deny":[{"url":"`+srv.wsURL("/ok/private")+`"}]},
	  "websocket:allow-send"]}`)
	connect(t, scoped, srv.wsURL("/ok/room"), nil)
	for _, u := range []string{srv.wsURL("/other"), srv.wsURL("/ok/private"), srv.wsURL("/ok/../other")} {
		if resp := call(scoped, websocket.CmdConnect, map[string]any{"url": u, "onMessage": "__CHANNEL__:1"}); resp.OK || !strings.Contains(resp.Error, "url not allowed") {
			t.Errorf("connect(%s) = %+v, want url not allowed", u, resp)
		}
	}
	denied := router(t, websocket.New(websocket.WithWindowEval(s.eval)), `{"identifier":"default","windows":["main"],"permissions":["websocket:allow-send"]}`)
	if resp := call(denied, websocket.CmdConnect, map[string]any{"url": srv.wsURL("/"), "onMessage": "__CHANNEL__:1"}); resp.OK {
		t.Fatal("connect allowed without websocket:allow-connect")
	}
}

// The handshake sends the canonical path and query once escaped.
func TestWebSocketHandshakeRequestTarget(t *testing.T) {
	srv := newServer(t, echo(t))
	s := newSink()
	r := router(t, websocket.New(websocket.WithWindowEval(s.eval)), "")
	for _, tc := range []struct{ path, want string }{
		{"/a%20b?q=1%202", "/a%20b?q=1%202"},
		{"/a b", "/a%20b"},
		{"/x/%2e%2e/y", "/y"},
		{"", "/"},
	} {
		connect(t, r, srv.wsURL(tc.path), nil)
		srv.mu.Lock()
		got := srv.uris[len(srv.uris)-1]
		srv.mu.Unlock()
		if got != tc.want {
			t.Errorf("connect(%q) requested %q, want %q", tc.path, got, tc.want)
		}
	}
}

// Every IPv4 and IPv6 spelling of a denied host is refused before dialing.
func TestWebSocketIPLiteralFormsCannotBypassDeny(t *testing.T) {
	srv := newServer(t, echo(t))
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	s := newSink()
	r := router(t, websocket.New(websocket.WithWindowEval(s.eval)), `{"identifier":"default","windows":["main"],"permissions":[
	  {"identifier":"websocket:default","allow":[{"url":"ws://*:*"}],"deny":[{"url":"ws://127.0.0.1:*"},{"url":"ws://[\\:\\:1]:*"}]}]}`)
	for _, host := range []string{"127.0.0.1", "0x7f.1", "127.1", "2130706433", "0x7f000001", "0177.0.0.1", "127.0.0.1.",
		"[0:0:0:0:0:0:0:1]", "[0000::0001]", "[::0:1]"} {
		u := "ws://" + host + ":" + port + "/"
		if resp := call(r, websocket.CmdConnect, map[string]any{"url": u, "onMessage": "__CHANNEL__:1"}); resp.OK || !strings.Contains(resp.Error, "url not allowed") {
			t.Errorf("connect(%s) = %+v, want url not allowed", u, resp)
		}
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.uris) != 0 {
		t.Fatalf("a denied host reached the server: %v", srv.uris)
	}
}

// localhost. and IPv4-mapped IPv6 are refused by a localhost/127.0.0.1 deny.
func TestWebSocketLoopbackAliasesCannotBypassDeny(t *testing.T) {
	srv := newServer(t, echo(t))
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	s := newSink()
	r := router(t, websocket.New(websocket.WithWindowEval(s.eval)), `{"identifier":"default","windows":["main"],"permissions":[
	  {"identifier":"websocket:default","allow":[{"url":"ws://*:*"}],"deny":[{"url":"ws://localhost:*"},{"url":"ws://127.0.0.1:*"}]}]}`)
	for _, host := range []string{"localhost.", "[::ffff:7f00:1]", "[::ffff:127.0.0.1]"} {
		u := "ws://" + host + ":" + port + "/"
		if resp := call(r, websocket.CmdConnect, map[string]any{"url": u, "onMessage": "__CHANNEL__:1"}); resp.OK || !strings.Contains(resp.Error, "url not allowed") {
			t.Errorf("connect(%s) = %+v, want url not allowed", u, resp)
		}
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.uris) != 0 {
		t.Fatalf("a denied loopback alias reached the server: %v", srv.uris)
	}
}

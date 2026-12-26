package websocket

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	nethttp "net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	opContinuation = 0x0
	opText         = 0x1
	opBinary       = 0x2
	opClose        = 0x8
	opPing         = 0x9
	opPong         = 0xA

	// Defaults of tungstenite's WebSocketConfig.
	defaultMaxMessageSize = 64 << 20
	defaultMaxFrameSize   = 16 << 20

	acceptGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
)

// Error texts follow tungstenite's Display output where the guest code may
// see them.
var (
	errConnectionClosed = errors.New("Connection closed normally")
	errAlreadyClosed    = errors.New("Trying to work with closed connection")
)

type limits struct {
	maxMessage int64 // <= 0: unlimited
	maxFrame   int64 // <= 0: unlimited
}

// frame is one received message (after reassembly).
type message struct {
	op   byte
	data []byte
}

// conn is a client WebSocket connection (RFC 6455) without extensions.
type conn struct {
	nc  net.Conn
	br  *bufio.Reader
	lim limits

	// Fragmented message being reassembled; control frames may arrive
	// between its frames (read goroutine only).
	inFrag   bool
	fragOp   byte
	fragData []byte

	wmu        sync.Mutex
	sentClose  bool
	recvClosed bool
}

// dial opens a client connection to a canonical ws:// or wss:// URL.
func dial(ctx context.Context, u *url.URL, headers nethttp.Header, lim limits, tlsConfig *tls.Config) (*conn, *nethttp.Response, error) {
	host := u.Host
	port := u.Port()
	if port == "" {
		if u.Scheme == "wss" {
			host = net.JoinHostPort(u.Hostname(), "443")
		} else {
			host = net.JoinHostPort(u.Hostname(), "80")
		}
	}
	var d net.Dialer
	nc, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, nil, fmt.Errorf("IO error: %v", err)
	}
	if u.Scheme == "wss" {
		cfg := &tls.Config{}
		if tlsConfig != nil {
			cfg = tlsConfig.Clone()
		}
		if cfg.ServerName == "" {
			cfg.ServerName = u.Hostname()
		}
		tc := tls.Client(nc, cfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = nc.Close()
			return nil, nil, fmt.Errorf("TLS error: %v", err)
		}
		nc = tc
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = nc.SetDeadline(dl)
	}

	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	key := base64.StdEncoding.EncodeToString(keyBytes)
	// The request target is the canonical URL's path and query as they are
	// already escaped; Request.Write sends RequestURI().
	target := &url.URL{Path: u.Path, RawPath: u.RawPath, RawQuery: u.RawQuery}
	req := &nethttp.Request{
		Method:     nethttp.MethodGet,
		URL:        target,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     nethttp.Header{},
		Host:       u.Host,
	}
	if req.URL.Path == "" {
		req.URL.Path = "/"
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", key)
	for k, vs := range headers {
		req.Header[k] = vs
	}
	if err := req.Write(nc); err != nil {
		_ = nc.Close()
		return nil, nil, fmt.Errorf("IO error: %v", err)
	}
	br := bufio.NewReader(nc)
	resp, err := nethttp.ReadResponse(br, req)
	if err != nil {
		_ = nc.Close()
		return nil, nil, fmt.Errorf("IO error: %v", err)
	}
	if resp.StatusCode != nethttp.StatusSwitchingProtocols {
		_ = nc.Close()
		return nil, resp, fmt.Errorf("HTTP error: %d %s", resp.StatusCode, nethttp.StatusText(resp.StatusCode))
	}
	if !strings.EqualFold(resp.Header.Get("Upgrade"), "websocket") || !headerHasToken(resp.Header, "Connection", "upgrade") {
		_ = nc.Close()
		return nil, resp, errors.New("WebSocket protocol error: No \"Upgrade: websocket\" in server reply")
	}
	h := sha1.Sum([]byte(key + acceptGUID))
	if resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(h[:]) {
		_ = nc.Close()
		return nil, resp, errors.New("WebSocket protocol error: Key mismatch in \"Sec-WebSocket-Accept\" header")
	}
	_ = nc.SetDeadline(time.Time{})
	return &conn{nc: nc, br: br, lim: lim}, resp, nil
}

func headerHasToken(h nethttp.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, t := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(t), token) {
				return true
			}
		}
	}
	return false
}

func (c *conn) writeFrame(op byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.sentClose {
		return errAlreadyClosed
	}
	if op == opClose {
		c.sentClose = true
	}
	var hdr [14]byte
	hdr[0] = 0x80 | op
	n := 2
	l := len(payload)
	switch {
	case l < 126:
		hdr[1] = 0x80 | byte(l)
	case l <= 0xFFFF:
		hdr[1] = 0x80 | 126
		binary.BigEndian.PutUint16(hdr[2:], uint16(l))
		n = 4
	default:
		hdr[1] = 0x80 | 127
		binary.BigEndian.PutUint64(hdr[2:], uint64(l))
		n = 10
	}
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	copy(hdr[n:], mask[:])
	n += 4
	buf := make([]byte, n+l)
	copy(buf, hdr[:n])
	for i, b := range payload {
		buf[n+i] = b ^ mask[i%4]
	}
	if _, err := c.nc.Write(buf); err != nil {
		return fmt.Errorf("IO error: %v", err)
	}
	return nil
}

func closePayload(code uint16, reason string) []byte {
	p := make([]byte, 2+len(reason))
	binary.BigEndian.PutUint16(p, code)
	copy(p[2:], reason)
	return p
}

// readMessage returns the next data or control message. Pings are answered
// with a pong, and a close is echoed, like tungstenite.
func (c *conn) readMessage() (message, error) {
	for {
		var h [2]byte
		if _, err := io.ReadFull(c.br, h[:]); err != nil {
			return message{}, c.ioErr(err)
		}
		fin := h[0]&0x80 != 0
		if h[0]&0x70 != 0 {
			return message{}, errors.New("WebSocket protocol error: Reserved bits are non-zero")
		}
		op := h[0] & 0x0F
		if h[1]&0x80 != 0 {
			return message{}, errors.New("WebSocket protocol error: Received a masked frame from server")
		}
		length := uint64(h[1] & 0x7F)
		switch length {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(c.br, b[:]); err != nil {
				return message{}, c.ioErr(err)
			}
			length = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(c.br, b[:]); err != nil {
				return message{}, c.ioErr(err)
			}
			length = binary.BigEndian.Uint64(b[:])
		}
		control := op >= 0x8
		if control && (length > 125 || !fin) {
			return message{}, errors.New("WebSocket protocol error: Control frame too big (payload must be 125 bytes or less)")
		}
		if c.lim.maxFrame > 0 && length > uint64(c.lim.maxFrame) {
			return message{}, fmt.Errorf("Space limit exceeded: Message too long: %d > %d", length, c.lim.maxFrame)
		}
		if !control && c.lim.maxMessage > 0 && uint64(len(c.fragData))+length > uint64(c.lim.maxMessage) {
			return message{}, fmt.Errorf("Space limit exceeded: Message too long: %d > %d", uint64(len(c.fragData))+length, c.lim.maxMessage)
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(c.br, payload); err != nil {
			return message{}, c.ioErr(err)
		}
		switch op {
		case opPing:
			_ = c.writeFrame(opPong, payload)
			return message{op: opPing, data: payload}, nil
		case opPong:
			return message{op: opPong, data: payload}, nil
		case opClose:
			if len(payload) == 1 {
				return message{}, errors.New("WebSocket protocol error: Invalid close sequence")
			}
			if len(payload) > 2 && !utf8.Valid(payload[2:]) {
				return message{}, errors.New("UTF-8 encoding error")
			}
			c.wmu.Lock()
			c.recvClosed = true
			replied := c.sentClose
			c.wmu.Unlock()
			if !replied {
				if len(payload) >= 2 {
					_ = c.writeFrame(opClose, payload[:2])
				} else {
					_ = c.writeFrame(opClose, nil)
				}
			}
			return message{op: opClose, data: payload}, nil
		case opText, opBinary:
			if c.inFrag {
				return message{}, errors.New("WebSocket protocol error: Received a new message while waiting for continuation frames")
			}
			if fin {
				if op == opText && !utf8.Valid(payload) {
					return message{}, errors.New("UTF-8 encoding error")
				}
				return message{op: op, data: payload}, nil
			}
			c.inFrag, c.fragOp, c.fragData = true, op, payload
		case opContinuation:
			if !c.inFrag {
				return message{}, errors.New("WebSocket protocol error: Continue frame but nothing to continue")
			}
			c.fragData = append(c.fragData, payload...)
			if fin {
				m := message{op: c.fragOp, data: c.fragData}
				c.inFrag, c.fragData = false, nil
				if m.op == opText && !utf8.Valid(m.data) {
					return message{}, errors.New("UTF-8 encoding error")
				}
				return m, nil
			}
		default:
			return message{}, fmt.Errorf("WebSocket protocol error: Unknown opcode: %d", op)
		}
	}
}

func (c *conn) ioErr(err error) error {
	c.wmu.Lock()
	done := c.recvClosed || c.sentClose
	c.wmu.Unlock()
	if done && (errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed)) {
		return errConnectionClosed
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return errors.New("WebSocket protocol error: Connection reset without closing handshake")
	}
	return fmt.Errorf("IO error: %v", err)
}

func (c *conn) close() error { return c.nc.Close() }

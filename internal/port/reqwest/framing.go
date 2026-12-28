package reqwest

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"sync/atomic"
)

// net/http decodes chunked responses, but can combine several chunks in
// one Read. Hyper exposes them separately. For plain HTTP/1, observe the
// sizes on the same connection, without touching the request or decoding
// the payload ourselves. TLS, proxies and custom dialers stay with net/http.
type directHTTP struct{}
type readConn struct {
	net.Conn
	watch  atomic.Pointer[readWatch]
	stream atomic.Pointer[framing]
}

type readWatch struct {
	last atomic.Pointer[firstRead]
}

type firstRead struct {
	n    int
	body []byte
}

func (c *readConn) Read(b []byte) (int, error) {
	if s := c.stream.Load(); s != nil {
		return s.read(c.Conn, b)
	}
	n, err := c.Conn.Read(b)
	// A transport can start waiting for a response before GotConn.
	// Save only the bytes following the head in the last buffered read.
	if w := c.watch.Load(); n > 0 && w != nil && len(b) <= initialRead {
		var first *firstRead
		// An informational response can share a read with the final head.
		block := b[:n]
		for {
			before, after, found := bytes.Cut(block, []byte("\r\n\r\n"))
			if !found {
				break
			}
			if !bytes.HasPrefix(before, []byte("HTTP/1.1 1")) {
				first = &firstRead{n, bytes.Clone(after)}
				break
			}
			block = after
		}
		w.last.Store(first)
	}
	return n, err
}

func watchHTTP1(ctx context.Context, t *http.Transport) (context.Context, func(*http.Response) chunkReader) {
	if t.Dial != nil || t.DialContext != nil || t.ReadBufferSize != initialRead {
		return ctx, func(*http.Response) chunkReader { return chunkReader{} }
	}
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := new(net.Dialer).DialContext(ctx, network, addr)
		if err != nil || ctx.Value(directHTTP{}) == nil {
			return c, err
		}
		return &readConn{Conn: c}, nil
	}
	var conn *readConn
	var watch *readWatch
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		conn, _ = info.Conn.(*readConn)
		if conn != nil {
			watch = new(readWatch)
			conn.watch.Store(watch)
		}
	}})
	return ctx, func(r *http.Response) chunkReader {
		var c chunkReader
		if conn == nil {
			return c
		}
		conn.watch.Store(nil)
		h := watch.last.Swap(nil)
		if r.ProtoMajor != 1 || r.Body == http.NoBody || h == nil || bytes.HasPrefix(h.body, []byte("HTTP/")) {
			return c
		}
		if len(r.TransferEncoding) == 1 && r.TransferEncoding[0] == "chunked" {
			s := &framing{conn: conn, size: readSize{next: initialRead}}
			s.size.record(h.n)
			s.observe(h.body)
			c.stream = s
		} else if len(h.body) == 0 {
			// A separate header read doesn't use any of the first body buffer.
			c.next = initialRead
			c.record(h.n)
		} else {
			c.head = h.n - len(h.body)
		}
		return c
	}
}

// framing remembers the lengths, never an alternate representation of
// the response body. Only net/http validates the framing and trailers.
type framing struct {
	conn      *readConn
	pending   error
	size      readSize
	line      []byte
	left      uint64
	stop      bool
	parts     []int
	buf, rest []byte
}

func (s *framing) observe(p []byte) {
	for len(p) > 0 && !s.stop {
		if s.left > 0 {
			n := int(min(s.left, uint64(len(p))))
			s.parts = append(s.parts, n)
			s.left -= uint64(n)
			p = p[n:]
			continue
		}
		line, tail, found := bytes.Cut(p, []byte{'\n'})
		if len(s.line)+len(line) > 4096 {
			s.stop = true
			return
		}
		s.line = append(s.line, line...)
		if !found {
			return
		}
		line, _, _ = bytes.Cut(s.line, []byte(";"))
		line = bytes.TrimSpace(line)
		p = tail
		s.line = s.line[:0]
		if len(line) == 0 {
			continue
		}
		n, err := strconv.ParseUint(string(line), 16, 64)
		if err != nil || n == 0 {
			s.stop = true
			return
		}
		s.left = n
	}
}

func (s *framing) read(src io.Reader, p []byte) (int, error) {
	if len(s.rest) > 0 {
		n := copy(p, s.rest)
		s.rest = s.rest[n:]
		return n, nil
	}
	if s.pending != nil {
		return 0, s.pending
	}
	if s.stop {
		return src.Read(p)
	}
	room := s.size.room()
	if cap(s.buf) < room {
		s.buf = make([]byte, room)
	}
	n, err := src.Read(s.buf[:room])
	s.size.record(n)
	s.observe(s.buf[:n])
	k := copy(p, s.buf[:n])
	s.rest = s.buf[k:n]
	if len(s.rest) > 0 {
		s.pending = err
		return k, nil
	}
	return k, err
}

// Probe for one decoded byte when a chunk header isn't buffered yet.
// After that, return only bytes already received in this socket read.
// Never wait for another packet to complete a progress notification.
func (s *framing) chunk(body io.Reader, reuse []byte) ([]byte, error) {
	// Regular Body readers have no need to retain a queue of sizes.
	if s.conn != nil {
		s.conn.stream.Store(s)
		s.conn = nil
	}
	var first [1]byte
	n := 0
	if len(s.parts) == 0 {
		var err error
		for n == 0 && err == nil {
			n, err = body.Read(first[:])
		}
		if err != nil || len(s.parts) == 0 {
			if n == 0 {
				return nil, err
			}
			return first[:n], err
		}
	}
	size := s.parts[0]
	s.parts = s.parts[1:]
	if cap(reuse) <= size {
		reuse = make([]byte, size+1)
	}
	copy(reuse, first[:n])
	k, err := io.ReadFull(body, reuse[n:size])
	if k+n == 0 {
		return nil, err
	}
	return reuse[:k+n], err
}

package reqwest

import (
	"bytes"
	"context"
	"errors"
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
	header responseHead
	last   atomic.Pointer[firstRead]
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
		w.header.observe(b[:n])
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

type headState uint8

const (
	readStatus headState = iota
	skipInterim
	readFields
	headSkipped
	headDone
)

// Keep the few fields net/http consumes or synthesizes. They are
// observable in a plugin's fetch result. net/http remains responsible
// for validating the response, decoding its body and reading trailers.
type responseHead struct {
	state                         headState
	partial                       []byte
	transfer, connection, trailer []string
	cacheControl                  bool
}

func (h *responseHead) observe(block []byte) {
	for h.state != headDone && h.state != headSkipped && len(block) > 0 {
		line, rest, ok := bytes.Cut(block, []byte{'\n'})
		if !ok {
			h.partial = append(h.partial, line...)
			return
		}
		block = rest
		if h.partial != nil {
			line = append(h.partial, line...)
			h.partial = nil
		}
		line = bytes.TrimSuffix(line, []byte{'\r'})
		switch h.state {
		case readStatus:
			// A 1xx (except 101) is followed by another status line.
			version, status, _ := bytes.Cut(line, []byte{' '})
			status = bytes.TrimLeft(status, " ")
			switch {
			case len(status) >= 3 && status[0] == '1' && string(status[:3]) != "101":
				h.state = skipInterim
			case string(version) == "HTTP/1.0" || string(version) == "HTTP/1.1":
				h.state = readFields
			default:
				h.state = headSkipped
			}
		case skipInterim:
			if len(line) == 0 {
				h.state = readStatus
			}
		case readFields:
			if len(line) == 0 {
				h.state = headDone
				return
			}
			k, v, ok := bytes.Cut(line, []byte{':'})
			if !ok {
				continue
			}
			switch {
			case bytes.EqualFold(k, []byte("Cache-Control")):
				h.cacheControl = true
			case bytes.EqualFold(k, []byte("Connection")):
				h.connection = append(h.connection, string(bytes.Trim(v, " \t")))
			case bytes.EqualFold(k, []byte("Trailer")):
				h.trailer = append(h.trailer, string(bytes.Trim(v, " \t")))
			case bytes.EqualFold(k, []byte("Transfer-Encoding")):
				h.transfer = append(h.transfer, string(bytes.Trim(v, " \t")))
			}
		}
	}
}

// Do not infer any missing fields from a partial observation. In particular
// preserve an explicit Cache-Control even if its value is "no-cache".
func (h *responseHead) restore(fields http.Header) {
	if h.state != headDone {
		return
	}
	if !h.cacheControl && fields.Get("Pragma") == "no-cache" && fields.Get("Cache-Control") == "no-cache" {
		fields.Del("Cache-Control")
	}
	if len(h.connection) > 0 && fields["Connection"] == nil {
		fields["Connection"] = h.connection
	}
	if len(h.trailer) > 0 && fields["Trailer"] == nil {
		fields["Trailer"] = h.trailer
	}
}

// Each request has its own transport and can follow redirects. Validate a
// response before accepting cookies or following its Location header.
type observedTransport struct {
	*http.Transport
	chunks chunkReader
}

func watchHTTP1(t *http.Transport) *observedTransport {
	if t.Dial == nil && t.DialContext == nil && t.ReadBufferSize == initialRead {
		t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := new(net.Dialer).DialContext(ctx, network, addr)
			if err != nil || ctx.Value(directHTTP{}) == nil {
				return c, err
			}
			return &readConn{Conn: c}, nil
		}
	}
	return &observedTransport{Transport: t}
}

func (t *observedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	var conn *readConn
	var watch *readWatch
	ctx := httptrace.WithClientTrace(request.Context(), &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		conn, _ = info.Conn.(*readConn)
		if conn != nil {
			watch = new(readWatch)
			conn.watch.Store(watch)
		}
	}})
	t.chunks = chunkReader{}
	r, err := t.Transport.RoundTrip(request.WithContext(ctx))
	if conn == nil {
		return r, err
	}
	conn.watch.Store(nil)
	if err != nil {
		return nil, err
	}
	if r.ProtoMajor == 1 && r.ProtoMinor == 0 && len(watch.header.transfer) > 0 {
		// hyper 1.13.1, proto/h1/role.rs, Client::decoder. HEAD and responses
		// that cannot carry a body retain the field as metadata.
		status := r.StatusCode
		if request.Method != http.MethodHead && status >= 200 && status != http.StatusNoContent && status != http.StatusNotModified &&
			!(request.Method == http.MethodConnect && status < 300) {
			r.Body.Close()
			return nil, errors.New("unexpected transfer-encoding on HTTP/1.0 response")
		}
		r.Header["Transfer-Encoding"] = watch.header.transfer
	}
	watch.header.restore(r.Header)
	t.chunks = watch.chunks(conn, r)
	return r, nil
}

func (watch *readWatch) chunks(conn *readConn, r *http.Response) chunkReader {
	var c chunkReader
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

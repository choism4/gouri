// Copyright (c) 2014-2026 Sean McArthur
// SPDX-License-Identifier: MIT

package reqwest

import "math/bits"

// The HTTP/1 read strategy follows hyper 1.13.1, src/proto/h1/io.rs.
// The size of a read is observable both in JS ReadableStreams and in the
// progress events of download and updater. Never wait to fill the buffer.
const (
	initialRead = 8192
	maxRead     = initialRead + 4096*100
)

type chunkReader struct {
	next     int
	decrease bool
	pending  error
}

func (c *chunkReader) record(n int) {
	previous := 1 << (bits.Len(uint(c.next)) - 2)
	switch {
	case n >= c.next:
		c.next = min(c.next*2, maxRead)
		c.decrease = false
	case n >= previous:
		c.decrease = false
	case c.decrease:
		c.next = max(previous, initialRead)
		c.decrease = false
	default:
		c.decrease = true
	}
}

// ReadChunk returns one body chunk or io.EOF. Callers that have finished
// with the previous chunk may pass it back to reuse its storage. As with
// Body.Read only one goroutine can be reading the response.
func (r *Response) ReadChunk(reuse []byte) ([]byte, error) {
	c := &r.chunks
	if c.pending != nil {
		return nil, c.pending
	}
	first := c.next == 0
	if first {
		c.next = 64 << 10
		if r.ProtoMajor == 1 {
			c.next = initialRead
		}
	}
	if cap(reuse) <= c.next {
		// The HTTP plugin appends a one-byte stream marker.
		reuse = make([]byte, c.next+1)
	}
	for {
		n, err := r.Body.Read(reuse[:c.next])
		if n == 0 {
			if err != nil {
				return nil, err
			}
			continue
		}
		// Some readers deliver the last bytes and a failure together.
		// Return the bytes before reporting that failure to the consumer.
		c.pending = err
		if r.ProtoMajor == 1 {
			read := n
			if first && n < initialRead {
				read += r.headSize()
			}
			c.record(read)
		}
		return reuse[:n], nil
	}
}

// net/http and hyper both buffer the head with the start of the body.
// net/http exposes only decoded headers. Count their standard wire size
// to recognize a full first buffer. Split headers, unusual whitespace and
// socket scheduling can all change where a network read ends.
func (r *Response) headSize() int {
	n := len(r.Proto) + 1 + len(r.Status) + 4
	for name, values := range r.Header {
		for _, value := range values {
			n += len(name) + len(value) + 4
		}
	}
	if r.Close && r.ProtoMinor == 1 && r.Header.Get("Connection") == "" {
		n += len("Connection: close\r\n")
	}
	if len(r.TransferEncoding) > 0 {
		n += len("Transfer-Encoding: chunked\r\n")
	}
	return n
}

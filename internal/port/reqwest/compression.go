// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package reqwest

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// tower-http 0.6.11 WrapBody::INTERNAL_BUF_CAPACITY.
const decodedChunk = 4096

// Decoders are reqwest's opt-in content decoders. The two external
// libraries are linked only by projects which enable their Cargo feature.
type Decoders struct {
	Legacy        bool // reqwest 0.12 through 0.12.24 used its own Decoder
	Gzip, Deflate bool
	Brotli, Zstd  func(io.Reader) (io.ReadCloser, error)
}

func (d Decoders) chunkSize() int {
	if d.Legacy {
		return 8192
	}
	return decodedChunk
}

var legacyOrder = [...]string{"gzip", "br", "zstd", "deflate"}

// reqwest 0.12.25 switched to tower-http's decompression layer.
func (d Decoders) acceptEncoding() string {
	if !d.Gzip && !d.Deflate && d.Brotli == nil && d.Zstd == nil {
		return ""
	}
	order, sep := [...]string{"zstd", "gzip", "deflate", "br"}, ","
	if d.Legacy {
		order, sep = legacyOrder, ", "
	}
	names := order[:0]
	for _, name := range order {
		if d.decoder(name) != nil {
			names = append(names, name)
		}
	}
	return strings.Join(names, sep)
}

func (d Decoders) decoder(encoding string) func(io.Reader) (io.ReadCloser, error) {
	switch encoding {
	case "gzip":
		if d.Gzip {
			return openGzip
		}
	case "deflate":
		if d.Deflate {
			return zlib.NewReader
		}
	case "br":
		return d.Brotli
	case "zstd":
		return d.Zstd
	}
	return nil
}

// The older client tests all header values in its own preference order.
// tower-http matches only the first value, including on empty responses.
func (d Decoders) encoding(r *http.Response) string {
	if !d.Legacy {
		return r.Header.Get("Content-Encoding")
	}
	if r.Header.Get("Content-Length") != "0" {
		for _, name := range legacyOrder {
			if d.decoder(name) != nil && (slices.Contains(r.Header.Values("Content-Encoding"), name) ||
				slices.Contains(r.Header.Values("Transfer-Encoding"), name) || slices.Contains(r.TransferEncoding, name)) {
				return name
			}
		}
	}
	return ""
}

func (d Decoders) apply(r *http.Response, stream *framing) bool {
	encoding := d.encoding(r)
	open := d.decoder(encoding)
	if open == nil {
		return false
	}
	r.Header.Del("Content-Encoding")
	r.Header.Del("Content-Length")
	b := &decodedBody{source: r.Body, open: open, length: r.ContentLength, stream: stream, encoding: encoding, size: d.chunkSize()}
	r.ContentLength = -1
	r.Uncompressed = true
	r.Body = b
	return true
}

func openGzip(src io.Reader) (io.ReadCloser, error) {
	r, err := gzip.NewReader(src)
	if err != nil {
		return nil, err
	}
	// tower-http enables multiple members only for zstd.
	r.Multistream(false)
	return r, nil
}

// Opening a decoder may read or fail. Wait for the application's first
// read so fetch_send can deliver the status and the cancellation handle.
type decodedBody struct {
	size                  int
	source                io.ReadCloser
	length                int64
	stream                *framing
	encoding              string
	input                 encodedInput
	buffer                *bufio.Reader
	seen, delivered, work int
	ready                 []byte
	open                  func(io.Reader) (io.ReadCloser, error)
	mu                    sync.Mutex
	reader                io.ReadCloser
	err                   error
}

func (b *decodedBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return 0, b.err
	}
	if len(p) == 0 {
		return 0, nil
	}
	if b.reader == nil && len(b.ready) == 0 {
		if b.err = b.start(); b.err != nil {
			return 0, b.err
		}
	}
	if len(b.ready) > 0 {
		n := copy(p, b.ready)
		b.ready = b.ready[n:]
		return n, nil
	}
	n, err := b.reader.Read(p)
	b.err = err
	if err == zlib.ErrChecksum {
		return 0, err
	}
	return n, err
}

// Go's blocking readers can wait for another packet even when a partial
// compressed block already produced data. Deliver bytes from the first
// buffered fragments without waiting for that packet. Bound both the
// replay cost and the output. Larger responses continue with one decoder.
func (b *decodedBody) start() error {
	if b.buffer == nil {
		b.input = encodedInput{source: b.source, stream: b.stream}
		b.buffer = bufio.NewReader(&b.input)
	}
	r := b.buffer
	var src io.Reader = r
	for b.seen < r.Size() && b.work < initialRead && b.delivered < b.size {
		// Peek fills only until the next fragment arrives.
		_, err := r.Peek(b.seen + 1)
		if err != nil && err != io.EOF {
			return err
		}
		b.seen = r.Buffered()
		if b.seen == 0 {
			return io.EOF
		}
		prefix, _ := r.Peek(b.seen)
		if b.input.eof || err == io.EOF || int64(b.seen) == b.length {
			src = bytes.NewBuffer(prefix)
			break
		}
		// Brotli already returns data from a partial input block.
		if b.encoding == "br" {
			break
		}
		b.work += len(prefix)
		buf, err := b.fragment(prefix)
		if err != io.ErrUnexpectedEOF && !(b.encoding == "zstd" && err == io.EOF) && err != nil {
			// A complete gzip or deflate member, or an invalid stream.
			break
		}
		b.work += len(buf)
		if len(buf) > b.delivered {
			b.ready = buf[b.delivered:]
			b.delivered = len(buf)
			return nil
		}
	}
	var err error
	b.reader, err = b.open(src)
	if err == nil && b.delivered != 0 {
		_, err = io.CopyN(io.Discard, b.reader, int64(b.delivered))
	}
	return err
}

func (b *decodedBody) fragment(prefix []byte) ([]byte, error) {
	r, err := b.open(bytes.NewBuffer(prefix))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	buf := make([]byte, b.size)
	n := 0
	for n < len(buf) {
		m, err := r.Read(buf[n:])
		n += m
		if err != nil {
			return buf[:n], err
		}
		if m == 0 {
			return nil, io.ErrNoProgress
		}
	}
	return buf, nil
}

func (b *decodedBody) Close() error {
	// A simultaneous Read can be blocked on the network.
	err := b.source.Close()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.err = http.ErrBodyReadAfterClose
	if b.reader != nil {
		if e := b.reader.Close(); err == nil {
			err = e
		}
		b.reader = nil
	}
	return err
}

// encodedInput passes through one compressed chunk at a time.
type encodedInput struct {
	source      io.Reader
	stream      *framing
	chunk, rest []byte
	eof         bool
	pending     error
}

func (s *encodedInput) Read(p []byte) (int, error) {
	if len(s.rest) == 0 {
		if s.pending != nil {
			return 0, s.pending
		}
		if s.stream == nil || s.stream.stop && len(s.stream.parts) == 0 {
			n, err := s.source.Read(p)
			s.eof = err == io.EOF
			return n, err
		}
		chunk, err := s.stream.chunk(s.source, s.chunk)
		if len(chunk) == 0 {
			return 0, err
		}
		s.chunk, s.rest, s.pending = chunk, chunk, err
	}
	n := copy(p, s.rest)
	s.rest = s.rest[n:]
	return n, nil
}

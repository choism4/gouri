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
	b := &decodedBody{source: r.Body, open: open, length: r.ContentLength, stream: stream, encoding: encoding}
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
	source   io.ReadCloser
	length   int64
	stream   *framing
	encoding string
	input    encodedInput
	open     func(io.Reader) (io.ReadCloser, error)
	mu       sync.Mutex
	reader   io.ReadCloser
	err      error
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
	if b.reader == nil {
		if b.err = b.start(); b.err != nil {
			return 0, b.err
		}
	}
	n, err := b.reader.Read(p)
	b.err = err
	if err == zlib.ErrChecksum {
		return 0, err
	}
	return n, err
}

func (b *decodedBody) start() error {
	b.input = encodedInput{source: b.source, stream: b.stream}
	r := bufio.NewReaderSize(&b.input, initialRead)
	if _, err := r.Peek(1); err != nil {
		return err
	}
	var err error
	if b.input.eof || int64(r.Buffered()) == b.length {
		prefix, _ := r.Peek(r.Buffered())
		b.reader, err = b.open(bytes.NewBuffer(prefix))
	} else if b.encoding == "gzip" || b.encoding == "deflate" {
		b.reader, err = b.inflate(r)
	} else {
		b.reader, err = b.open(r)
	}
	return err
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

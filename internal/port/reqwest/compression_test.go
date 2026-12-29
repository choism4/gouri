// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package reqwest

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"

	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/tauriplugin/httpbrotli"
	"github.com/choism4/gouri/pkg/tauriplugin/httpzstd"
)

var decoders = Decoders{Gzip: true, Deflate: true, Brotli: httpbrotli.Open, Zstd: httpzstd.Open}

func TestAcceptEncoding(t *testing.T) {
	for _, tc := range []struct {
		d    Decoders
		want string
	}{
		{Decoders{}, ""},
		{Decoders{Gzip: true, Deflate: true}, "gzip,deflate"},
		{Decoders{Brotli: httpbrotli.Open, Zstd: httpzstd.Open}, "zstd,br"},
		{decoders, "zstd,gzip,deflate,br"},
	} {
		if got := tc.d.acceptEncoding(); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestCompressedFetch(t *testing.T) {
	const plain = "first 한글\x00\xff"
	wire, _ := hex.DecodeString("1f8b08000000000000ff4bcb2c2a2e51783b75ceab1d0d0cff01231334470e000000")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/gzip", http.StatusFound)
			return
		}
		w.Header().Set("X-Accept", r.Header.Get("Accept-Encoding"))
		w.Header().Set("Content-Encoding", strings.TrimPrefix(r.URL.Path, "/"))
		_, _ = w.Write(wire)
	}))
	defer s.Close()
	for _, tc := range []struct {
		path, method, accept, want string
		codecs                     Decoders
		decoded                    bool
	}{
		{"/gzip", "GET", "", "", Decoders{}, false},
		{"/GZIP", "GET", "", "gzip", Decoders{Gzip: true}, false},
		{"/gzip", "GET", "", "deflate", Decoders{Deflate: true}, false},
		{"/redirect", "GET", "", "zstd,gzip,deflate,br", decoders, true},
		{"/gzip", "GET", "identity", "identity", decoders, true},
		{"/gzip", "HEAD", "", "zstd,gzip,deflate,br", decoders, true},
	} {
		h := http.Header{}
		if tc.accept != "" {
			h.Set("Accept-Encoding", tc.accept)
		}
		u, err := url.Parse(s.URL + tc.path)
		if err != nil {
			t.Fatal(err)
		}
		c := Client{NoProxy: true, Decoders: tc.codecs}
		res, err := c.Do(t.Context(), Request{URL: u, Method: tc.method, Header: h})
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		expected := string(wire)
		if tc.decoded {
			expected = plain
		}
		if tc.method == "HEAD" {
			expected = ""
		}
		if err != nil || string(data) != expected || res.Header.Get("X-Accept") != tc.want || h.Get("Accept-Encoding") != tc.accept ||
			res.Uncompressed != tc.decoded || (res.Header.Get("Content-Encoding") != "") == tc.decoded || (res.Header.Get("Content-Length") != "") == tc.decoded || (res.ContentLength < 0) != tc.decoded {
			t.Errorf("%s %s: %q, %v, %v, length %d", tc.method, tc.path, data, err, res.Header, res.ContentLength)
		}
	}
}

// A source which fails immediately if the client waits for the next
// fragment before returning data to the caller.
type gatedReader struct {
	data  []byte
	limit int
}

func (r *gatedReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	if r.limit <= 0 {
		return 0, errors.New("reader waited for the next fragment")
	}
	n := copy(p, r.data[:r.limit])
	r.data = r.data[n:]
	r.limit -= n
	return n, nil
}

func decodedForTest(t *testing.T, encoding string, src io.ReadCloser, size int) *Response {
	t.Helper()
	r := &http.Response{Header: http.Header{"Content-Encoding": {encoding}}, Body: src, ContentLength: int64(size), ProtoMajor: 1}
	if !decoders.apply(r, nil) {
		t.Fatal("encoding disabled", encoding)
	}
	return &Response{Response: r, chunks: chunkReader{readSize: readSize{next: decodedChunk}, decoded: true}}
}

func TestDecodedFragments(t *testing.T) {
	// Tauri 2.13.1, tauri-plugin-http 2.10.0: the server waited for an
	// acknowledgement after each part, both with and without chunking.
	const plain = "first 한글\x00\xff"
	for _, tc := range []struct {
		encoding, wire string
		first          int
	}{
		{"gzip", "1f8b08000000000000ff4bcb2c2a2e51783b75ceab1d0d0cff01231334470e000000", 14},
		{"deflate", "789c4bcb2c2a2e51783b75ceab1d0d0cff0133fc0788", 6},
		{"br", "8f0680666972737420ed959ceab88000ff03", 6},
		{"zstd", "28b52ffd0458710000666972737420ed959ceab88000ff7d79a638", 12},
	} {
		t.Run(tc.encoding, func(t *testing.T) {
			data, _ := hex.DecodeString(tc.wire)
			for _, length := range []int{-1, len(data)} {
				g := &gatedReader{data: data}
				res := decodedForTest(t, tc.encoding, io.NopCloser(g), length)
				var got []byte
				for i, limit := range []int{tc.first, 4, 4, len(data) - tc.first - 8} {
					g.limit = limit
					one, err := res.ReadChunk(nil)
					if err != nil || len(one) != []int{3, 4, 4, 3}[i] {
						t.Fatalf("fragment %d: %x, %v", i, one, err)
					}
					got = append(got, one...)
				}
				if _, err := res.ReadChunk(nil); err != io.EOF || string(got) != plain {
					t.Fatalf("body %x, %v", got, err)
				}
				_ = res.Body.Close()
			}
		})
	}
}

func encodeForTest(t *testing.T, encoding string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	var w io.WriteCloser
	switch encoding {
	case "gzip":
		w = gzip.NewWriter(&buf)
	case "deflate":
		w = zlib.NewWriter(&buf)
	case "br":
		w = brotli.NewWriterLevel(&buf, 2)
	case "zstd":
		var err error
		w, err = zstd.NewWriter(&buf, zstd.WithEncoderConcurrency(1))
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDecodedBody(t *testing.T) {
	for _, encoding := range []string{"gzip", "br", "zstd", "deflate"} {
		t.Run(encoding, func(t *testing.T) {
			for _, size := range []int{0, 1, 4096, 13457, 1 << 20} {
				data := bytes.Repeat([]byte("0"), size)
				wire := encodeForTest(t, encoding, data)
				res := decodedForTest(t, encoding, io.NopCloser(bytes.NewReader(wire)), len(wire))
				var got []byte
				var chunks []int
				for {
					chunk, err := res.ReadChunk(nil)
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatal(size, err)
					}
					if len(chunk) == 0 || len(chunk) > decodedChunk {
						t.Fatal(size, len(chunk))
					}
					chunks = append(chunks, len(chunk))
					got = append(got, chunk...)
				}
				_ = res.Body.Close()
				if !bytes.Equal(got, data) || size == 13457 && !slices.Equal(chunks, []int{4096, 4096, 4096, 1169}) {
					t.Fatalf("size %d, got %d in %v", size, len(got), chunks)
				}
			}
			for _, input := range [][]byte{nil, []byte("bad")} {
				res := decodedForTest(t, encoding, io.NopCloser(bytes.NewReader(input)), len(input))
				got, err := io.ReadAll(res.Body)
				_ = res.Body.Close()
				if (err == nil) != (input == nil) || len(got) != 0 {
					t.Errorf("input %q: %x %v", input, got, err)
				}
			}
			first := encodeForTest(t, encoding, []byte("first"))
			next := encodeForTest(t, encoding, []byte("second"))
			wire := append(first, next...)
			res := decodedForTest(t, encoding, io.NopCloser(bytes.NewReader(wire)), len(wire))
			got, err := io.ReadAll(res.Body)
			_ = res.Body.Close()
			want := "first"
			if encoding == "zstd" {
				want += "second"
			}
			if err != nil || string(got) != want {
				t.Errorf("concatenated: %q, %v", got, err)
			}
		})
	}
}

func TestDecodedCloseDuringRead(t *testing.T) {
	for _, encoding := range []string{"gzip", "br", "zstd", "deflate"} {
		in, out := io.Pipe()
		res := decodedForTest(t, encoding, in, -1)
		done := make(chan error, 1)
		go func() { _, err := io.ReadAll(res.Body); done <- err }()
		wire := encodeForTest(t, encoding, []byte("part"))
		if _, err := out.Write(wire[:2]); err != nil {
			t.Fatal(err)
		}
		go res.Body.Close()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: missing read error", encoding)
			}
		case <-time.After(2 * time.Second):
			t.Errorf("%s: close blocked", encoding)
		}
		_ = out.Close()
	}
}

func TestLegacyDecoders(t *testing.T) {
	before := decoders
	before.Legacy = true
	if before.chunkSize() != 8192 || decoders.chunkSize() != 4096 {
		t.Fatal("wrong read size")
	}
	if got := before.acceptEncoding(); got != "gzip, br, zstd, deflate" {
		t.Errorf("legacy encodings %s", got)
	}
	for _, tc := range []struct {
		names          []string
		size, old, now string
	}{
		{[]string{"deflate", "gzip"}, "25", "gzip", "deflate"},
		{[]string{"other", "br"}, "25", "br", ""},
		{[]string{"gzip, br"}, "25", "", ""},
		{[]string{"gzip"}, "0", "", "gzip"},
	} {
		for _, d := range []Decoders{before, decoders} {
			header := http.Header{"Content-Encoding": tc.names, "Content-Length": {tc.size}}
			r := &http.Response{Header: header, Body: http.NoBody}
			got := ""
			if d.apply(r, nil) {
				got = r.Body.(*decodedBody).encoding
			}
			want := tc.now
			if d.Legacy {
				want = tc.old
			}
			if got != want {
				t.Errorf("legacy %t, names %q length %s: got %s, want %s", d.Legacy, tc.names, tc.size, got, want)
			}
		}
	}
}

// After split().freeze() tower-http and the old ReaderStream only offer
// the remaining capacity. A short packet does not allocate a new buffer.
func TestDecodedChunkRemainder(t *testing.T) {
	for _, size := range []int{decodedChunk, 8192} {
		data := bytes.Repeat([]byte{1}, size*2+11)
		g := &gatedReader{data: data, limit: 137}
		r := &Response{Response: &http.Response{Body: io.NopCloser(g), ProtoMajor: 1}, chunks: chunkReader{readSize: readSize{next: size}, decoded: true}}
		var buf []byte
		for i, expect := range []int{137, size - 137, size, 11} {
			if i == 1 {
				g.limit = len(g.data)
			}
			var err error
			buf, err = r.ReadChunk(buf)
			if err != nil || len(buf) != expect {
				t.Fatalf("size %d chunk %d: got %d and %v, want %d", size, i, len(buf), err, expect)
			}
		}
		if _, err := r.ReadChunk(buf); err != io.EOF {
			t.Errorf("end: %v", err)
		}
	}
}

// Permit the next wire fragment only after the caller has received
// the preceding bytes, even beyond a decoder or output buffer boundary.
func TestDecodedAcrossBuffers(t *testing.T) {
	data := make([]byte, 12633)
	_, _ = rand.New(rand.NewSource(73)).Read(data)
	for _, encoding := range []string{"zstd", "br", "deflate", "gzip"} {
		t.Run(encoding, func(t *testing.T) {
			wire := encodeForTest(t, encoding, data)
			for _, size := range []int{decodedChunk, 8192} {
				for _, length := range []int{-1, len(wire)} {
					src := &gatedReader{data: wire}
					res := decodedForTest(t, encoding, io.NopCloser(src), length)
					defer res.Body.Close()
					res.chunks.next = size
					var got []byte
					prev := 0
					for _, end := range []int{1307, 2651, 4088, 5325, 7121, 9704, len(wire)} {
						src.limit += end - prev
						prev = end
						for len(got) < end-48 {
							chunk, err := res.ReadChunk(nil)
							if err != nil {
								t.Fatalf("capacity %d, wire %d: read %d before %v", size, end, len(got), err)
							}
							got = append(got, chunk...)
						}
					}
					for {
						chunk, err := res.ReadChunk(nil)
						if err == io.EOF {
							break
						}
						if err != nil {
							t.Fatal(err)
						}
						got = append(got, chunk...)
					}
					if !bytes.Equal(got, data) {
						t.Fatalf("incorrect response after %d bytes", len(got))
					}
				}
			}
		})
	}
}

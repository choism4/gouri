// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package reqwest

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"
	"math/rand"
	"testing"
)

type packetReader struct {
	io.Reader
	limit int
}

func (s packetReader) Read(p []byte) (int, error) {
	return s.Reader.Read(p[:min(s.limit, len(p))])
}

func deflateStream(t testing.TB, codec string, level int, data []byte, flush bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	var w interface {
		io.WriteCloser
		Flush() error
	}
	var err error
	if codec == "gzip" {
		var gz *gzip.Writer
		gz, err = gzip.NewWriterLevel(&buf, level)
		if err == nil {
			gz.Name = "data"
			gz.Comment = "fragmented"
			gz.Extra = []byte{1, 2, 3}
		}
		w = gz
	} else {
		w, err = zlib.NewWriterLevel(&buf, level)
	}
	if err != nil {
		t.Fatal(err)
	}
	for len(data) > 0 {
		n := len(data)
		if flush {
			n = min(n, 7109)
		}
		if _, err = w.Write(data[:n]); err != nil {
			t.Fatal(err)
		}
		data = data[n:]
		if flush {
			if err = w.Flush(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFragmentInflater(t *testing.T) {
	rng := rand.New(rand.NewSource(614))
	random := make([]byte, 83513)
	_, _ = rng.Read(random)
	mixed := bytes.Clone(random)
	for i := range mixed {
		mixed[i] &= 31
	}
	mixed = append(mixed, mixed[len(mixed)-32000:]...)
	mixed = append(mixed, bytes.Repeat([]byte("a"), 68407)...)
	for _, codec := range []string{"deflate", "gzip"} {
		for _, data := range [][]byte{nil, []byte("first 한글 文字"), random, mixed} {
			for _, level := range []int{gzip.NoCompression, gzip.HuffmanOnly, gzip.BestSpeed, gzip.DefaultCompression, gzip.BestCompression} {
				for _, flush := range []bool{false, true} {
					wire := deflateStream(t, codec, level, data, flush)
					for _, packet := range []int{1, 79, 8192} {
						in := packetReader{bytes.NewReader(wire), packet}
						r := decodedForTest(t, codec, io.NopCloser(in), -1)
						got, err := io.ReadAll(r.Body)
						_ = r.Body.Close()
						if err != nil || !bytes.Equal(got, data) {
							t.Fatalf("%s level %d flush %t packet %d got %d of %d bytes: %v", codec, level, flush, packet, len(got), len(data), err)
						}
					}
				}
			}
		}
	}
}

func TestFragmentFooter(t *testing.T) {
	data := bytes.Repeat([]byte("aabbb"), 12345)
	for _, codec := range []string{"gzip", "deflate"} {
		wire := deflateStream(t, codec, gzip.DefaultCompression, data, false)
		size, checksum := 4, zlib.ErrChecksum
		if codec == "gzip" {
			size, checksum = 8, gzip.ErrChecksum
		}
		for _, offset := range []int{1, size} {
			for _, truncate := range []bool{false, true} {
				input := bytes.Clone(wire)
				want := checksum
				if truncate {
					input = input[:len(input)-offset]
					want = io.ErrUnexpectedEOF
				} else {
					input[len(input)-offset] ^= 1
				}
				r := decodedForTest(t, codec, io.NopCloser(packetReader{bytes.NewReader(input), 1}), -1)
				got, err := io.ReadAll(r.Body)
				_ = r.Body.Close()
				if !errors.Is(err, want) || !bytes.Equal(got, data) {
					t.Errorf("%s offset %d truncate %t: got %d, %v, want %v", codec, offset, truncate, len(got), err, want)
				}
			}
		}
	}
}

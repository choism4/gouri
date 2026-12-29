// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package httpzstd

import (
	"bytes"
	"errors"
	"io"
	"math/rand"
	"testing"
	"testing/iotest"

	"github.com/klauspost/compress/zstd"
)

type fragment struct {
	*bytes.Reader
}

var errWait = errors.New("waited for another fragment")

func (s *fragment) Read(p []byte) (int, error) {
	if s.Len() == 0 {
		return 0, errWait
	}
	return s.Reader.Read(p)
}

func TestRawBlocks(t *testing.T) {
	data := make([]byte, 387541)
	_, _ = rand.New(rand.NewSource(32)).Read(data)
	w, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithEncoderCRC(true))
	if err != nil {
		t.Fatal(err)
	}
	wire := w.EncodeAll(data, nil)
	w.Close()
	var h zstd.Header
	if err := h.Decode(wire); err != nil || !h.FirstBlock.OK || h.FirstBlock.Compressed || h.FirstBlock.Last || !h.HasCheckSum {
		t.Fatalf("expected raw blocks: %v, %v", h, err)
	}
	src := &fragment{bytes.NewReader(wire[:1024])}
	r, err := Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var got bytes.Buffer
	p := make([]byte, 5403)
	pos := 1024
	for {
		for got.Len() < pos-64 {
			n, err := r.Read(p)
			if err != nil || n == 0 {
				t.Fatalf("read %d at %d/%d, %v", n, got.Len(), pos, err)
			}
			got.Write(p[:n])
		}
		if pos == len(wire) {
			break
		}
		next := min(pos+5071, len(wire))
		if src.Len() != 0 {
			t.Fatal("unread fragment", src.Len())
		}
		src.Reset(wire[pos:next])
		pos = next
	}
	if _, err = io.CopyN(&got, r, int64(len(data)-got.Len())); err != nil || !bytes.Equal(got.Bytes(), data) {
		t.Fatalf("received %d: %v", got.Len(), err)
	}
	if _, err = r.Read(p); !errors.Is(err, errWait) {
		t.Fatalf("end: %v", err)
	}
	for _, test := range []struct {
		data []byte
		want error
	}{
		{wire[:len(wire)-1700], io.ErrUnexpectedEOF},
		{wire[:len(wire)-2], io.ErrUnexpectedEOF},
		{append(bytes.Clone(wire[:len(wire)-1]), wire[len(wire)-1]^1), zstd.ErrCRCMismatch},
	} {
		r, err := Open(iotest.HalfReader(bytes.NewReader(test.data)))
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(io.Discard, r)
		r.Close()
		if !errors.Is(err, test.want) {
			t.Errorf("got %v, want %v", err, test.want)
		}
	}
}

func TestRawThenCompressed(t *testing.T) {
	data := make([]byte, 155777)
	_, _ = rand.New(rand.NewSource(5)).Read(data)
	data = append(data, bytes.Repeat([]byte("xyz"), 70000)...)
	w, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	wire := w.EncodeAll(data, nil)
	wire = w.EncodeAll([]byte("next"), wire)
	w.Close()
	r, err := Open(iotest.OneByteReader(bytes.NewReader(wire)))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, append(data, "next"...)) {
		t.Fatalf("received %d bytes, %v", len(got), err)
	}
}

func TestAvailableFrames(t *testing.T) {
	w, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	wire := w.EncodeAll([]byte("first"), nil)
	next := w.EncodeAll([]byte("second"), nil)
	for _, tail := range [][]byte{nil, next[:5], next} {
		src := &fragment{bytes.NewReader(append(bytes.Clone(wire), tail...))}
		r, err := Open(src)
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 64)
		n, err := r.Read(buf)
		r.Close()
		want := "first"
		if len(tail) == len(next) {
			want += "second"
		}
		if string(buf[:n]) != want || err != nil {
			t.Fatalf("tail %d: got %q and %v, want %q", len(tail), buf[:n], err, want)
		}
	}
}

//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"bytes"
	"io"
	"runtime"
	"strconv"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/gobject"
)

type bodyReadFunc func([]byte) (int, error)

func (f bodyReadFunc) Read(b []byte) (int, error) { return f(b) }

func TestSchemeBodyReader(t *testing.T) {
	for _, size := range []int{0, 16, 511, 512, 513, 65536, 65536 + 511, 65536 + 512, 65536 + 513, 1048591} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			want := bytes.Repeat([]byte{0, 255, 1, 2}, (size+3)/4)[:size]
			pending := want
			body := readSchemeBody(bodyReadFunc(func(b []byte) (int, error) {
				if size == 16 && len(b) >= 64<<10 {
					t.Fatal("small invoke used full 64 KiB block")
				}
				n := copy(b[:min(733, len(b))], pending)
				pending = pending[n:]
				if len(pending) == 0 && size%2 == 1 {
					return n, io.ErrClosedPipe
				}
				if n == 0 {
					return 0, io.EOF
				}
				return n, nil
			}))
			if !bytes.Equal(body, want) {
				t.Fatalf("read %d of %d bytes", len(body), len(want))
			}
		})
	}
}

func TestSchemeBodyOwnership(t *testing.T) {
	var bodies [][]byte
	for i := 1; i <= 8; i++ {
		data := bytes.Repeat([]byte{byte(i)}, i*70001)
		body := readSchemeBody(bytes.NewReader(data))
		clear(data)
		bodies = append(bodies, body)
	}
	for i, b := range bodies {
		if !bytes.Equal(b, bytes.Repeat([]byte{byte(i + 1)}, (i+1)*70001)) {
			t.Fatalf("request %d changed", i)
		}
	}
}

func BenchmarkSchemeBody(b *testing.B) {
	for _, n := range []int{32, 1024, 64 << 10, 1 << 20} {
		data := make([]byte, n)
		for _, reuse := range []bool{false, true} {
			name := "ReadAll/"
			if reuse {
				name = "Blocks/"
			}
			b.Run(name+strconv.Itoa(n), func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(n))
				r := bytes.NewReader(data)
				for b.Loop() {
					r.Reset(data)
					if reuse {
						readSchemeBody(r)
					} else {
						_, _ = io.ReadAll(r)
					}
				}
			})
		}
	}
}

// Wrap bytes in a native GMemoryInputStream. The request owns one reference.
func nativeSchemeStream(a *API, data []byte) ID {
	b := a.bytesNew(unsafe.Pointer(unsafe.SliceData(data)), uintptr(len(data)))
	runtime.KeepAlive(data)
	stream := a.memoryStream(b)
	a.bytesUnref(b)
	return stream
}

func TestNativeSchemeBody(t *testing.T) {
	a := schemeTestAPI(t)
	if a.SchemeRequestBody(0) != nil {
		t.Fatal("missing stream returned a body")
	}
	var closeStream func(stream ID, cancellable, err uintptr) int32
	if err := gobject.Bind("libgio-2.0.so.0", map[string]any{"g_input_stream_close": &closeStream}); err != nil {
		t.Fatal(err)
	}
	closed := nativeSchemeStream(a, []byte("unavailable"))
	if closeStream(closed, 0, 0) == 0 {
		a.Unref(closed)
		t.Fatal("close stream")
	}
	if a.SchemeRequestBody(closed) != nil {
		t.Fatal("closed stream returned a body")
	}
	for _, size := range []int{0, 1, 27, 511, 512, 513, 65536, 65536 + 511, 65536 + 512, 65536 + 513, 1048591} {
		want := bytes.Repeat([]byte{0, 255, 1, 2}, (size+3)/4)[:size]
		body := a.SchemeRequestBody(nativeSchemeStream(a, want))
		if !bytes.Equal(body, want) || size == 0 && body != nil {
			t.Fatalf("size %d: read %d bytes, nil=%t", size, len(body), body == nil)
		}
	}
}

func BenchmarkNativeSchemeBody(b *testing.B) {
	a := schemeTestAPI(b)
	for _, size := range []int{32, 512, 1024, 64 << 10, 1 << 20} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			data := make([]byte, size)
			b.ReportAllocs()
			b.SetBytes(int64(size))
			for b.Loop() {
				if len(a.SchemeRequestBody(nativeSchemeStream(a, data))) != size {
					b.Fatal("incomplete body")
				}
			}
		})
	}
}

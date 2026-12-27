//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"bytes"
	"io"
	"strconv"
	"testing"
	"unsafe"
)

func TestSchemeBodyReader(t *testing.T) {
	for _, size := range []int{0, 16, 511, 512, 513, 65536, 65536 + 511, 65536 + 512, 65536 + 513, 1048591} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			want := bytes.Repeat([]byte{0, 255, 1, 2}, (size+3)/4)[:size]
			pending := want
			freed := false
			api := new(API)
			api.errorFree = func(e *gError) { freed = true }
			api.streamRead = func(stream ID, p unsafe.Pointer, n, cancel uintptr, e **gError) int {
				if stream != 3 || cancel != 0 {
					t.Fatal("unexpected stream or cancellable")
				}
				if len(pending) == 0 {
					if size%2 == 1 {
						*e = new(gError)
						return -1
					}
					return 0
				}
				if size == 16 && n >= 64<<10 {
					t.Fatal("small invoke used full 64 KiB block")
				}
				taken := copy(unsafe.Slice((*byte)(p), min(n, 733)), pending)
				pending = pending[taken:]
				return taken
			}
			body := readSchemeBody(schemeBodyReader{api, 3})
			if !bytes.Equal(body, want) || freed != (size%2 == 1) {
				t.Fatalf("read %d bytes, freed error=%t", len(body), freed)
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

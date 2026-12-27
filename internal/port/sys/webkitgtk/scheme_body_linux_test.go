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
	for _, size := range []int{0, 16, 511, 512, 513, 65536, 1048591} {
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
			body, err := io.ReadAll(schemeBodyReader{api, 3})
			if err != nil || !bytes.Equal(body, want) || freed != (size%2 == 1) {
				t.Fatalf("read %d bytes, err=%v, freed error=%t", len(body), err, freed)
			}
		})
	}
}

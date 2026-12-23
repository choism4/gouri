// SPDX-License-Identifier: Apache-2.0 OR MIT
package gobject

import (
	"testing"
	"unsafe"
)

func TestLifetime(t *testing.T) {
	var k uintptr
	a := API{connect: func(_ uintptr, _ string, _, key, _ uintptr, _ uint32) uintptr { k = key; return key }, idle: func(p int32, _, key, _ uintptr) uint32 {
		if p != 0 {
			t.Fatal(p)
		}
		k = key
		return 1
	}}
	n := 0
	for i := 0; i < 5000; i++ {
		a.Connect(1, "activate", func(uintptr) { n++; closure(k, 0) })
		simple(1, k)
		simple(1, k)
	}
	if n != 5000 {
		t.Fatal(n)
	}
	a.ConnectEvent(1, "event", func(uintptr, unsafe.Pointer) int32 { return 1 })
	if event(1, nil, k) != 1 {
		t.Fatal()
	}
	closure(k, 0)
	a.ConnectPointer(1, "notify", func(uintptr, unsafe.Pointer) { n++ })
	pointer(1, nil, k)
	closure(k, 0)
	a.IdleFull(0, func() bool { return false })
	if source(k) != 0 {
		t.Fatal()
	}
	destroy(k)
	if n != 5001 || len(slots.entries) != 0 {
		t.Fatal(n, len(slots.entries))
	}
}

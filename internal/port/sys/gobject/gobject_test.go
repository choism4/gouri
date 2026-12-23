// SPDX-License-Identifier: Apache-2.0 OR MIT
package gobject

import (
	"bytes"
	"log/slog"
	"strings"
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

func TestCallbackArgumentsAndFailure(t *testing.T) {
	var want, key uintptr
	a := API{simple: 11, pointer: 12, event: 13, source: 14, destroy: 15, closure: 16}
	a.connect = func(obj uintptr, name string, trampoline, k, notify uintptr, flags uint32) uintptr {
		if obj != 7 || name != "signal" || trampoline != want || k == 0 || notify != 16 || flags != 0 {
			t.Fatal(obj, name, trampoline, k, notify, flags)
		}
		key = k
		return 0
	}
	want = 11
	a.Connect(7, "signal", func(uintptr) {})
	want = 12
	a.ConnectPointer(7, "signal", func(uintptr, unsafe.Pointer) {})
	want = 13
	a.ConnectEvent(7, "signal", func(uintptr, unsafe.Pointer) int32 { return 1 })
	a.idle = func(priority int32, trampoline, k, notify uintptr) uint32 {
		if priority != 200 || trampoline != 14 || k == 0 || notify != 15 {
			t.Fatal(priority, trampoline, k, notify)
		}
		key = k
		return 0
	}
	a.Idle(func() bool { return true })
	if key == 0 || len(slots.entries) != 0 {
		t.Fatal("failed registration leaked")
	}
	n := 0
	key = slots.add(func() bool { n++; return n == 1 })
	if source(key) != 1 || source(key) != 0 || n != 2 {
		t.Fatal(n)
	}
	destroy(key)
}
func TestPanicReport(t *testing.T) {
	var out bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	key := slots.add(func(uintptr) { panic("callback marker") })
	defer closure(key, 0)
	simple(1, key)
	for _, part := range []string{"GTK callback panicked", "callback marker", "stack=", "TestPanicReport"} {
		if !strings.Contains(out.String(), part) {
			t.Fatal(out.String())
		}
	}
}

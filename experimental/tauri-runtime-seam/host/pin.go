//go:build darwin || windows

package main

import (
	"runtime"
	"unsafe"
)

// pinned passes the address of *p to foreign code for the duration of fn.
func pinned[T any](p *T, fn func(ptr uintptr)) {
	var pin runtime.Pinner
	pin.Pin(p)
	defer pin.Unpin()
	fn(uintptr(unsafe.Pointer(p)))
}

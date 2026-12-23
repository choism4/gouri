//go:build android || ios

// Original C ABI for the mobile probe. No UI objects cross this boundary.
package main

/*
#include <stdlib.h>
*/
import "C"
import "github.com/ebitengine/purego"

var callback = purego.NewCallback(func(v uintptr) uintptr { return v + 1 })

//export Probe
func Probe(op *C.char) (result *C.char) {
	defer func() {
		if recover() != nil {
			result = C.CString("invalid")
		}
	}()
	s := C.GoString(op)
	switch s {
	case "page":
		return C.CString(page)
	case "resume", "pause":
		return C.CString(s)
	case "callback":
		value, _, _ := purego.SyscallN(callback, 41)
		if value == 42 {
			return C.CString("callback-ok")
		}
		return C.CString("failed")
	}
	return C.CString(invoke(s))
}

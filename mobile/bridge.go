//go:build android || ios

// Original C ABI for the mobile probe. No UI objects cross this boundary.
package main

/*
#include <stdlib.h>
*/
import "C"
import "github.com/ebitengine/purego"

var reporterTest func() bool

var callback = purego.NewCallback(func(v uintptr) (result uintptr) {
	defer func() {
		if recover() != nil {
			result = 0
		}
	}()
	return v + 1
})

//export Probe
func Probe(op *C.char) (result *C.char) {
	defer func() {
		if recover() != nil {
			result = C.CString("invalid")
		}
	}()
	s := C.GoString(op)
	switch s {
	case "reporter-test":
		if reporterTest == nil {
			return C.CString("disabled")
		}
		if reporterTest() {
			return C.CString("signal-ok")
		}
		return C.CString("signal-failed")
	case "page":
		return C.CString(page)
	case "resume", "pause":
		return C.CString(s)
	case "callback":
		if reporterTest != nil && !reporterTest() {
			return C.CString("signal-failed")
		}
		value, _, _ := purego.SyscallN(callback, 41)
		if value == 42 {
			return C.CString("callback-ok")
		}
		return C.CString("failed")
	}
	return C.CString(invoke(s))
}

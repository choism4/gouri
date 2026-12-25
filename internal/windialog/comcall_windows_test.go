package windialog

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

var fakeObject **[1]uintptr // on the heap

// A handler that runs inside the call can make the stack of the caller move. What the
// method writes has to reach the variable of the caller all the same.
func TestComCallKeepsItsArgumentsInPlace(t *testing.T) {
	vtable := &[1]uintptr{syscall.NewCallback(func(_, out uintptr) uintptr {
		needStack(500)
		*(*uintptr)(syswin32.PtrFromUintptr(out)) = 42
		return 0
	})}
	fakeObject = &vtable
	got := make(chan uintptr)
	go func() { // its stack is small
		var out uintptr
		comCall(uintptr(unsafe.Pointer(fakeObject)), 0, uintptr(unsafe.Pointer(&out)))
		got <- out
	}()
	if out := <-got; out != 42 {
		t.Errorf("the method wrote 42, the caller has %d", out)
	}
	runtime.KeepAlive(vtable)
}

//go:noinline
func needStack(n int) byte {
	var pad [1024]byte
	pad[n] = byte(n)
	if n == 0 {
		return pad[1]
	}
	return needStack(n-1) + pad[n]
}

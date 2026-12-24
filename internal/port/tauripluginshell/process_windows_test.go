//go:build windows

package tauripluginshell

import (
	"syscall"
	"testing"
	"unsafe"
)

// os_pipe makes handles that no other child of this process gets.
func TestPipeIsNotInherited(t *testing.T) {
	r, w, err := pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = r.Close(), w.Close() }()
	getHandleInformation := kernel32.NewProc("GetHandleInformation")
	for _, h := range []uintptr{r.Fd(), w.Fd()} {
		var flags uint32
		if ok, _, err := getHandleInformation.Call(h, uintptr(unsafe.Pointer(&flags))); ok == 0 {
			t.Fatal(err)
		}
		if flags&syscall.HANDLE_FLAG_INHERIT != 0 {
			t.Errorf("another child would inherit the handle: flags %#x", flags)
		}
	}
}

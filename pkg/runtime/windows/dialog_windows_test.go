//go:build windows

package windows

import (
	"syscall"
	"testing"
)

// The thread of a dialog must end with it: on one that went back to Go, the windows that a dialog leaves behind
// wait for messages that nobody takes, and the owner window waits for them. This needs no window.
func TestDialogThreadEnds(t *testing.T) {
	const synchronize, timeout = 0x00100000, 10000
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	var thread uintptr
	onDialogThread(func() {
		// As the dialogs for files do inside it.
		_ = withDialogApartment(func() error {
			id, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
			thread, _, _ = kernel32.NewProc("OpenThread").Call(synchronize, 0, id)
			return nil
		})
	})
	if thread == 0 {
		t.Fatal("OpenThread failed")
	}
	defer syscall.CloseHandle(syscall.Handle(thread))
	if r, _, _ := kernel32.NewProc("WaitForSingleObject").Call(thread, timeout); r != 0 {
		t.Errorf("the thread of a dialog lives on: WaitForSingleObject = %#x", r)
	}
}

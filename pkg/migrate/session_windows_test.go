//go:build windows

package migrate

import (
	"syscall"
	"unsafe"
)

func isWindowsSession0() bool {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	pid, _, _ := kernel32.NewProc("GetCurrentProcessId").Call()
	if pid == 0 {
		return false
	}
	var sessionID uint32
	r1, _, _ := kernel32.NewProc("ProcessIdToSessionId").Call(pid, uintptr(unsafe.Pointer(&sessionID)))
	return r1 != 0 && sessionID == 0
}

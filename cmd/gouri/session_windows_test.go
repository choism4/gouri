//go:build windows

package main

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

// processAlive is only used by Unix process-group checks.
func processAlive(int) bool { return false }

// syscallKill is unused on Windows, where the interrupt test checks the working directory.
func syscallKill(int) error { return nil }

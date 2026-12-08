//go:build !windows

package main

import "syscall"

func isWindowsSession0() bool {
	return false
}

// processAlive reports whether pid still exists (signal 0 only checks for existence).
func processAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

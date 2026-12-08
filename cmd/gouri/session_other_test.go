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

// syscallKill cleans up a process a test expected to be gone.
func syscallKill(pid int) error {
	return syscall.Kill(pid, syscall.SIGKILL)
}

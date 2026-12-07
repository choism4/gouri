//go:build !windows

package main

import (
	"os"
	"syscall"
)

func hostExeSuffix() string {
	return ""
}

func terminateChildProcess(p *os.Process) {
	if p != nil {
		_ = p.Signal(syscall.SIGTERM)
	}
}

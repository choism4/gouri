//go:build windows

package main

import "os"

func hostExeSuffix() string {
	return ".exe"
}

func terminateChildProcess(p *os.Process) {
	if p != nil {
		_ = p.Kill()
	}
}

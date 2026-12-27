//go:build !windows

package main

import (
	"os"
	"os/exec"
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

// shellCommand runs script through `sh -c`, like tauri-cli hooks on Unix.
func shellCommand(script string) *exec.Cmd {
	return exec.Command("sh", "-c", script)
}

func windowsSDKSignTool() string { return "" }

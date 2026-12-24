//go:build windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

func hostExeSuffix() string {
	return ".exe"
}

func terminateChildProcess(p *os.Process) {
	if p != nil {
		_ = p.Kill()
	}
}

// shellCommand runs script through `cmd /S /C`, like tauri-cli hooks on Windows. The command
// line is passed verbatim: Go's default argument quoting escapes inner quotes with
// backslashes, which cmd.exe does not understand, so `echo x > "C:\a b\f"` would break.
func shellCommand(script string) *exec.Cmd {
	cmd := exec.Command("cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /S /C "` + script + `"`}
	return cmd
}

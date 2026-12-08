//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"strconv"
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

func configureHookProcess(*exec.Cmd) {}

// configureBlockingHook makes cancelling a blocking hook (Ctrl-C during gouri build) stop
// its whole tree: killing only cmd.exe would leave npm/node (or any child) running.
func configureBlockingHook(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		killHookProcessTree(cmd)
		return nil
	}
}

// killHookProcessTree stops the hook and every descendant (cmd.exe -> npm -> node), like
// tauri-cli's Kill-Tree on Windows.
func killHookProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run(); err != nil {
		_ = cmd.Process.Kill()
	}
}

// shellCommand runs script through `cmd /S /C`, like tauri-cli hooks on Windows. The command
// line is passed verbatim: Go's default argument quoting escapes inner quotes with
// backslashes, which cmd.exe does not understand, so `echo x > "C:\a b\f"` would break.
func shellCommand(ctx context.Context, script string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /S /C "` + script + `"`}
	return cmd
}

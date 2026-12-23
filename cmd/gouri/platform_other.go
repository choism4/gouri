//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"syscall"
)

type hookProcessTree struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	closed bool
}

func (pt *hookProcessTree) terminate() {
	pt.mu.Lock()
	cmd := pt.cmd
	pt.mu.Unlock()
	killHookProcessTree(cmd)
}

func (pt *hookProcessTree) forceTerminate() {
	pt.mu.Lock()
	cmd := pt.cmd
	pt.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}

func (pt *hookProcessTree) close() {
	pt.mu.Lock()
	pt.closed = true
	pt.mu.Unlock()
}

func startHookProcess(cmd *exec.Cmd, shouldCancel func() bool) (*hookProcessTree, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pt := &hookProcessTree{cmd: cmd}
	if shouldCancel != nil && shouldCancel() {
		pt.terminate()
		pt.close()
		_ = cmd.Wait()
		return nil, context.Canceled
	}
	return pt, nil
}

func hostExeSuffix() string {
	return ""
}

func terminateChildProcess(p *os.Process) {
	if p != nil {
		_ = p.Signal(syscall.SIGTERM)
	}
}

// configureHookProcess puts a background hook in its own process group so stopping it
// also stops the dev server processes it spawned (npm -> vite, etc.).
func configureHookProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// configureBlockingHook runs a blocking hook in its own process group and makes cancelling
// it (gouri receiving SIGINT or SIGTERM) signal that whole group. Killing only `sh` would
// leave npm, node or any other child running. Stdin stays /dev/null, so a hook outside the
// terminal's foreground group never blocks on a terminal read.
func configureBlockingHook(cmd *exec.Cmd) {
	configureHookProcess(cmd)
	cmd.Cancel = func() error {
		killHookProcessTree(cmd)
		return nil
	}
}

// killHookProcessTree sends SIGTERM to the hook's whole process group.
func killHookProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM); err != nil {
		_ = cmd.Process.Signal(syscall.SIGTERM)
	}
}

// shellCommand runs script through `sh -c`, like tauri-cli hooks on Unix.
func shellCommand(ctx context.Context, script string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", script)
}

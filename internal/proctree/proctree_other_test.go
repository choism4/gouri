//go:build !windows

package proctree

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// leave has the process start outside the tree of the command.
func leave(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// A build must not go on after Ctrl+C because its hook ended with 0.
func TestStoppedCommandThatEndsWell(t *testing.T) {
	t.Parallel()
	ready := filepath.Join(t.TempDir(), "ready")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := start(t, ctx, exec.Command("sh", "-c", `trap 'exit 0' TERM; : > "$0"; while :; do sleep 0.05; done`, ready))
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(ready); err == nil {
			break
		}
	}
	cancel()
	if err := p.Wait(); !errors.Is(err, context.Canceled) {
		t.Errorf("Wait: %v", err)
	}
}

func TestStopKillsACommandThatIgnoresSIGTERM(t *testing.T) {
	t.Parallel()
	ready := filepath.Join(t.TempDir(), "ready")
	p := start(t, context.Background(), exec.Command("sh", "-c", `trap '' TERM; : > "$0"; while :; do sleep 0.05; done`, ready))
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(ready); err == nil {
			break
		}
	}
	p.Stop()
	select {
	case <-p.Done():
	default:
		t.Error("it lives on")
	}
}

//go:build !windows

package proctree

import (
	"bytes"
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

// A process in another group than the foreground one is suspended when it reads from the terminal.
func TestForegroundStaysInTheGroup(t *testing.T) {
	t.Parallel()
	for name, start := range modes {
		cmd, childPID := command(t, "parent")
		p, err := start(context.Background(), cmd)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Stop)
		group, err := syscall.Getpgid(childPID())
		if err != nil {
			t.Fatal(err)
		}
		if same := group == syscall.Getpgrp(); same != (name == "foreground") {
			t.Errorf("%s: in the group of the test: %t", name, same)
		}
	}
}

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

// The command has ended, but its output is not complete. Its number may be used again.
func TestStopSendsNothingToAnEndedCommand(t *testing.T) {
	t.Parallel()
	for mode := range modes {
		cmd, childPID := command(t, "left holding the output")
		var out bytes.Buffer
		cmd.Stdout = &out
		p := startAs(t, mode, context.Background(), cmd)
		childPID()
		if !ended(cmd.Process.Pid) {
			t.Fatal("the command did not end")
		}
		p.Stop()
		if p.tree.signalled {
			t.Errorf("%s: a signal was sent", mode)
		}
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

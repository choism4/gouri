//go:build windows

package proctree

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func alive(pid int) bool {
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	event, _ := syscall.WaitForSingleObject(h, 0)
	return event == syscall.WAIT_TIMEOUT
}

// leave has the process start outside the tree of the command.
func leave(cmd *exec.Cmd) {
	const createBreakawayFromJob = 0x01000000
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob}
}

// Windows ends the job when gouri ends without stopping it, as after a crash.
func TestEndOfGouriEndsTheTree(t *testing.T) {
	t.Parallel()
	cmd, childPID := command(t, "gouri")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if !ended(childPID()) {
		t.Error("the tree lives on")
	}
}

// What a hook has left running may still start a process outside the job.
func TestLeavingTheJobAfterRelease(t *testing.T) {
	t.Parallel()
	cmd, _ := command(t, "leave on input")
	var out bytes.Buffer
	cmd.Stdout = &out
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	p := start(t, context.Background(), cmd)
	p.Release()
	_ = in.Close()
	if err := p.Wait(); err != nil || out.String() != "" {
		t.Errorf("%v, %s", err, out.String())
	}
}

func TestStopWithoutAJob(t *testing.T) {
	t.Parallel()
	cmd, childPID := command(t, "parent")
	p := start(t, context.Background(), cmd)
	pid := childPID()
	if err := limitJob(p.tree.job, 0); err != nil {
		t.Fatal(err)
	}
	if err := syscall.CloseHandle(p.tree.job); err != nil {
		t.Fatal(err)
	}
	p.tree.job = 0
	p.Stop()
	if !ended(pid) {
		t.Error("the child lives on")
	}
}

// A command that cannot be resumed must not stay suspended.
func TestFailedResumeEndsTheCommand(t *testing.T) {
	resume := ntResumeProcess
	defer func() { ntResumeProcess = resume }()
	ntResumeProcess = syscall.NewLazyDLL("ntdll.dll").NewProc("NtResumeThread") // refuses a process
	cmd, _ := command(t, "sleep")
	if _, err := Start(context.Background(), cmd); err == nil {
		t.Error("Start reported no error")
	}
	if cmd.ProcessState == nil {
		t.Error("the command was not waited for")
	}
}

// A cmd.exe shell that spawns a child while Stop runs must not leave that child alive or holding
// the working directory or output pipe open. With a job object, TerminateJobObject ends both.
func TestStopKillsChildSpawnedByShell(t *testing.T) {
	for i := range 20 {
		dir, err := os.MkdirTemp("", "proctree-shell-*")
		if err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(dir, "started.txt")
		pidFile := filepath.Join(dir, "child.pid")
		// Pass the command line verbatim, matching how cmd/gouri invokes Windows hooks.
		script := `echo started> "` + marker + `" && "` + os.Args[0] + `"`
		cmd := exec.Command("cmd")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PROCTREE_TEST=sleep", "PROCTREE_PID="+pidFile)
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /S /C "` + script + `"`}
		var out, errb bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errb
		p := start(t, context.Background(), cmd)
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, err := os.Stat(marker); err == nil {
				break
			}
			if time.Now().After(deadline) {
				p.Stop()
				_ = os.RemoveAll(dir)
				t.Fatalf("round %d: shell did not write marker", i)
			}
			time.Sleep(time.Millisecond)
		}
		begin := time.Now()
		p.Stop()
		if took := time.Since(begin); took > grace+afterGrace+2*time.Second {
			t.Fatalf("round %d: Stop took %s", i, took)
		}
		if data, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && pid > 0 {
				if !ended(pid) {
					if proc, err := os.FindProcess(pid); err == nil {
						_ = proc.Kill()
					}
					t.Fatalf("round %d: shell child %d survived Stop", i, pid)
				}
			}
		}
		// Retry briefly while Windows releases the directory handle of a just-terminated process.
		var rmErr error
		rmDeadline := time.Now().Add(2 * time.Second)
		for {
			rmErr = os.RemoveAll(dir)
			if rmErr == nil || time.Now().After(rmDeadline) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if rmErr != nil {
			t.Fatalf("round %d: working directory stayed locked after Stop: %v", i, rmErr)
		}
	}
}

//go:build windows

package proctree

import (
	"bytes"
	"context"
	"os/exec"
	"syscall"
	"testing"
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

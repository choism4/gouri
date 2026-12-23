//go:build windows

package main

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
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
)

var procIsProcessInJob = kernel32.NewProc("IsProcessInJob")

func isProcessInJobHandle(t *testing.T, pid uint32, job syscall.Handle) bool {
	t.Helper()
	h, err := syscall.OpenProcess(0x0400 /* PROCESS_QUERY_INFORMATION */, false, pid)
	if err != nil {
		t.Fatalf("OpenProcess(%d): %v", pid, err)
	}
	defer syscall.CloseHandle(h)
	var inJob int32
	r1, _, callErr := procIsProcessInJob.Call(uintptr(h), uintptr(job), uintptr(unsafe.Pointer(&inJob)))
	if r1 == 0 {
		t.Fatalf("IsProcessInJob(%d): %v", pid, callErr)
	}
	return inJob != 0
}

func winProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return err == syscall.ERROR_ACCESS_DENIED
	}
	defer syscall.CloseHandle(h)
	r, err := syscall.WaitForSingleObject(h, 0)
	return err == nil && r == syscall.WAIT_TIMEOUT
}

func killWinPIDForCleanup(pid int) {
	if pid <= 0 {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

func TestWindowsHookJobStructSizes(t *testing.T) {
	wantJobSize := uintptr(144)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		wantJobSize = 112
	}
	if got := unsafe.Sizeof(jobObjectExtendedLimitInformation{}); got != wantJobSize {
		t.Fatalf("sizeof(jobObjectExtendedLimitInformation) = %d, want %d", got, wantJobSize)
	}
	if got := unsafe.Sizeof(threadEntry32{}); got != 28 {
		t.Fatalf("sizeof(threadEntry32) = %d, want 28", got)
	}
}

// Helper subprocess invoked by the tests below through os.Executable().
func TestWindowsHookHelperProcess(t *testing.T) {
	mode := os.Getenv("GOURI_TEST_WIN_HOOK_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "grandchild_sleep":
		pidFile := os.Getenv("GOURI_TEST_WIN_HOOK_PIDFILE")
		if err := os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
			os.Exit(2)
		}
		time.Sleep(60 * time.Second)
		os.Exit(0)
	case "parent_exits_leaving_pipe_holder":
		// Spawns a grandchild that inherits stdout/stderr pipes and holds cwd,
		// then exits immediately with status 0 — reproducing both the surviving
		// process and the pipe-EOF hang even after the parent cmd.exe is gone.
		child := exec.Command(os.Args[0], "-test.run=TestWindowsHookHelperProcess")
		child.Dir = os.Getenv("GOURI_TEST_WIN_HOOK_CWD")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		child.Env = append(os.Environ(),
			"GOURI_TEST_WIN_HOOK_HELPER=grandchild_sleep",
			"GOURI_TEST_WIN_HOOK_PIDFILE="+os.Getenv("GOURI_TEST_WIN_HOOK_PIDFILE"),
		)
		if err := child.Start(); err != nil {
			os.Exit(3)
		}
		os.Exit(0)
	case "parent_waits_for_grandchild":
		child := exec.Command(os.Args[0], "-test.run=TestWindowsHookHelperProcess")
		child.Dir = os.Getenv("GOURI_TEST_WIN_HOOK_CWD")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		child.Env = append(os.Environ(),
			"GOURI_TEST_WIN_HOOK_HELPER=grandchild_sleep",
			"GOURI_TEST_WIN_HOOK_PIDFILE="+os.Getenv("GOURI_TEST_WIN_HOOK_PIDFILE"),
		)
		if err := child.Start(); err != nil {
			os.Exit(3)
		}
		time.Sleep(60 * time.Second)
		os.Exit(0)
	default:
		os.Exit(4)
	}
}

func waitForPIDFile(t *testing.T, pidFile string) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(pidFile); err == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("grandchild did not write pid file %s", pidFile)
	return 0
}

func waitForWinProcessDead(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for winProcessAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("process %d survived past %s", pid, timeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Reproduces the exact failure mode from CI deterministically every run:
// the parent hook exits while its grandchild stays alive holding both
// stdout/stderr pipes and its working directory open. Without a Job Object
// attached before the process starts and without unconditional teardown on
// stop(), stop() either leaves the grandchild running (locking the TempDir)
// or blocks waiting for EOF on the inherited pipes.
func TestWindowsBackgroundHookStopsSurvivingGrandchildHoldingPipes(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		waitForDone bool
	}{
		{name: "while_wait_blocked_on_pipes", waitForDone: false},
		{name: "after_wait_delay_closed_done", waitForDone: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workDir := filepath.Join(t.TempDir(), "hook-app")
			if err := os.MkdirAll(workDir, 0o755); err != nil {
				t.Fatal(err)
			}
			pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
			t.Setenv("GOURI_TEST_WIN_HOOK_HELPER", "parent_exits_leaving_pipe_holder")
			t.Setenv("GOURI_TEST_WIN_HOOK_PIDFILE", pidFile)
			t.Setenv("GOURI_TEST_WIN_HOOK_CWD", workDir)

			var out, errb bytes.Buffer
			h, err := startBackgroundHook(workDir, &core.HookCommand{
				Script: `"` + exe + `" -test.run=TestWindowsHookHelperProcess`,
			}, &out, &errb)
			if err != nil {
				t.Fatalf("startBackgroundHook: %v", err)
			}
			if h.procTree == nil || !h.procTree.hasJob() {
				h.stop()
				t.Fatal("expected Windows background hook to be assigned to a Job Object")
			}
			childPID := waitForPIDFile(t, pidFile)
			defer killWinPIDForCleanup(childPID)

			if !isProcessInJobHandle(t, uint32(childPID), h.procTree.job) {
				t.Fatalf("grandchild %d escaped the hook Job Object", childPID)
			}
			waitForWinProcessDead(t, h.cmd.Process.Pid, 5*time.Second)
			if tc.waitForDone {
				select {
				case <-h.done:
				case <-time.After(6 * time.Second):
					t.Fatal("cmd.Wait() did not return after WaitDelay")
				}
			}
			if !winProcessAlive(childPID) {
				t.Fatalf("expected grandchild %d to remain alive until stop()", childPID)
			}

			stopStart := time.Now()
			stopped := make(chan struct{})
			go func() { h.stop(); close(stopped) }()
			select {
			case <-stopped:
			case <-time.After(5 * time.Second):
				t.Fatal("h.stop() hung when grandchild held stdout/stderr pipes open")
			}
			if elapsed := time.Since(stopStart); elapsed > 2*time.Second {
				t.Fatalf("h.stop() took %s; expected immediate Job Object termination", elapsed)
			}
			waitForWinProcessDead(t, childPID, 2*time.Second)
		})
	}
}

// Verifies that closing the Job Object handle alone (simulating gouri dev
// crashing or being terminated with taskkill /F /PID without /T) kills the
// entire hook tree including grandchildren.
func TestWindowsHookJobCloseKillsGrandchild(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	workDir := filepath.Join(t.TempDir(), "hook-app")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	t.Setenv("GOURI_TEST_WIN_HOOK_HELPER", "parent_waits_for_grandchild")
	t.Setenv("GOURI_TEST_WIN_HOOK_PIDFILE", pidFile)
	t.Setenv("GOURI_TEST_WIN_HOOK_CWD", workDir)

	var out, errb bytes.Buffer
	h, err := startBackgroundHook(workDir, &core.HookCommand{
		Script: `"` + exe + `" -test.run=TestWindowsHookHelperProcess`,
	}, &out, &errb)
	if err != nil {
		t.Fatalf("startBackgroundHook: %v", err)
	}
	if h.procTree == nil || !h.procTree.hasJob() {
		h.stop()
		t.Fatal("expected Windows background hook to be assigned to a Job Object")
	}
	childPID := waitForPIDFile(t, pidFile)
	defer killWinPIDForCleanup(childPID)
	defer h.stop()

	if !isProcessInJobHandle(t, uint32(h.cmd.Process.Pid), h.procTree.job) {
		t.Fatalf("hook parent %d is not in the Job Object", h.cmd.Process.Pid)
	}
	if !isProcessInJobHandle(t, uint32(childPID), h.procTree.job) {
		t.Fatalf("grandchild %d is not in the Job Object", childPID)
	}
	// Close only the job handle without calling TerminateJobObject.
	h.procTree.close()
	waitForWinProcessDead(t, childPID, 3*time.Second)
	select {
	case <-h.done:
	case <-time.After(3 * time.Second):
		t.Fatal("hook did not exit after job handle closed")
	}
}

// Verifies that cancelling a blocking hook kills grandchildren holding pipes
// and cwd immediately via the Job Object.
func TestWindowsBlockingHookCancelKillsGrandchildHoldingPipes(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	workDir := filepath.Join(t.TempDir(), "hook-app")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	t.Setenv("GOURI_TEST_WIN_HOOK_HELPER", "parent_waits_for_grandchild")
	t.Setenv("GOURI_TEST_WIN_HOOK_PIDFILE", pidFile)
	t.Setenv("GOURI_TEST_WIN_HOOK_CWD", workDir)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	var out bytes.Buffer
	go func() {
		done <- runBlockingHook(ctx, "beforeBuildCommand", workDir, &core.HookCommand{
			Script: `"` + exe + `" -test.run=TestWindowsHookHelperProcess`,
		}, false, &out, &out)
	}()

	childPID := waitForPIDFile(t, pidFile)
	defer killWinPIDForCleanup(childPID)
	cancelStart := time.Now()
	cancel()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "interrupted") {
			t.Fatalf("expected interrupted error, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runBlockingHook hung after cancel while grandchild held pipes")
	}
	if elapsed := time.Since(cancelStart); elapsed > 2*time.Second {
		t.Fatalf("runBlockingHook cancel took %s; expected immediate Job Object termination", elapsed)
	}
	waitForWinProcessDead(t, childPID, 2*time.Second)
}

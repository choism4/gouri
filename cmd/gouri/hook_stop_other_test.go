//go:build !windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

func TestUnixHookHelperProcess(t *testing.T) {
	if os.Getenv("GOURI_TEST_UNIX_HOOK_HELPER") != "detached_pipe_holder" {
		return
	}
	pidFile := os.Getenv("GOURI_TEST_UNIX_HOOK_PIDFILE")
	child := exec.Command("sh", "-c", "echo $$ > "+shellQuoteForTest(pidFile)+"; sleep 60")
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	if err := child.Start(); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

func TestBackgroundHookStopBoundsEscapedPipeHolder(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "detached.pid")
	t.Setenv("GOURI_TEST_UNIX_HOOK_HELPER", "detached_pipe_holder")
	t.Setenv("GOURI_TEST_UNIX_HOOK_PIDFILE", pidFile)

	var out, errb bytes.Buffer
	h, err := startBackgroundHook(dir, &core.HookCommand{
		Script: shellQuoteForTest(exe) + " -test.run=^TestUnixHookHelperProcess$",
	}, &out, &errb)
	if err != nil {
		t.Fatalf("startBackgroundHook: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var pid int
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(pidFile); err == nil {
			if p, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && p > 0 {
				pid = p
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 {
		h.stop()
		t.Fatal("detached pipe holder did not start")
	}
	defer func() { _ = syscallKill(pid) }()

	start := time.Now()
	stopped := make(chan struct{})
	go func() { h.stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("h.stop() hung when a detached child held stdout/stderr pipes open")
	}
	if elapsed := time.Since(start); elapsed > hookWaitDelay+hookStopGrace+2*time.Second {
		t.Fatalf("h.stop() took %s, exceeded bounded wait", elapsed)
	}
}

func TestBackgroundHookStopForceKillsSigtermIgnoringGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	script := `sh -c 'trap "" TERM; echo $$ > ` + shellQuoteForTest(pidFile) + `; sleep 60' & wait`
	var out, errb bytes.Buffer
	h, err := startBackgroundHook(dir, &core.HookCommand{Script: script}, &out, &errb)
	if err != nil {
		t.Fatalf("startBackgroundHook: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var pid int
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(pidFile); err == nil {
			if p, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && p > 0 {
				pid = p
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 {
		h.stop()
		t.Fatal("child ignoring SIGTERM did not start")
	}
	defer func() { _ = syscallKill(pid) }()

	start := time.Now()
	h.stop()
	if elapsed := time.Since(start); elapsed > hookStopGrace+3*time.Second {
		t.Fatalf("h.stop() took %s, expected SIGKILL escalation after grace period", elapsed)
	}
	deadline = time.Now().Add(2 * time.Second)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("child %d survived SIGKILL escalation", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

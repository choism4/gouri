//go:build linux

package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeFakeOpener(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "xdg-open")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// xdg-open hands the target to an application that may stay running and keep
// the inherited stdout/stderr open. The opener must return once the launch
// succeeded instead of waiting for that application to exit.
func TestLinuxOpenerDoesNotWaitForLaunchedApplication(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "launched")
	writeFakeOpener(t, `echo "$1" > "`+marker+`"; sleep 30 & exit 0`)

	start := time.Now()
	if err := newDefaultOpenerBackend().OpenURL(context.Background(), "https://example.com/", ""); err != nil {
		t.Fatalf("OpenURL: %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("OpenURL took %s; it waited for the launched application", d)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := os.ReadFile(marker)
		if err == nil && strings.TrimSpace(string(got)) == "https://example.com/" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("xdg-open was not run with the target (marker=%q, err=%v)", got, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The launched application must outlive the request context: cancelling the
// context after a successful open must not kill it.
func TestLinuxOpenerLaunchSurvivesContextCancel(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	writeFakeOpener(t, `echo $$ > "`+pidFile+`"; exec sleep 30`)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	errc := make(chan error, 1)
	go func() { errc <- newDefaultOpenerBackend().OpenPath(ctx, "/tmp", "") }()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("OpenPath: %v", err)
		}
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("OpenPath blocked while the opened application kept running")
	}
	cancel()
	time.Sleep(300 * time.Millisecond)
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid := strings.TrimSpace(string(raw))
	if _, err := os.Stat("/proc/" + pid); err != nil {
		t.Fatalf("launched process %s was killed when the request context ended", pid)
	}
	if n, err := strconv.Atoi(pid); err == nil {
		_ = syscall.Kill(n, syscall.SIGKILL)
	}
}

// A launcher that fails right away (no handler for the scheme) must still
// surface its exit status, explained with xdg-open's documented exit codes.
func TestLinuxOpenerReportsImmediateFailure(t *testing.T) {
	writeFakeOpener(t, `exit 4`)
	err := newDefaultOpenerBackend().OpenURL(context.Background(), "unknown-scheme:x", "")
	if err == nil {
		t.Fatal("OpenURL succeeded although xdg-open exited 4")
	}
	if !strings.Contains(err.Error(), "exit status 4") || !strings.Contains(err.Error(), "the action failed") {
		t.Fatalf("error does not carry the launcher status and its meaning: %v", err)
	}
}

// Like the open crate (Stdio::null), the launched program gets /dev/null for
// stdin, stdout and stderr: nothing of the app's (pipes, temp files) stays
// open in a process that may run for hours.
func TestLinuxOpenerChildStdioIsDevNull(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	writeFakeOpener(t, `echo $$ > "`+pidFile+`"; exec sleep 30`)
	if err := newDefaultOpenerBackend().OpenURL(context.Background(), "https://example.com/", ""); err != nil {
		t.Fatalf("OpenURL: %v", err)
	}
	var pid string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if raw, err := os.ReadFile(pidFile); err == nil && strings.TrimSpace(string(raw)) != "" {
			pid = strings.TrimSpace(string(raw))
			break
		}
	}
	if pid == "" {
		t.Fatal("launcher did not start")
	}
	if n, err := strconv.Atoi(pid); err == nil {
		defer syscall.Kill(n, syscall.SIGKILL)
	}
	for fd := 0; fd <= 2; fd++ {
		target, err := os.Readlink(filepath.Join("/proc", pid, "fd", strconv.Itoa(fd)))
		if err != nil {
			t.Fatalf("fd %d: %v", fd, err)
		}
		if target != os.DevNull {
			t.Errorf("launched program fd %d = %q, want %s", fd, target, os.DevNull)
		}
	}
}

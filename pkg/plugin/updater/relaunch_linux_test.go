//go:build linux

package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// InstallAndRelaunch on Linux replaces the AppImage at targetApp (as Install does)
// and then schedules its relaunch. Before the fix it treated the AppImage as a .app
// archive and failed with "unsupported archive format".
func TestInstallAndRelaunchReplacesAppImageThenRelaunches(t *testing.T) {
	fakeTools(t, nil)
	target := newAppImage(t)
	var gotApp string
	var gotPID int
	err := InstallAndRelaunch(writeArtifact(t, []byte("\x7fELF new")), target, WithRelaunchRunner(func(app string, pid int) error {
		gotApp, gotPID = app, pid
		return nil
	}))
	if err != nil {
		t.Fatalf("InstallAndRelaunch(AppImage) = %v", err)
	}
	assertAppImage(t, target, "\x7fELF new")
	if gotApp != target || gotPID != os.Getpid() {
		t.Fatalf("relaunch runner got (%q, %d), want (%q, %d)", gotApp, gotPID, target, os.Getpid())
	}
}

// Without a target, the running AppImage ($APPIMAGE) is updated and relaunched.
func TestInstallAndRelaunchDefaultsToRunningAppImage(t *testing.T) {
	fakeTools(t, nil)
	target := newAppImage(t)
	t.Setenv("APPIMAGE", target)
	var gotApp string
	err := InstallAndRelaunch(writeArtifact(t, tarGz(t, "App_2.0.0_amd64.AppImage", []byte("\x7fELF v2"))), "", WithRelaunchRunner(func(app string, _ int) error {
		gotApp = app
		return nil
	}))
	if err != nil {
		t.Fatalf("InstallAndRelaunch(AppImage.tar.gz) = %v", err)
	}
	assertAppImage(t, target, "\x7fELF v2")
	if gotApp != target {
		t.Fatalf("relaunched %q, want the running AppImage %q", gotApp, target)
	}
}

// A failed install must not relaunch.
func TestInstallAndRelaunchDoesNotRelaunchAfterFailedInstall(t *testing.T) {
	fakeTools(t, nil)
	target := newAppImage(t)
	called := false
	err := InstallAndRelaunch(writeArtifact(t, tarGz(t, "README", []byte("x"))), target, WithRelaunchRunner(func(string, int) error {
		called = true
		return nil
	}))
	if err == nil || called {
		t.Fatalf("InstallAndRelaunch = %v, relaunched = %v; want an error and no relaunch", err, called)
	}
	assertAppImage(t, target, "\x7fELF old")
}

// The default Linux runner starts the app, with the current arguments, only after
// the current process has exited, and detached from it. Before the fix it returned
// "detached .app relaunch requires macOS".
func TestLinuxDefaultRelaunchRunnerStartsAppAfterExit(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "started")
	app := filepath.Join(dir, "App.AppImage")
	script := "#!/bin/sh\necho \"$$ $(ps -o sid= -p $$) $*\" > " + marker + "\n"
	if err := os.WriteFile(app, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	waiter := exec.Command("sleep", "1")
	if err := waiter.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = waiter.Wait(); close(exited) }()

	if err := linuxRelaunch(app, waiter.Process.Pid, []string{"--flag", "a b"}); err != nil {
		t.Fatalf("relaunch runner = %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("app started before the current process exited")
	}
	<-exited
	var out []byte
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(marker); err == nil && len(b) > 0 {
			out = b
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if out == nil {
		t.Fatal("app was not started after the current process exited")
	}
	fields := strings.Fields(string(out))
	if len(fields) < 4 || strings.Join(fields[2:], " ") != "--flag a b" {
		t.Fatalf("app started with %q, want the arguments --flag \"a b\"", out)
	}
	mySID, _ := exec.Command("ps", "-o", "sid=", "-p", strconv.Itoa(os.Getpid())).Output()
	if strings.TrimSpace(string(mySID)) == fields[1] {
		t.Fatalf("app runs in the updater's session %s; it must be detached", fields[1])
	}
}

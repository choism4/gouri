//go:build linux

package updater

import (
	"context"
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
	exits := captureExit(t)
	target := newAppImage(t)
	var gotApp string
	var gotPID int
	data := []byte("\x7fELF new")
	err := InstallAndRelaunch(writeArtifact(t, data), target, append(signedFor(t, data), WithRelaunchRunner(func(app string, pid int) error {
		if *exits != 0 {
			t.Error("the app exited before its relaunch was scheduled")
		}
		gotApp, gotPID = app, pid
		return nil
	}))...)
	if err != nil {
		t.Fatalf("InstallAndRelaunch(AppImage) = %v", err)
	}
	assertAppImage(t, target, "\x7fELF new")
	if gotApp != target || gotPID != os.Getpid() {
		t.Fatalf("relaunch runner got (%q, %d), want (%q, %d)", gotApp, gotPID, target, os.Getpid())
	}
	// As on Windows (and as tauri's restart does), the app exits so the relaunch
	// happens; before, the helper waited for a caller that kept running.
	if *exits != 1 {
		t.Fatalf("app exited %d times after scheduling the relaunch, want 1", *exits)
	}
}

// captureExit replaces the process exit and counts calls.
func captureExit(t *testing.T) *int {
	t.Helper()
	n := new(int)
	orig := exitProcess
	exitProcess = func(int) { *n++ }
	t.Cleanup(func() { exitProcess = orig })
	return n
}

// InstallAndRelaunch runs pkexec/sudo (root) installers and replaces the app, so it
// must refuse an archive whose minisign signature it cannot verify, before anything
// runs, as Plugin.Install does. Before the fix it installed any file it was given.
func TestInstallAndRelaunchRefusesUnverifiedArchive(t *testing.T) {
	for name, opts := range unverifiedCases(t, debBytes) {
		t.Run(name, func(t *testing.T) {
			logs := fakeTools(t, map[string]string{"pkexec": recordAndSucceed})
			exits := captureExit(t)
			target := newAppImage(t)
			relaunched := false
			err := InstallAndRelaunch(writeArtifact(t, debBytes), target, append(opts, WithRelaunchRunner(func(string, int) error {
				relaunched = true
				return nil
			}))...)
			if err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) {
				t.Fatalf("InstallAndRelaunch(unverified .deb) = %v, want %s", err, ErrCodeSignatureInvalid)
			}
			if _, statErr := os.Stat(filepath.Join(logs, "pkexec.args")); statErr == nil {
				t.Fatal("pkexec ran an unverified package")
			}
			if relaunched || *exits != 0 {
				t.Fatalf("relaunched=%v exits=%d after a refused install", relaunched, *exits)
			}
			assertAppImage(t, target, "\x7fELF old")
		})
	}
	// The same package, correctly signed, is installed.
	logs := fakeTools(t, map[string]string{"pkexec": recordAndSucceed})
	captureExit(t)
	if err := InstallAndRelaunch(writeArtifact(t, debBytes), newAppImage(t), append(signedFor(t, debBytes), WithRelaunchRunner(func(string, int) error { return nil }))...); err != nil {
		t.Fatalf("InstallAndRelaunch(signed .deb) = %v", err)
	}
	if got := readLog(t, filepath.Join(logs, "pkexec.pkg")); got != strings.TrimSpace(string(debBytes)) {
		t.Fatalf("pkexec installed %q, want the verified package", got)
	}
}

// Without a target, the running AppImage ($APPIMAGE) is updated and relaunched.
func TestInstallAndRelaunchDefaultsToRunningAppImage(t *testing.T) {
	fakeTools(t, nil)
	target := newAppImage(t)
	t.Setenv("APPIMAGE", target)
	var gotApp string
	captureExit(t)
	data := tarGz(t, "App_2.0.0_amd64.AppImage", []byte("\x7fELF v2"))
	err := InstallAndRelaunch(writeArtifact(t, data), "", append(signedFor(t, data), WithRelaunchRunner(func(app string, _ int) error {
		gotApp = app
		return nil
	}))...)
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
	exits := captureExit(t)
	called := false
	data := tarGz(t, "README", []byte("x"))
	err := InstallAndRelaunch(writeArtifact(t, data), target, append(signedFor(t, data), WithRelaunchRunner(func(string, int) error {
		called = true
		return nil
	}))...)
	if err == nil || called || *exits != 0 {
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

// An embedder that downloads without the plugin's verification and gives the key only
// to NewBundleInstaller still gets the update's signature passed on relaunch, as it did
// before #86. Since #86 the signature came only with the plugin's context key, so this
// install was refused as unverified.
func TestNewBundleInstallerRelaunchPassesSignatureWithoutContext(t *testing.T) {
	fakeTools(t, nil)
	captureExit(t)
	target := newAppImage(t)
	data := []byte("\x7fELF new")
	kp := generateTestMinisignKeypair(t, [8]byte{3, 3, 3, 3, 3, 3, 3, 3})
	install := NewBundleInstaller(target, true, WithMinisignPublicKey(kp.tauriBase64PubKey()), WithRelaunchRunner(func(string, int) error { return nil }))
	if err := install(context.Background(), writeArtifact(t, data), UpdateInfo{Version: "2.0.0", Signature: signedWith(kp, data, "2.0.0")}); err != nil {
		t.Fatalf("NewBundleInstaller(relaunch) without the plugin context = %v", err)
	}
	assertAppImage(t, target, "\x7fELF new")
}

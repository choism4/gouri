//go:build windows

package updater

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// InstallAndRelaunch on Windows runs the NSIS or MSI installer with the restart
// switches, so the installer relaunches the app, and exits, as tauri-plugin-updater
// does. Before the fix it treated the installer as a .app archive and failed.
func TestInstallAndRelaunchRunsWindowsInstallerWithRestart(t *testing.T) {
	l := captureLaunch(t)
	origArgs := os.Args
	os.Args = []string{origArgs[0], "--flag"}
	defer func() { os.Args = origArgs }()

	if err := InstallAndRelaunch(artifact(t, exeBytes), "", signedFor(t, exeBytes)...); err != nil {
		t.Fatalf("InstallAndRelaunch(NSIS) = %v", err)
	}
	if want := `/P /UPDATE /R /ARGS --flag`; l.params != want {
		t.Fatalf("NSIS params = %q, want %q", l.params, want)
	}
	if !l.exited {
		t.Fatal("app did not exit after starting the installer")
	}

	l = captureLaunch(t)
	t.Setenv("SYSTEMROOT", `C:\Windows`)
	cfg := WindowsConfig{InstallMode: WindowsInstallQuiet}
	if err := InstallAndRelaunch(artifact(t, msiBytes), "", append(signedFor(t, msiBytes), WithInstallerWindowsConfig(cfg))...); err != nil {
		t.Fatalf("InstallAndRelaunch(MSI) = %v", err)
	}
	if l.file != `C:\Windows\System32\msiexec.exe` || !strings.Contains(l.params, "/quiet") || !strings.Contains(l.params, `AUTOLAUNCHAPP=True LAUNCHAPPARGS="--flag"`) {
		t.Fatalf("msiexec launch = %q %q", l.file, l.params)
	}
	if !l.exited {
		t.Fatal("app did not exit after starting msiexec")
	}
}

// InstallAndRelaunch starts an installer that raises the UAC prompt and runs as
// administrator, so it must refuse an archive whose minisign signature it cannot
// verify, before ShellExecuteW, as Plugin.Install does. Before the fix it ran any
// file it was given.
func TestInstallAndRelaunchRefusesUnverifiedInstaller(t *testing.T) {
	for name, opts := range unverifiedCases(t, exeBytes) {
		t.Run(name, func(t *testing.T) {
			l := captureLaunch(t)
			err := InstallAndRelaunch(artifact(t, exeBytes), "", opts...)
			if err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) {
				t.Fatalf("InstallAndRelaunch(unverified setup) = %v, want %s", err, ErrCodeSignatureInvalid)
			}
			if l.file != "" || l.exited {
				t.Fatalf("launched %q (exited=%v) for an unverified installer", l.file, l.exited)
			}
		})
	}
}

// The verified private copy is removed before the app exits for the installer.
// Before, installWindows exited first (cleanup only ran after it returned, which a
// real exit never does), so every update left %TEMP%\gouri-verified-update-*\update
// behind.
func TestInstallAndRelaunchRemovesVerifiedCopyOnWindows(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	l := captureLaunch(t)
	var leftAtExit []string
	exitProcess = func(int) {
		l.exited = true
		leftAtExit, _ = filepath.Glob(filepath.Join(tmp, "gouri-verified-update-*"))
	}
	if err := InstallAndRelaunch(artifact(t, exeBytes), "", signedFor(t, exeBytes)...); err != nil {
		t.Fatalf("InstallAndRelaunch = %v", err)
	}
	if !l.exited {
		t.Fatal("app did not exit after starting the installer")
	}
	if len(leftAtExit) != 0 {
		t.Fatalf("verified copy still present when the app exits: %v", leftAtExit)
	}
}

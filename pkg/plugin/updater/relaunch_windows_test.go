//go:build windows

package updater

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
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

// The built-in Windows installer runs the bytes Install verified, not whatever the
// downloaded path holds by then. Before, it reopened the file by path, so a setup
// swapped after Download was started with the UAC prompt.
func TestBuiltInWindowsInstallerRunsVerifiedBytes(t *testing.T) {
	data := exeBytes
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) }))
	defer srv.Close()
	kp := generateTestMinisignKeypair(t, [8]byte{5, 5, 5, 5, 5, 5, 5, 5})
	p := New(WithCurrentVersion("1.0.0"), WithDownloadDir(t.TempDir()), WithPublicKey(kp.tauriBase64PubKey()))
	defer p.CloseAll()
	rid := p.AddPending(UpdateInfo{Version: "2.0.0", DownloadURL: srv.URL, Signature: signedWith(kp, data, "2.0.0")})
	path, err := p.Download(context.Background(), rid, nil, nil)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if err := os.WriteFile(path, []byte("MZ\x90\x00 evil"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := captureLaunch(t)
	if err := p.Install(context.Background(), rid); err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) {
		t.Fatalf("Install(swapped setup) = %v, want %s", err, ErrCodeSignatureInvalid)
	}
	if l.file != "" || l.exited {
		t.Fatalf("launched %q (exited=%v) for a setup that no longer matches the download", l.file, l.exited)
	}

	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	l = captureLaunch(t)
	var leftAtExit []string
	exitProcess = func(int) {
		l.exited = true
		leftAtExit, _ = filepath.Glob(filepath.Join(tmp, "gouri-verified-update-*"))
	}
	if err := p.Install(context.Background(), rid); err != nil {
		t.Fatalf("Install(verified setup) = %v", err)
	}
	if got, _ := os.ReadFile(l.file); string(got) != string(data) || !l.exited {
		t.Fatalf("launched %q holding %q (exited=%v), want the verified setup", l.file, got, l.exited)
	}
	if len(leftAtExit) != 0 {
		t.Fatalf("verified copy still present when the app exits: %v", leftAtExit)
	}
}

func TestMSIRestartAfterInstall(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(msiBytes) }))
	defer srv.Close()
	kp := generateTestMinisignKeypair(t, [8]byte{1})
	p := New(WithCurrentVersion("1.0.0"), WithDownloadDir(tmp), WithPublicKey(kp.tauriBase64PubKey()))
	defer p.CloseAll()
	p.AddPending(UpdateInfo{RID: 1, Version: "2.0.0", DownloadURL: srv.URL, Signature: signedWith(kp, msiBytes, "2.0.0")})
	r := ipc.NewRouter()
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{CmdDownloadAndInstall, CmdInstall} {
		for _, tc := range []struct {
			args    string
			restart bool
		}{
			{`{"rid":1,"restartAfterInstall":false}`, false},
			{`{"rid":1}`, true},
			{`{"rid":1,"restartAfterInstall":true}`, true},
		} {
			l := captureLaunch(t)
			resp := r.Handle(context.Background(), core.InvokeRequest{ID: "install", Cmd: cmd, Args: []byte(tc.args)})
			if !resp.OK {
				t.Fatalf("%s: %s", cmd, resp.Error)
			}
			if !l.exited || filepath.Base(l.file) != "msiexec.exe" ||
				strings.Contains(l.params, "AUTOLAUNCHAPP=True") != tc.restart ||
				strings.Contains(l.params, "LAUNCHAPPARGS=") != tc.restart {
				t.Errorf("%s %s: launched %q %q, exited=%v", cmd, tc.args, l.file, l.params, l.exited)
			}
		}
	}
}

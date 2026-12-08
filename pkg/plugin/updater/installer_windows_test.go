//go:build windows

package updater

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type launch struct {
	file, params string
	exited       bool
}

// captureLaunch replaces ShellExecuteW and the process exit so nothing is started.
func captureLaunch(t *testing.T) *launch {
	t.Helper()
	l := &launch{}
	origExec, origExit := shellExecute, exitProcess
	shellExecute = func(file, params string) error {
		l.file, l.params = file, params
		return nil
	}
	exitProcess = func(int) { l.exited = true }
	t.Cleanup(func() { shellExecute, exitProcess = origExec, origExit })
	return l
}

func artifact(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "gouri-update-1")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

var (
	exeBytes = []byte("MZ\x90\x00 setup")
	msiBytes = []byte("\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1 msi")
)

func TestWindowsNSISUpdateRunsSetupThenExits(t *testing.T) {
	l := captureLaunch(t)
	err := installWindows(artifact(t, exeBytes), UpdateInfo{Version: "2.0.0"}, WindowsConfig{}, true, []string{"--flag", "some space"})
	if err != nil {
		t.Fatalf("installWindows(.exe) = %v", err)
	}
	if !strings.HasSuffix(l.file, ".exe") {
		t.Fatalf("launched %q, want the setup copied to an .exe", l.file)
	}
	if got, _ := os.ReadFile(l.file); !bytes.Equal(got, exeBytes) {
		t.Fatal("launched setup differs from the verified artifact")
	}
	if want := `/P /UPDATE /R /ARGS --flag "some space"`; l.params != want {
		t.Fatalf("NSIS params = %q, want %q", l.params, want)
	}
	if !l.exited {
		t.Fatal("app did not exit after starting the installer")
	}
}

func TestWindowsMSIUpdateRunsMsiexec(t *testing.T) {
	l := captureLaunch(t)
	t.Setenv("SYSTEMROOT", `C:\Windows`)
	err := installWindows(artifact(t, msiBytes), UpdateInfo{Version: "2.0.0"}, WindowsConfig{InstallMode: WindowsInstallQuiet, InstallerArgs: []string{"X=1"}}, true, nil)
	if err != nil {
		t.Fatalf("installWindows(.msi) = %v", err)
	}
	if l.file != `C:\Windows\System32\msiexec.exe` {
		t.Fatalf("launched %q, want msiexec", l.file)
	}
	if !strings.HasPrefix(l.params, `/i "`) || !strings.Contains(l.params, `.msi" /quiet /promptrestart X=1 AUTOLAUNCHAPP=True LAUNCHAPPARGS=""`) {
		t.Fatalf("msiexec params = %q", l.params)
	}
	if !l.exited {
		t.Fatal("app did not exit after starting msiexec")
	}
}

func TestWindowsZippedInstallerIsExtracted(t *testing.T) {
	l := captureLaunch(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("App_2.0.0_x64-setup.exe")
	_, _ = w.Write(exeBytes)
	_ = zw.Close()
	if err := installWindows(artifact(t, buf.Bytes()), UpdateInfo{Version: "2.0.0"}, WindowsConfig{}, false, nil); err != nil {
		t.Fatalf("installWindows(.zip) = %v", err)
	}
	if filepath.Base(l.file) != "App_2.0.0_x64-setup.exe" || l.params != "/P /UPDATE" {
		t.Fatalf("launched %q %q", l.file, l.params)
	}
}

func TestWindowsRejectsUnknownArtifactAndMode(t *testing.T) {
	l := captureLaunch(t)
	if err := installWindows(artifact(t, []byte("payload")), UpdateInfo{Version: "2.0.0"}, WindowsConfig{}, true, nil); err == nil {
		t.Fatal("non-installer payload accepted")
	}
	if err := installWindows(artifact(t, exeBytes), UpdateInfo{Version: "2.0.0"}, WindowsConfig{InstallMode: "silent"}, true, nil); err == nil {
		t.Fatal(`installMode "silent" accepted`)
	}
	if l.file != "" || l.exited {
		t.Fatalf("something was launched (%q) or the app exited", l.file)
	}
}

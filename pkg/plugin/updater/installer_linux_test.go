//go:build linux

package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var debBytes = []byte("!<arch>\ndebian-binary   1  0  0  100644  4  `\n2.0\n")

// fakeTools puts shell scripts named after the privileged helpers first on PATH, so
// the host's real pkexec, sudo, zenity or kdialog are never run. Helpers not given
// behave as missing. Each records its arguments and a copy of the package to log/<name>.
func fakeTools(t *testing.T, scripts map[string]string) string {
	t.Helper()
	bin := t.TempDir()
	logDir := t.TempDir()
	all := map[string]string{"pkexec": "exit 127", "sudo": "exit 127", "zenity": "exit 127", "kdialog": "exit 127"}
	for name, body := range scripts {
		all[name] = body
	}
	for name, body := range all {
		script := "#!/bin/sh\nLOG=" + logDir + "/" + name + "\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	return logDir
}

const recordAndSucceed = `echo "$@" > "$LOG.args"; for a; do last="$a"; done; cp "$last" "$LOG.pkg"; exit 0`

func writeArtifact(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "gouri-update-1")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("expected %s: %v", filepath.Base(path), err)
	}
	return strings.TrimSpace(string(b))
}

func TestLinuxDebInstallsWithPkexec(t *testing.T) {
	logs := fakeTools(t, map[string]string{"pkexec": recordAndSucceed})
	if err := installLinux(context.Background(), writeArtifact(t, debBytes), ""); err != nil {
		t.Fatalf("installLinux(.deb) = %v", err)
	}
	args := readLog(t, filepath.Join(logs, "pkexec.args"))
	if !strings.HasPrefix(args, "dpkg -i ") || !strings.HasSuffix(args, "/package.deb") {
		t.Fatalf("pkexec args = %q, want dpkg -i .../package.deb", args)
	}
	if got := readLog(t, filepath.Join(logs, "pkexec.pkg")); got != strings.TrimSpace(string(debBytes)) {
		t.Fatalf("package handed to dpkg differs from the verified artifact: %q", got)
	}
}

func TestLinuxRPMFallsBackToGraphicalSudo(t *testing.T) {
	logs := fakeTools(t, map[string]string{
		"pkexec": "exit 126",
		"zenity": `echo "s3cret"`,
		"sudo":   `cat > "$LOG.stdin"; ` + recordAndSucceed,
	})
	if err := installLinux(context.Background(), writeArtifact(t, []byte("\xED\xAB\xEE\xDB\x03\x00rpm")), ""); err != nil {
		t.Fatalf("installLinux(.rpm) = %v", err)
	}
	if args := readLog(t, filepath.Join(logs, "sudo.args")); !strings.HasPrefix(args, "-S rpm -U ") || !strings.HasSuffix(args, "/package.rpm") {
		t.Fatalf("sudo args = %q, want -S rpm -U .../package.rpm", args)
	}
	if pw := readLog(t, filepath.Join(logs, "sudo.stdin")); pw != "s3cret" {
		t.Fatalf("sudo -S stdin = %q", pw)
	}
}

func TestLinuxPackageFallsBackToTerminalSudo(t *testing.T) {
	logs := fakeTools(t, map[string]string{
		"pkexec": "exit 1",
		"sudo":   `if [ "$1" = "-S" ]; then exit 1; fi; ` + recordAndSucceed,
	})
	if err := installLinux(context.Background(), writeArtifact(t, debBytes), ""); err != nil {
		t.Fatalf("installLinux(.deb) = %v", err)
	}
	if args := readLog(t, filepath.Join(logs, "sudo.args")); !strings.HasPrefix(args, "dpkg -i ") {
		t.Fatalf("sudo args = %q", args)
	}
}

func TestLinuxPackageFailsWhenEveryPrivilegeRouteFails(t *testing.T) {
	fakeTools(t, map[string]string{"pkexec": "exit 1", "sudo": "exit 1"})
	if err := installLinux(context.Background(), writeArtifact(t, debBytes), ""); err == nil {
		t.Fatal("installLinux reported success although pkexec and sudo failed")
	}
}

func newAppImage(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "App.AppImage")
	if err := os.WriteFile(p, []byte("\x7fELF old"), 0o750); err != nil {
		t.Fatal(err)
	}
	return p
}

func assertAppImage(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("AppImage = %q, %v; want %q", got, err, want)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o750 {
		t.Fatalf("AppImage mode = %v, want 0750", fi.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("app dir has leftovers: %v", entries)
	}
}

func TestLinuxAppImageIsReplaced(t *testing.T) {
	fakeTools(t, nil)
	target := newAppImage(t)
	if err := installLinux(context.Background(), writeArtifact(t, []byte("\x7fELF new")), target); err != nil {
		t.Fatalf("installLinux(AppImage) = %v", err)
	}
	assertAppImage(t, target, "\x7fELF new")
}

// The AppImage is replaced by renaming a complete sibling file over it, so the path
// always holds a runnable app: the old one until the new one is fully written.
// Before, the old AppImage was moved away first and the path was missing (then a
// partial file) while the update was written.
func TestLinuxAppImageReplaceKeepsTargetUntilCommit(t *testing.T) {
	fakeTools(t, nil)
	target := newAppImage(t)
	checked := false
	orig := appImageWritten
	appImageWritten = func(staged string) {
		checked = true
		if got, err := os.ReadFile(target); err != nil || string(got) != "\x7fELF old" {
			t.Errorf("while the update is staged the AppImage is %q, %v; want the old app", got, err)
		}
		if filepath.Dir(staged) != filepath.Dir(target) {
			t.Errorf("update staged at %q, want beside %q so the rename is atomic", staged, target)
		}
		if fi, err := os.Stat(staged); err != nil || fi.Mode().Perm() != 0o750 {
			t.Errorf("staged update mode = %v, %v; want 0750 before the rename", fi, err)
		}
	}
	t.Cleanup(func() { appImageWritten = orig })
	if err := installLinux(context.Background(), writeArtifact(t, []byte("\x7fELF new")), target); err != nil {
		t.Fatalf("installLinux(AppImage) = %v", err)
	}
	if !checked {
		t.Fatal("the update was not staged beside the AppImage")
	}
	assertAppImage(t, target, "\x7fELF new")
}

func tarGz(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write(data)
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func TestLinuxCompressedAppImageIsExtracted(t *testing.T) {
	fakeTools(t, nil)
	target := newAppImage(t)
	if err := installLinux(context.Background(), writeArtifact(t, tarGz(t, "App_2.0.0_amd64.AppImage", []byte("\x7fELF v2"))), target); err != nil {
		t.Fatalf("installLinux(AppImage.tar.gz) = %v", err)
	}
	assertAppImage(t, target, "\x7fELF v2")
}

func TestLinuxArchiveWithoutAppImageLeavesAppIntact(t *testing.T) {
	fakeTools(t, nil)
	target := newAppImage(t)
	if err := installLinux(context.Background(), writeArtifact(t, tarGz(t, "README", []byte("x"))), target); err == nil {
		t.Fatal("archive without an AppImage was accepted")
	}
	assertAppImage(t, target, "\x7fELF old")
}

func TestLinuxAppImageNeedsAppImageEnv(t *testing.T) {
	fakeTools(t, nil)
	if err := installLinux(context.Background(), writeArtifact(t, []byte("\x7fELF new")), ""); err == nil || !strings.Contains(err.Error(), "APPIMAGE") {
		t.Fatalf("installLinux without $APPIMAGE = %v", err)
	}
	if err := installLinux(context.Background(), writeArtifact(t, []byte("#!/bin/sh\n")), ""); err == nil {
		t.Fatal("a shell script was accepted as an update")
	}
}

// Before this change Install had no Linux installer and returned ERR_UNSUPPORTED for
// the .deb that gouri build signs as the updater artifact.
func TestInstallUsesBuiltInLinuxInstaller(t *testing.T) {
	logs := fakeTools(t, map[string]string{"pkexec": recordAndSucceed})
	t.Setenv("APPIMAGE", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(debBytes) }))
	defer srv.Close()
	kp := generateTestMinisignKeypair(t, [8]byte{4, 4, 4, 4, 4, 4, 4, 4})
	sig := base64.StdEncoding.EncodeToString([]byte(kp.sign(debBytes, true, "timestamp:1765000000\tfile:app_2.0.0_amd64.deb\tversion:2.0.0")))
	p := New(WithCurrentVersion("1.0.0"), WithDownloadDir(t.TempDir()), WithPublicKey(kp.tauriBase64PubKey()))
	defer p.CloseAll()
	rid := p.AddPending(UpdateInfo{Version: "2.0.0", DownloadURL: srv.URL, Signature: sig})
	if _, err := p.Download(context.Background(), rid, nil, nil); err != nil {
		t.Fatalf("Download: %v", err)
	}
	if err := p.Install(context.Background(), rid); err != nil {
		t.Fatalf("Install(.deb) = %v", err)
	}
	if args := readLog(t, filepath.Join(logs, "pkexec.args")); !strings.HasPrefix(args, "dpkg -i ") {
		t.Fatalf("pkexec args = %q", args)
	}
}

// pluginWithDownload returns a plugin whose pending update (signed for version 2.0.0)
// has been downloaded and verified, and the downloaded file's path.
func pluginWithDownload(t *testing.T, data []byte) (*Plugin, uint64, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) }))
	t.Cleanup(srv.Close)
	kp := generateTestMinisignKeypair(t, [8]byte{5, 5, 5, 5, 5, 5, 5, 5})
	p := New(WithCurrentVersion("1.0.0"), WithDownloadDir(t.TempDir()), WithPublicKey(kp.tauriBase64PubKey()))
	t.Cleanup(p.CloseAll)
	rid := p.AddPending(UpdateInfo{Version: "2.0.0", DownloadURL: srv.URL, Signature: signedWith(kp, data, "2.0.0")})
	path, err := p.Download(context.Background(), rid, nil, nil)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	return p, rid, path
}

// The built-in Linux installer installs the bytes Install verified, not whatever the
// downloaded path holds by then. Before, it reopened the file by path, so a package
// swapped after Download was installed as root.
func TestBuiltInLinuxInstallerInstallsVerifiedBytes(t *testing.T) {
	logs := fakeTools(t, map[string]string{"pkexec": recordAndSucceed})
	t.Setenv("APPIMAGE", "")
	p, rid, path := pluginWithDownload(t, debBytes)
	swapped := append(append([]byte(nil), debBytes...), []byte("swapped")...)
	if err := os.WriteFile(path, swapped, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.Install(context.Background(), rid); err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) {
		t.Fatalf("Install(swapped .deb) = %v, want %s", err, ErrCodeSignatureInvalid)
	}
	if _, err := os.Stat(filepath.Join(logs, "pkexec.args")); err == nil {
		t.Fatal("pkexec ran a package that no longer matches the verified download")
	}

	target := newAppImage(t)
	t.Setenv("APPIMAGE", target)
	p, rid, path = pluginWithDownload(t, []byte("\x7fELF v2"))
	if err := os.WriteFile(path, []byte("\x7fELF evil"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.Install(context.Background(), rid); err == nil {
		t.Fatal("Install(swapped AppImage) succeeded")
	}
	assertAppImage(t, target, "\x7fELF old")
	if err := os.WriteFile(path, []byte("\x7fELF v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.Install(context.Background(), rid); err != nil {
		t.Fatalf("Install(verified AppImage) = %v", err)
	}
	assertAppImage(t, target, "\x7fELF v2")
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "gouri-verified-update-*")); len(left) != 0 {
		t.Errorf("verified copies left behind: %v", left)
	}
}

func TestDebUpdatePrefersDebFromCombinedManifest(t *testing.T) {
	t.Setenv("APPIMAGE", "")
	key := DefaultTarget()
	m := Manifest{Version: "2.0.0", Platforms: map[string]PlatformArtifact{
		key:               {URL: "https://example.invalid/app.AppImage"},
		key + "-appimage": {URL: "https://example.invalid/app.AppImage"},
		key + "-deb":      {URL: "https://example.invalid/app.deb"},
	}}
	check := func(target, want string) {
		t.Helper()
		got, _, _, err := resolvePlatformArtifact(m, target)
		if err != nil || got != want {
			t.Errorf("target %q selected %q, %v, want %q", target, got, err, want)
		}
	}
	check("", m.Platforms[key+"-deb"].URL)
	check(key, m.Platforms[key].URL)
	m.Platforms[key+"-rpm"] = PlatformArtifact{URL: "https://example.invalid/app.rpm"}
	check("", m.Platforms[key].URL)
	t.Setenv("APPIMAGE", "/tmp/app.AppImage")
	delete(m.Platforms, key)
	check("", m.Platforms[key+"-appimage"].URL)
	check(key+"-deb", m.Platforms[key+"-deb"].URL)
}

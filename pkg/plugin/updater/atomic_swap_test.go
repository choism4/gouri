package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func createTestAppTarGz(t *testing.T, archivePath, appName, versionContent string) {
	t.Helper()
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	gzw := gzip.NewWriter(f)
	tw := tar.NewWriter(gzw)

	writeDir := func(name string) {
		if err := tw.WriteHeader(&tar.Header{
			Name:     name,
			Typeflag: tar.TypeDir,
			Mode:     0o755,
		}); err != nil {
			t.Fatal(err)
		}
	}
	writeFile := func(name string, data []byte, mode int64) {
		if err := tw.WriteHeader(&tar.Header{
			Name:     name,
			Typeflag: tar.TypeReg,
			Mode:     mode,
			Size:     int64(len(data)),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	writeLink := func(name, target string) {
		if err := tw.WriteHeader(&tar.Header{
			Name:     name,
			Typeflag: tar.TypeSymlink,
			Linkname: target,
			Mode:     0o777,
		}); err != nil {
			t.Fatal(err)
		}
	}

	writeDir(appName + "/")
	writeDir(appName + "/Contents/")
	writeDir(appName + "/Contents/MacOS/")
	writeDir(appName + "/Contents/Frameworks/")
	writeFile(appName+"/Contents/Info.plist", []byte(versionContent), 0o644)
	writeFile(appName+"/Contents/MacOS/DemoApp", []byte("BIN-"+versionContent), 0o755)
	writeFile(appName+"/Contents/Frameworks/libcore.2.dylib", []byte("DYLIB-"+versionContent), 0o755)
	writeLink(appName+"/Contents/Frameworks/libcore.dylib", "libcore.2.dylib")

	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
}

func createTestAppZip(t *testing.T, archivePath, appName, versionContent string) {
	t.Helper()
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)

	writeFile := func(name string, data []byte, mode os.FileMode) {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.SetMode(mode)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}

	writeFile(appName+"/Contents/Info.plist", []byte(versionContent), 0o644)
	writeFile(appName+"/Contents/MacOS/DemoApp", []byte("BIN-"+versionContent), 0o755)
	writeFile(appName+"/Contents/Frameworks/libcore.3.dylib", []byte("DYLIB-"+versionContent), 0o755)
	writeFile(appName+"/Contents/Frameworks/libcore.dylib", []byte("libcore.3.dylib"), os.ModeSymlink|0o777)

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeExistingAppBundle(t *testing.T, targetApp, versionContent string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(targetApp, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetApp, "Contents", "Info.plist"), []byte(versionContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetApp, "Contents", "MacOS", "DemoApp"), []byte("BIN-"+versionContent), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestInstallBundleTarGzAndZipPreservesSymlinks(t *testing.T) {
	t.Run("tar.gz atomic swap", func(t *testing.T) {
		root := t.TempDir()
		targetApp := filepath.Join(root, "DemoApp.app")
		writeExistingAppBundle(t, targetApp, "v1.0.0")

		archivePath := filepath.Join(t.TempDir(), "update.tar.gz")
		createTestAppTarGz(t, archivePath, "DemoApp.app", "v2.0.0")

		if err := InstallBundle(archivePath, targetApp); err != nil {
			t.Fatalf("InstallBundle(.tar.gz) failed: %v", err)
		}

		gotPlist, err := os.ReadFile(filepath.Join(targetApp, "Contents", "Info.plist"))
		if err != nil || string(gotPlist) != "v2.0.0" {
			t.Fatalf("Info.plist = (%q, %v), want v2.0.0", string(gotPlist), err)
		}

		if runtime.GOOS != "windows" {
			linkPath := filepath.Join(targetApp, "Contents", "Frameworks", "libcore.dylib")
			linfo, err := os.Lstat(linkPath)
			if err != nil || linfo.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("expected libcore.dylib symlink preserved, err=%v mode=%v", err, linfo)
			}
			target, err := os.Readlink(linkPath)
			if err != nil || target != "libcore.2.dylib" {
				t.Fatalf("Readlink = (%q, %v), want libcore.2.dylib", target, err)
			}
		}

		// Backup must be cleaned up on success.
		matches, _ := filepath.Glob(targetApp + ".bak.*")
		if len(matches) != 0 {
			t.Fatalf("expected backup removed on success, found %v", matches)
		}
	})

	t.Run("zip atomic swap and relaunch", func(t *testing.T) {
		root := t.TempDir()
		targetApp := filepath.Join(root, "DemoApp.app")
		writeExistingAppBundle(t, targetApp, "v1.0.0")

		archivePath := filepath.Join(t.TempDir(), "update.zip")
		createTestAppZip(t, archivePath, "DemoApp.app", "v3.0.0")

		var relaunchedApp string
		var relaunchedPID int
		err := InstallAndRelaunch(archivePath, targetApp, WithRelaunchRunner(func(app string, pid int) error {
			relaunchedApp = app
			relaunchedPID = pid
			return nil
		}))
		if err != nil {
			t.Fatalf("InstallAndRelaunch(.zip) failed: %v", err)
		}

		gotPlist, err := os.ReadFile(filepath.Join(targetApp, "Contents", "Info.plist"))
		if err != nil || string(gotPlist) != "v3.0.0" {
			t.Fatalf("Info.plist = (%q, %v), want v3.0.0", string(gotPlist), err)
		}
		if relaunchedApp != targetApp || relaunchedPID != os.Getpid() {
			t.Fatalf("relaunch runner got (%q, %d), want (%q, %d)", relaunchedApp, relaunchedPID, targetApp, os.Getpid())
		}

		if runtime.GOOS != "windows" {
			linkPath := filepath.Join(targetApp, "Contents", "Frameworks", "libcore.dylib")
			linfo, err := os.Lstat(linkPath)
			if err != nil || linfo.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("expected zip symlink preserved, err=%v", err)
			}
		}
	})
}

func TestInstallBundleRollbackOnReplacementFailure(t *testing.T) {
	root := t.TempDir()
	targetApp := filepath.Join(root, "DemoApp.app")
	writeExistingAppBundle(t, targetApp, "v1.0.0-original")

	archivePath := filepath.Join(t.TempDir(), "update.tar.gz")
	createTestAppTarGz(t, archivePath, "DemoApp.app", "v2.0.0-new")

	calls := 0
	injectedErr := errors.New("simulated rename failure")
	err := InstallBundle(archivePath, targetApp, WithRenameFunc(func(oldpath, newpath string) error {
		calls++
		if calls == 1 {
			// Step 1: target.app -> target.app.bak.<pid> succeeds.
			return os.Rename(oldpath, newpath)
		}
		// Step 2: staged.app -> target.app fails, triggering rollback.
		return injectedErr
	}))
	if err == nil || !errors.Is(err, injectedErr) {
		t.Fatalf("expected rollback error wrapping injectedErr, got %v", err)
	}

	// Original target.app must be fully restored!
	gotPlist, readErr := os.ReadFile(filepath.Join(targetApp, "Contents", "Info.plist"))
	if readErr != nil || string(gotPlist) != "v1.0.0-original" {
		t.Fatalf("rollback failed: Info.plist = (%q, %v), want v1.0.0-original", string(gotPlist), readErr)
	}

	// Backup path must no longer exist because it was renamed back to target.app.
	matches, _ := filepath.Glob(targetApp + ".bak.*")
	if len(matches) != 0 {
		t.Fatalf("expected backup restored cleanly, found leftover %v", matches)
	}
}

func TestUpdaterMinisignWithAtomicBundleInstallerEndToEnd(t *testing.T) {
	kp := generateTestMinisignKeypair(t, [8]byte{0xAA, 0xBB, 0xCC, 0xDD, 0x01, 0x02, 0x03, 0x04})

	root := t.TempDir()
	targetApp := filepath.Join(root, "DemoApp.app")
	writeExistingAppBundle(t, targetApp, "v1.0.0")

	archivePath := filepath.Join(t.TempDir(), "release.tar.gz")
	createTestAppTarGz(t, archivePath, "DemoApp.app", "v2.1.0")
	archiveBytes, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	sigText := kp.sign(archiveBytes, true, "timestamp:1765000000\tfile:release.tar.gz")

	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/latest.json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Manifest{
			Version: "2.1.0",
			Platforms: map[string]PlatformArtifact{
				"darwin-aarch64": {
					URL:       srvURL + "/DemoApp.app.tar.gz",
					Signature: base64.StdEncoding.EncodeToString([]byte(sigText)),
				},
			},
		})
	})
	mux.HandleFunc("/DemoApp.app.tar.gz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archiveBytes)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	relaunched := false
	p := New(
		WithConfig(Config{
			CurrentVersion: "1.0.0",
			Target:         "darwin-aarch64",
			PublicKey:      kp.tauriBase64PubKey(),
			Endpoints:      []string{srv.URL + "/latest.json"},
			DownloadDir:    t.TempDir(),
		}),
		WithInstaller(NewBundleInstaller(targetApp, true, WithRelaunchRunner(func(app string, _ int) error {
			relaunched = app == targetApp
			return nil
		}))),
	)
	defer p.CloseAll()

	info, err := p.Check(context.Background(), CheckOptions{})
	if err != nil || info == nil {
		t.Fatalf("Check() = (%v, %v)", info, err)
	}
	if err := p.DownloadAndInstall(context.Background(), info.RID, nil, nil); err != nil {
		t.Fatalf("DownloadAndInstall() failed: %v", err)
	}

	gotPlist, err := os.ReadFile(filepath.Join(targetApp, "Contents", "Info.plist"))
	if err != nil || string(gotPlist) != "v2.1.0" {
		t.Fatalf("updated Info.plist = (%q, %v), want v2.1.0", string(gotPlist), err)
	}
	if !relaunched {
		t.Fatal("expected relaunch runner to be invoked")
	}
}

func TestAppBundlePathFromExecutable(t *testing.T) {
	got := appBundlePathFromExecutable("/Applications/MyApp.app/Contents/MacOS/MyApp")
	if got != filepath.Clean("/Applications/MyApp.app") {
		t.Fatalf("appBundlePathFromExecutable = %q, want /Applications/MyApp.app", got)
	}
	if none := appBundlePathFromExecutable("/usr/local/bin/myapp"); none != "" {
		t.Fatalf("expected empty bundle path for non-bundle binary, got %q", none)
	}
}

type tarTestEntry struct {
	name     string
	typeflag byte
	linkname string
	body     string
}

func writeTarGzEntries(t *testing.T, archivePath string, entries []tarTestEntry) {
	t.Helper()
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: e.typeflag, Linkname: e.linkname, Mode: 0o755}
		if e.typeflag == tar.TypeReg {
			hdr.Mode = 0o644
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if e.typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
}

// Each symlink below is lexically inside the staging directory, but "a" -> "." makes
// "a/b" physically one level shallower than its name, so "a/b/l" -> "../.." resolves
// above the staging directory and "a/b/l/escaped.txt" would be written next to the
// installed app bundle.
func TestInstallBundleRejectsWritesThroughSymlinkedParents(t *testing.T) {
	root := t.TempDir()
	targetApp := filepath.Join(root, "Apps", "Demo.app")
	if err := os.MkdirAll(filepath.Dir(targetApp), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(root, "evil.tar.gz")
	writeTarGzEntries(t, archive, []tarTestEntry{
		{name: "a", typeflag: tar.TypeSymlink, linkname: "."},
		{name: "a/b/", typeflag: tar.TypeDir},
		{name: "a/b/l", typeflag: tar.TypeSymlink, linkname: "../.."},
		{name: "a/b/l/escaped.txt", typeflag: tar.TypeReg, body: "pwned"},
		{name: "Demo.app/Contents/Info.plist", typeflag: tar.TypeReg, body: "<plist/>"},
	})

	err := InstallBundle(archive, targetApp)
	escaped := filepath.Join(filepath.Dir(targetApp), "escaped.txt")
	if _, statErr := os.Stat(escaped); statErr == nil {
		t.Fatalf("archive entry was written outside the staging directory to %s", escaped)
	}
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("InstallBundle error = %v, want a symlink traversal rejection", err)
	}
	if _, statErr := os.Stat(targetApp); !os.IsNotExist(statErr) {
		t.Fatalf("target bundle must not be installed from a rejected archive (stat err %v)", statErr)
	}
}

func TestBundleInstallerLeavesRelaunchToApp(t *testing.T) {
	target := filepath.Join(t.TempDir(), "DemoApp.app")
	writeExistingAppBundle(t, target, "v1.0.0")
	archive := filepath.Join(t.TempDir(), "update.tar.gz")
	createTestAppTarGz(t, archive, "DemoApp.app", "v2.0.0")
	install := NewBundleInstaller(target, false, WithRelaunchRunner(func(string, int) error {
		t.Error("installer requested a relaunch")
		return nil
	}))
	if err := install(context.Background(), archive, UpdateInfo{}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(target, "Contents", "Info.plist")); err != nil || string(got) != "v2.0.0" {
		t.Fatalf("updated Info.plist = %q, %v", got, err)
	}
}

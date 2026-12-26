package updater

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func appArchive(t *testing.T, version string) (string, []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "update.tar.gz")
	createTestAppTarGz(t, path, "DemoApp.app", version)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, data
}

// With a public key and a signature the .app path verifies the archive like the
// Windows and Linux installers do (and like Tauri on every platform). Before, it
// installed any archive it was given and ignored both options.
func TestInstallBundleVerifiesWhenKeyAndSignatureGiven(t *testing.T) {
	kp := generateTestMinisignKeypair(t, [8]byte{9, 9, 9, 9, 9, 9, 9, 9})
	archive, data := appArchive(t, "v2")
	tampered, _ := appArchive(t, "evil")
	cases := map[string]struct {
		archive string
		opts    []SwapOption
	}{
		"tampered archive":      {tampered, []SwapOption{WithMinisignPublicKey(kp.tauriBase64PubKey()), WithMinisignSignature(signedWith(kp, data, ""))}},
		"key without signature": {archive, []SwapOption{WithMinisignPublicKey(kp.tauriBase64PubKey())}},
		"signature without key": {archive, []SwapOption{WithMinisignSignature(signedWith(kp, data, ""))}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "DemoApp.app")
			writeExistingAppBundle(t, target, "v1")
			err := InstallBundle(c.archive, target, c.opts...)
			if err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) {
				t.Fatalf("InstallBundle = %v, want %s", err, ErrCodeSignatureInvalid)
			}
			if got := readPlist(t, target); got != "v1" {
				t.Fatalf("Info.plist = %q after a refused install, want v1", got)
			}
		})
	}
	target := filepath.Join(t.TempDir(), "DemoApp.app")
	writeExistingAppBundle(t, target, "v1")
	if err := InstallBundle(archive, target, WithMinisignPublicKey(kp.tauriBase64PubKey()), WithMinisignSignature(signedWith(kp, data, ""))); err != nil {
		t.Fatalf("InstallBundle(verified) = %v", err)
	}
	if got := readPlist(t, target); got != "v2" {
		t.Fatalf("Info.plist = %q, want v2", got)
	}
}

// The signed version is checked on the direct install path as Plugin.Download
// checks it (#52): it must match the announced version, may be required, and must be
// newer than the running version unless downgrades are allowed. Before, a direct
// caller holding an older validly signed artifact could install it.
func TestInstallVersionCheckOnDirectInstall(t *testing.T) {
	kp := generateTestMinisignKeypair(t, [8]byte{8, 8, 8, 8, 8, 8, 8, 8})
	archive, data := appArchive(t, "v-installed")
	install := func(sigVersion string, check InstallVersionCheck) error {
		target := filepath.Join(t.TempDir(), "DemoApp.app")
		writeExistingAppBundle(t, target, "v1")
		return InstallBundle(archive, target, WithMinisignPublicKey(kp.tauriBase64PubKey()), WithMinisignSignature(signedWith(kp, data, sigVersion)), WithVersionCheck(check))
	}
	refused := []struct {
		name, sigVersion, code string
		check                  InstallVersionCheck
	}{
		{"downgrade", "1.0.0", ErrCodeVersionRejected, InstallVersionCheck{Current: "2.0.0"}},
		{"same version", "2.0.0", ErrCodeVersionRejected, InstallVersionCheck{Current: "2.0.0", AllowDowngrades: true}},
		{"announced differs from signed", "1.0.0", ErrCodeSignatureInvalid, InstallVersionCheck{Announced: "3.0.0"}},
		{"version required but not signed", "", ErrCodeSignatureInvalid, InstallVersionCheck{RequireSignedVersion: true}},
		{"no version to compare", "", ErrCodeVersionRejected, InstallVersionCheck{Current: "2.0.0"}},
	}
	for _, c := range refused {
		if err := install(c.sigVersion, c.check); err == nil || !strings.Contains(err.Error(), c.code) {
			t.Errorf("%s: InstallBundle = %v, want %s", c.name, err, c.code)
		}
	}
	accepted := []struct {
		name, sigVersion string
		check            InstallVersionCheck
	}{
		{"upgrade", "3.0.0", InstallVersionCheck{Current: "2.0.0", Announced: "3.0.0", RequireSignedVersion: true}},
		{"allowed downgrade", "1.0.0", InstallVersionCheck{Current: "2.0.0", AllowDowngrades: true}},
		{"announced version only", "", InstallVersionCheck{Current: "2.0.0", Announced: "2.1.0"}},
	}
	for _, c := range accepted {
		if err := install(c.sigVersion, c.check); err != nil {
			t.Errorf("%s: InstallBundle = %v, want success", c.name, err)
		}
	}
}

// NewBundleInstaller gets the plugin's public key and version rules from Install, so
// the bytes installed are verified at install time with the plugin's key. Before, it
// passed only the signature, and an artifact replaced on disk after Download was
// installed unverified.
func TestNewBundleInstallerVerifiesWithThePluginKey(t *testing.T) {
	kp := generateTestMinisignKeypair(t, [8]byte{6, 6, 6, 6, 6, 6, 6, 6})
	_, data := appArchive(t, "v2.1.0")
	sig := signedWith(kp, data, "2.1.0")
	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/latest.json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Manifest{Version: "2.1.0", Platforms: map[string]PlatformArtifact{
			"darwin-aarch64": {URL: srvURL + "/app.tar.gz", Signature: sig},
		}})
	})
	mux.HandleFunc("/app.tar.gz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	target := filepath.Join(t.TempDir(), "DemoApp.app")
	writeExistingAppBundle(t, target, "v1")
	p := New(
		WithConfig(Config{CurrentVersion: "1.0.0", Target: "darwin-aarch64", PublicKey: kp.tauriBase64PubKey(), Endpoints: []string{srv.URL + "/latest.json"}, DownloadDir: t.TempDir()}),
		WithInstaller(NewBundleInstaller(target, false)),
	)
	defer p.CloseAll()
	info, err := p.Check(context.Background(), CheckOptions{})
	if err != nil || info == nil {
		t.Fatalf("Check() = (%v, %v)", info, err)
	}
	artifact, err := p.Download(context.Background(), info.RID, nil, nil)
	if err != nil {
		t.Fatalf("Download() = %v", err)
	}
	// Replace the verified download before Install reads it.
	evil, _ := appArchive(t, "evil")
	evilData, _ := os.ReadFile(evil)
	if err := os.WriteFile(artifact, evilData, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.Install(context.Background(), info.RID); err == nil || !strings.Contains(err.Error(), ErrCodeSignatureInvalid) {
		t.Fatalf("Install(replaced artifact) = %v, want %s", err, ErrCodeSignatureInvalid)
	}
	if got := readPlist(t, target); got != "v1" {
		t.Fatalf("Info.plist = %q, want the untouched v1", got)
	}
	// The genuine download installs.
	if err := os.WriteFile(artifact, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.Install(context.Background(), info.RID); err != nil {
		t.Fatalf("Install(verified artifact) = %v", err)
	}
	if got := readPlist(t, target); got != "v2.1.0" {
		t.Fatalf("Info.plist = %q, want v2.1.0", got)
	}
}

// The install-time comparator sees the same UpdateInfo as at check time (only Version
// is the signed one). Before, it got only Version and Signature, so a comparator that
// reads other manifest fields refused at install what it accepted at check.
func TestInstallTimeComparatorGetsFullUpdateInfo(t *testing.T) {
	kp := generateTestMinisignKeypair(t, [8]byte{4, 4, 4, 4, 4, 4, 4, 4})
	_, data := appArchive(t, "v2.1.0")
	sig := signedWith(kp, data, "2.1.0")
	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/latest.json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Manifest{Version: "2.1.0", Notes: "stable", Platforms: map[string]PlatformArtifact{
			"darwin-aarch64": {URL: srvURL + "/app.tar.gz", Signature: sig},
		}})
	})
	mux.HandleFunc("/app.tar.gz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	var seen []string
	onlyStable := func(current string, u UpdateInfo) bool {
		seen = append(seen, u.Version+"/"+u.Body+"/"+u.DownloadURL)
		return u.Body == "stable" && CompareVersions(u.Version, current) > 0
	}
	target := filepath.Join(t.TempDir(), "DemoApp.app")
	writeExistingAppBundle(t, target, "v1")
	p := New(
		WithConfig(Config{CurrentVersion: "1.0.0", Target: "darwin-aarch64", PublicKey: kp.tauriBase64PubKey(), Endpoints: []string{srv.URL + "/latest.json"}, DownloadDir: t.TempDir()}),
		WithVersionComparator(onlyStable),
		WithInstaller(NewBundleInstaller(target, false)),
	)
	defer p.CloseAll()
	info, err := p.Check(context.Background(), CheckOptions{})
	if err != nil || info == nil {
		t.Fatalf("Check() = (%v, %v)", info, err)
	}
	if err := p.DownloadAndInstall(context.Background(), info.RID, nil, nil); err != nil {
		t.Fatalf("DownloadAndInstall = %v (comparator saw %q)", err, seen)
	}
	if got := readPlist(t, target); got != "v2.1.0" {
		t.Fatalf("Info.plist = %q, want v2.1.0", got)
	}
}

func TestCloseDuringDownloadRemovesStagingFile(t *testing.T) {
	data := []byte("signed update")
	kp := generateTestMinisignKeypair(t, [8]byte{1})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(data)
	}))
	defer srv.Close()
	for _, name := range []string{"close", "reuse RID"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := New(WithCurrentVersion("1.0.0"), WithPublicKey(kp.tauriBase64PubKey()), WithDownloadDir(dir))
			defer p.CloseAll()
			rid := p.AddPending(UpdateInfo{Version: "2.0.0", DownloadURL: srv.URL, Signature: signedWith(kp, data, "2.0.0")})
			path, err := p.Download(context.Background(), rid, nil, func(ev DownloadEvent) {
				if ev.Event == "Started" {
					_ = p.Close(rid)
					if name == "reuse RID" {
						p.AddPending(UpdateInfo{RID: rid, Version: "3.0.0"})
					}
				}
			})
			if err == nil || !strings.Contains(err.Error(), "ERR_NOT_FOUND") || path != "" {
				t.Errorf("download of closed resource = %q, %v", path, err)
			}
			if got := p.ArtifactPath(rid); got != "" {
				t.Errorf("replacement inherited %q", got)
			}
			files, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 0 {
				t.Errorf("orphaned update: %v", files)
			}
		})
	}
}

package main

import (
	"bytes"
	"crypto/sha512"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestPacmanTargets(t *testing.T) {
	cfg := installerTestConfig()
	cfg.Bundle.Targets = core.BundleTargets{"all"}
	for _, tc := range []struct{ version, flag, want string }{
		{"2.12.7", "", "deb,rpm,appimage"},
		{"2.13.0", "", "deb,rpm,appimage,pacman"},
		{"2.13.1", "deb", "deb"},
		{"", "pacman", "pacman"},
	} {
		cfg.Build.TauriCLIVersion = tc.version
		got, err := resolveInstallerTargets(cfg, tc.flag, false, "linux")
		if err != nil || strings.Join(got, ",") != tc.want {
			t.Errorf("%s %s: got %v (%v)", tc.version, tc.flag, got, err)
		}
	}
	if _, err := resolveInstallerTargets(cfg, "pacman", false, "windows"); err == nil {
		t.Fatal("accepted pacman on Windows")
	}
}

func TestPacmanPackage(t *testing.T) {
	dir, app := newInstallerFixture(t, "demo-app", "libx.so")
	cfg := installerTestConfig()
	cfg.Version = "2.1.0-beta.2"
	cfg.Bundle.ShortDescription = "  A reader's tool  "
	cfg.Bundle.License = "MIT"
	cfg.Bundle.LicenseFile = "license.txt"
	cfg.Build.CargoAuthors = []string{"A", "B"}
	cfg.Build.CargoTrayIcon = true
	t.Setenv("TAURI_LINUX_AYATANA_APPINDICATOR", "1")
	release := "2.1"
	epoch := uint32(0)
	pc := &core.PacmanConfig{
		Pkgrel: &release, Epoch: &epoch,
		Files:   map[string]string{"/etc/demo/config": "config.txt"},
		Install: "setup.install", Changelog: "history",
		Depends: []string{"zlib"}, Optdepends: []string{"fonts: optional"},
		Provides: []string{"demo-app"}, Conflicts: []string{"previous"}, Replaces: []string{"old"},
		Source: []string{"https://example.org/${_pkgver}/$CARCH/$pkgname-$pkgver-$pkgrel.tar.gz", "notes"},
	}
	cfg.Bundle.Linux.Pacman = pc
	for _, name := range []string{"license.txt", "config.txt", "setup.install", "history"} {
		writeTestFile(t, filepath.Join(dir, name), name)
	}
	cfg.Bundle.CreateUpdaterArtifacts = core.UpdaterArtifactsV1Compatible
	out := t.TempDir()
	t.Setenv("GOARCH", "amd64")
	files, rep, err := buildInstallers(dir, out, cfg, app, "linux", platformBuildOpts{installers: []string{"pacman"}}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 5 || rep != nil {
		t.Fatalf("outputs: %v, updater %v", files, rep)
	}
	want := []string{"Demo App_2.1.0-beta.2_x86_64.tar.gz", "PKGBUILD", ".SRCINFO", "demo-app-bin.install", "demo-app-bin.changelog"}
	outputs := make([][]byte, len(files))
	for i, f := range files {
		if f != filepath.Join(out, "pacman", want[i]) {
			t.Fatalf("unexpected path %s", f)
		}
		if outputs[i], err = os.ReadFile(f); err != nil {
			t.Fatal(err)
		}
	}
	archive := readTarGz(t, outputs[0])
	for name, content := range map[string]string{"data/usr/bin/demo-app": "__TAURI_BUNDLE_TYPE_VAR_PAC", "data/etc/demo/config": "config.txt", "data/usr/share/licenses/demo-app-bin/license.txt": "license.txt", "data/usr/share/applications/Demo App.desktop": "Comment=  A reader's tool  "} {
		if !bytes.Contains(archive[name].data, []byte(content)) {
			t.Errorf("%s: missing %q", name, content)
		}
	}
	digest := fmt.Sprintf("%x", sha512.Sum512(outputs[0]))
	for _, part := range []string{
		"# Maintainer: A, B\npkgname='demo-app-bin'\n_pkgver='2.1.0-beta.2'\npkgver='2.1.0_beta.2'\npkgrel='2.1'\nepoch=0\n",
		"pkgdesc='A reader'\\''s tool'\n",
		"depends=('zlib' 'libayatana-appindicator' 'webkit2gtk-4.1' 'gtk3')",
		"provides=('demo-app')\nconflicts=('previous' 'demo-app')\nreplaces=('old')\n",
		"sha512sums_x86_64=('" + digest + "' 'SKIP')",
		"cp -a \"$srcdir/data/.\" \"$pkgdir/\"",
	} {
		if !strings.Contains(string(outputs[1]), part) {
			t.Errorf("missing %q in %s", part, outputs[1])
		}
	}
	info := string(outputs[2])
	if !strings.Contains(info, "source_x86_64 = "+want[0]+"::https://example.org/2.1.0-beta.2/x86_64/demo-app-bin-2.1.0_beta.2-2.1.tar.gz\n") || !strings.Contains(info, "sha512sums_x86_64 = "+digest+"\n") {
		t.Errorf(".SRCINFO: %s", info)
	}
	if string(outputs[3]) != "setup.install" || string(outputs[4]) != "history" {
		t.Fatal("helper file changed")
	}
	if len(pc.Conflicts) != 1 || !strings.HasPrefix(pc.Source[0], "https:") {
		t.Fatal("changed source config")
	}
}

func TestPacmanNamesAndSources(t *testing.T) {
	cfg := installerTestConfig()
	pc := &core.PacmanConfig{}
	cfg.Bundle.Linux.Pacman = pc
	for _, name := range []string{"", "-bin", ".app", "Notes", "app/name", "x y"} {
		pc.Pkgname = &name
		if _, err := pacmanMetadata(cfg, "amd64"); err == nil {
			t.Errorf("accepted name %q", name)
		}
	}
	pc.Pkgname = nil
	for _, rel := range []string{"", "0", "01", "1.", "1.0.1", "release"} {
		pc.Pkgrel = &rel
		if _, err := pacmanMetadata(cfg, "amd64"); err == nil {
			t.Errorf("accepted release %q", rel)
		}
	}
	pc.Pkgrel = nil
	pc.Source = []string{"app.tar.gz::https://example.org/$CARCH/app"}
	p, err := pacmanMetadata(cfg, "arm64")
	if err != nil || !slices.Equal(p.sources, pc.Source) || p.expand(p.sources[0]) != "app.tar.gz::https://example.org/aarch64/app" {
		t.Fatalf("source: %+v, %v", p, err)
	}
	pc.Files = map[string]string{"../outside": "x"}
	if _, err := pacmanMetadata(cfg, "arm64"); err == nil {
		t.Error("accepted a path outside the install tree")
	}
}

package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestDebConfiguredFilesAndScripts(t *testing.T) {
	dir, app := newInstallerFixture(t, "demo-app", "libx.so")
	cfg := installerTestConfig()
	cfg.Build.CargoPackageName = "viewer"
	deb := cfg.Bundle.Linux.Deb
	*deb = core.DebConfig{
		Depends: []string{"extra", "libgtk-3-0"}, Recommends: []string{"fonts"},
		Provides: []string{"viewer"}, Conflicts: []string{"old", "older"}, Replaces: []string{"old"},
		Files:     map[string]string{"/usr/share/metainfo/org.example.xml": "metadata", "usr/bin/extra": "extra", "/opt/help": "docs"},
		Changelog: "changes", PreInstallScript: "before", PostInstallScript: "after", PreRemoveScript: "remove", PostRemoveScript: "gone",
	}
	writeTestFile(t, filepath.Join(dir, "metadata"), "<app/>")
	writeTestFile(t, filepath.Join(dir, "extra"), "extra")
	if err := os.Chmod(filepath.Join(dir, "extra"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "docs", "ko", "readme"), "사용법")
	if err := os.Mkdir(filepath.Join(dir, "docs", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "changes"), "release notes\n")
	phases := map[string]string{"preinst": "before", "postinst": "after", "prerm": "remove", "postrm": "gone"}
	for _, src := range phases {
		writeTestFile(t, filepath.Join(dir, src), "#!/bin/sh\n# "+src+"\nexit 1\n")
	}
	debPath, err := buildDeb(dir, t.TempDir(), cfg, app, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(debPath)
	if err != nil {
		t.Fatal(err)
	}
	members := readAr(t, raw)
	control := readTarGz(t, members[1].data)
	data := readTarGz(t, members[2].data)
	ctl := string(control["./control"].data)
	if !strings.Contains(ctl, "Depends: extra, libgtk-3-0, libwebkit2gtk-4.1-0, libgtk-3-0\nRecommends: fonts\nProvides: viewer\nConflicts: old, older\nReplaces: old\n") {
		t.Errorf("control: %s", ctl)
	}
	for phase, src := range phases {
		e := control["./"+phase]
		if e.hdr == nil || e.hdr.Mode != 0o755 || string(e.data) != "#!/bin/sh\n# "+src+"\nexit 1\n" {
			t.Errorf("script %s: %+v", phase, e)
		}
	}
	for name, want := range map[string]string{"usr/share/metainfo/org.example.xml": "<app/>", "usr/bin/extra": "extra", "opt/help/ko/readme": "사용법"} {
		e := data["./"+name]
		if string(e.data) != want || !strings.Contains(string(control["./md5sums"].data), "  "+name+"\n") {
			t.Errorf("file %s: %+v", name, e)
		}
	}
	if runtime.GOOS != "windows" {
		if h := data["./usr/bin/extra"].hdr; h == nil || h.Mode != 0o755 {
			t.Error("lost executable bit")
		}
	}
	if _, ok := data["./opt/help/empty/"]; !ok {
		t.Error("missing empty directory")
	}
	gz, err := gzip.NewReader(bytes.NewReader(data["./usr/share/doc/Demo App/changelog.gz"].data))
	if err != nil {
		t.Fatal(err)
	}
	notes, err := io.ReadAll(gz)
	if err != nil || string(notes) != "release notes\n" {
		t.Fatalf("changelog %q: %v", notes, err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	appImage, err := debInstallTree(dir, cfg, app, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range appImage {
		if f.rel == "usr/bin/extra" {
			t.Error("deb.files leaked into AppImage")
		}
		found = found || f.rel == "usr/share/doc/Demo App/changelog.gz"
	}
	if !found {
		t.Error("missing shared changelog")
	}
}

func TestDebRejectsBadPackageEntries(t *testing.T) {
	dir, app := newInstallerFixture(t, "demo-app", "libx.so")
	cfg := installerTestConfig()
	deb := cfg.Bundle.Linux.Deb
	for _, key := range []string{"/", "..", "../usr/file", "/opt/../../file", "invalid\nkey"} {
		deb.Files = map[string]string{key: "extra"}
		if err := validateInstallerConfig(cfg, []string{core.BundleTargetDeb}); err == nil {
			t.Errorf("accepted path %q", key)
		}
	}
	writeTestFile(t, filepath.Join(dir, "extra"), "extra")
	for _, files := range []map[string]string{
		{"usr/bin/demo-app": "extra"}, {"usr/bin": "extra"}, {"usr/bin/demo-app/sub": "extra"},
		{"/opt/readme": "extra", "opt/readme": "extra"}, {"opt/file": "missing"}, {"opt/file": ""},
	} {
		deb.Files = files
		if _, err := buildDeb(dir, t.TempDir(), cfg, app, "amd64"); err == nil {
			t.Errorf("accepted %v", files)
		}
	}
	*deb = core.DebConfig{PreInstallScript: "absent"}
	if _, err := buildDeb(dir, t.TempDir(), cfg, app, "amd64"); err == nil || !strings.Contains(err.Error(), "preInstallScript") {
		t.Errorf("missing script: %v", err)
	}
	for _, key := range []*[]string{&deb.Replaces, &deb.Provides, &deb.Conflicts} {
		*key = []string{"foo\nField: bar"}
		if err := validateInstallerConfig(cfg, []string{core.BundleTargetDeb}); err == nil {
			t.Error("accepted multiline field")
		}
		*key = nil
	}
}

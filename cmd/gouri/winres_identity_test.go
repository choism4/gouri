package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestBuildWindowsResourcesAndVersionInfoStrings(t *testing.T) {
	dir := t.TempDir()
	png32 := writeTestPNG(t, filepath.Join(dir, "icons", "icon.png"), 32)

	cfg := core.Config{
		ProductName:    "Sample Desktop",
		MainBinaryName: "sample-bin.exe",
		Version:        "1.2.3",
		Identifier:     "com.example.sample",
		Bundle: core.BundleConfig{
			Icon:      []string{"icons/icon.png"},
			Copyright: "Copyright 2026 Example Corp",
			Publisher: "Example Corp",
		},
	}

	res, iconSrc, err := buildWindowsResources(dir, cfg)
	if err != nil {
		t.Fatalf("buildWindowsResources() error: %v", err)
	}
	if !strings.Contains(iconSrc, "icon.png") {
		t.Fatalf("iconSrc = %q, want icon.png", iconSrc)
	}

	byType := map[uint16]map[uint16][]byte{}
	for _, r := range res {
		if byType[r.typ] == nil {
			byType[r.typ] = map[uint16][]byte{}
		}
		byType[r.typ][r.id] = r.data
	}

	if !bytes.Equal(byType[rtIcon][1], png32) {
		t.Fatalf("RT_ICON[1] does not match source PNG")
	}
	group := byType[rtGroupIcon][winAppIconResourceID]
	if len(group) != 6+14 || binary.LittleEndian.Uint16(group[4:6]) != 1 {
		t.Fatalf("RT_GROUP_ICON(%d) len=%d, want 1 image entry", winAppIconResourceID, len(group))
	}
	ver := byType[rtVersion][winVersionID]
	for _, want := range []string{
		"ProductName", "Sample Desktop",
		"FileDescription", "Sample Desktop",
		"OriginalFilename", "sample-bin.exe",
		"InternalName", "sample-bin",
		"LegalCopyright", "Copyright 2026 Example Corp",
		"CompanyName", "Example Corp",
		"FileVersion", "1.2.3",
		"ProductVersion", "1.2.3",
	} {
		if !bytes.Contains(ver, utf16le(want)) {
			t.Errorf("RT_VERSION missing %q", want)
		}
	}
	if !bytes.Contains(byType[rtManifest][winManifestID], []byte("Microsoft.Windows.Common-Controls")) {
		t.Fatalf("RT_MANIFEST missing Common Controls v6")
	}

	// When mainBinaryName and copyright are unset, OriginalFilename/InternalName fall back
	// to sanitized productName and LegalCopyright is omitted.
	fallbackVer := buildVersionInfo(core.Config{
		ProductName: "Fallback App",
		Version:     "0.9.0",
		Identifier:  "com.example.fallback",
	})
	for _, want := range []string{"OriginalFilename", "Fallback-App.exe", "InternalName", "Fallback-App", "CompanyName", "example"} {
		if !bytes.Contains(fallbackVer, utf16le(want)) {
			t.Errorf("fallback RT_VERSION missing %q", want)
		}
	}
	if bytes.Contains(fallbackVer, utf16le("LegalCopyright")) {
		t.Errorf("fallback RT_VERSION should omit LegalCopyright when bundle.copyright is empty")
	}
}

func TestResolveMainBinaryName(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  core.Config
		want string
	}{
		{
			name: "unset falls back to productName",
			cfg:  core.Config{ProductName: "My Cool App"},
			want: "My-Cool-App",
		},
		{
			name: "Cargo target independent of display name",
			cfg:  core.Config{ProductName: "My Cool App", Build: core.BuildConfig{CargoBinaryName: "my_app"}},
			want: "my_app",
		},
		{
			name: "explicit name overrides Cargo",
			cfg:  core.Config{MainBinaryName: "custom", Build: core.BuildConfig{CargoBinaryName: "my_app"}},
			want: "custom",
		},
		{
			name: "explicit mainBinaryName used",
			cfg:  core.Config{ProductName: "My Cool App", MainBinaryName: "custom_bin"},
			want: "custom_bin",
		},
		{
			name: "trailing .exe stripped case-insensitively",
			cfg:  core.Config{ProductName: "My Cool App", MainBinaryName: "custom-app.EXE"},
			want: "custom-app",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveMainBinaryName(tc.cfg); got != tc.want {
				t.Fatalf("resolveMainBinaryName(%+v) = %q, want %q", tc.cfg, got, tc.want)
			}
		})
	}
}

func TestWindowsBuildRespectsMainBinaryNameAndDevEmbedsResources(t *testing.T) {
	tmpRoot := t.TempDir()
	projectDir := filepath.Join(tmpRoot, "win-identity")
	if err := os.MkdirAll(filepath.Join(projectDir, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(projectDir, "go.mod"), "module example.com/winidentity\n\ngo 1.25\n")
	writeTestFile(t, filepath.Join(projectDir, "main.go"), "package main\n\nfunc main() {}\n")
	writeTestFile(t, filepath.Join(projectDir, "dist", "index.html"), "<!doctype html><title>ok</title>\n")
	png32 := writeTestPNG(t, filepath.Join(projectDir, "icons", "icon.png"), 32)
	writeTestFile(t, filepath.Join(projectDir, "gouri.conf.json"), `{
  "productName": "Identity Sample",
  "mainBinaryName": "identity-custom",
  "version": "2.1.0",
  "identifier": "com.example.identity",
  "build": { "frontendDist": "./dist" },
  "bundle": {
    "icon": ["icons/icon.png"],
    "copyright": "Copyright 2026 Identity Sample"
  }
}
`)

	t.Setenv("GOOS", "windows")
	t.Setenv("GOARCH", "amd64")

	// 1. gouri build respects mainBinaryName and embeds all PE resources.
	outDir := filepath.Join(tmpRoot, "out")
	var stdout, stderr bytes.Buffer
	if err := dispatch([]string{"build", "--dir", projectDir, "--out", outDir, "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("GOOS=windows gouri build failed: %v\nstderr:\n%s", err, stderr.String())
	}
	var report BuildReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal build report: %v", err)
	}
	if filepath.Base(report.BinaryPath) != "identity-custom.exe" {
		t.Fatalf("BinaryPath = %q, want base identity-custom.exe", report.BinaryPath)
	}

	assertPEIdentity := func(t *testing.T, exePath string) {
		t.Helper()
		f, err := pe.Open(exePath)
		if err != nil {
			t.Fatalf("pe.Open(%q): %v", exePath, err)
		}
		defer f.Close()

		res := peResources(t, f)
		if !bytes.Equal(res[rtIcon][1], png32) {
			t.Errorf("%s: RT_ICON[1] mismatch", exePath)
		}
		group := res[rtGroupIcon][winAppIconResourceID]
		if len(group) != 6+14 || binary.LittleEndian.Uint16(group[4:6]) != 1 {
			t.Errorf("%s: RT_GROUP_ICON(%d) invalid: len=%d", exePath, winAppIconResourceID, len(group))
		}
		ver := res[rtVersion][winVersionID]
		for _, want := range []string{
			"ProductName", "Identity Sample",
			"FileDescription", "Identity Sample",
			"OriginalFilename", "identity-custom.exe",
			"InternalName", "identity-custom",
			"LegalCopyright", "Copyright 2026 Identity Sample",
		} {
			if !bytes.Contains(ver, utf16le(want)) {
				t.Errorf("%s: RT_VERSION missing %q", exePath, want)
			}
		}
		if !bytes.Contains(res[rtManifest][winManifestID], []byte("Microsoft.Windows.Common-Controls")) {
			t.Errorf("%s: RT_MANIFEST missing Common Controls v6", exePath)
		}
	}

	assertPEIdentity(t, report.BinaryPath)

	// 2. gouri dev builds on Windows also embed icon, VERSIONINFO, and manifest via withWindowsResources.
	devExe := filepath.Join(tmpRoot, "dev-out", "gouri-dev-app.exe")
	if err := os.MkdirAll(filepath.Dir(devExe), 0o755); err != nil {
		t.Fatal(err)
	}
	proj := devProject{dir: projectDir, requireDist: true}
	if _, err := proj.build(devExe, io.Discard); err != nil {
		t.Fatalf("GOOS=windows devProject.build() failed: %v", err)
	}
	assertPEIdentity(t, devExe)
	if _, err := os.Stat(filepath.Join(projectDir, winSysoName("amd64"))); !os.IsNotExist(err) {
		t.Fatalf("dev build left behind generated .syso (stat err=%v)", err)
	}
}

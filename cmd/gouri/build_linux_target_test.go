package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestLinuxBuildHelpers(t *testing.T) {
	if !isLinuxSharedLib("libfoo.so") || !isLinuxSharedLib("libfoo.so.1.2") {
		t.Fatal("expected .so and .so.1.2 to match isLinuxSharedLib")
	}
	if isLinuxSharedLib("libfoo.dylib") || isLinuxSharedLib("app.exe") {
		t.Fatal("expected non-Linux libs not to match isLinuxSharedLib")
	}

	cfg := core.Config{
		ProductName: "Demo App",
		Identifier:  "com.example.demo",
		Version:     "0.2.0",
	}
	desktop := renderLinuxDesktopEntry(cfg, "/opt/demo/Demo-App", "/opt/demo/icons/Demo-App.png")
	for _, want := range []string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=Demo App",
		"Version=1.5", // Desktop Entry spec version, not the app version
		"Exec=/opt/demo/Demo-App",
		"StartupWMClass=Demo-App",
		"Icon=/opt/demo/icons/Demo-App.png",
	} {
		if !strings.Contains(desktop, want) {
			t.Errorf("desktop entry missing %q:\n%s", want, desktop)
		}
	}

	tmpDir := t.TempDir()
	iconPath := filepath.Join(tmpDir, "icons", "icon.png")
	if err := os.MkdirAll(filepath.Dir(iconPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(iconPath, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := findLinuxIconSource(tmpDir, nil); got != iconPath {
		t.Fatalf("findLinuxIconSource = %q, want %q", got, iconPath)
	}
}

func TestBuildCrossCompileLinuxELFAndDesktopEntry(t *testing.T) {
	repoRoot := repoRootDir(t)
	smokeDir := filepath.Join(repoRoot, "examples", "smoke-app")

	tmpRoot := t.TempDir()
	projectDir := filepath.Join(tmpRoot, "linux-smoke")
	copyDirTree(t, smokeDir, projectDir)

	goMod := renderInitGoMod("linux-smoke", repoRoot)
	if err := os.WriteFile(filepath.Join(projectDir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if sumBytes, err := os.ReadFile(filepath.Join(repoRoot, "go.sum")); err == nil {
		if err := os.WriteFile(filepath.Join(projectDir, "go.sum"), sumBytes, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	libDir := filepath.Join(projectDir, "lib")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeSO := []byte("\x7fELF-synthetic-lib")
	if err := os.WriteFile(filepath.Join(libDir, "libdemo.so.1"), fakeSO, 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(tmpRoot, "out")
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")

	var stdout, stderr bytes.Buffer
	if err := dispatch([]string{
		"build",
		"--dir", projectDir,
		"--out", outDir,
		"--json",
	}, &stdout, &stderr); err != nil {
		t.Fatalf("GOOS=linux gouri build failed: %v\nstderr:\n%s", err, stderr.String())
	}

	var report BuildReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal build report: %v\nraw:\n%s", err, stdout.String())
	}
	if report.BinaryBytes <= 0 {
		t.Fatalf("expected positive BinaryBytes, got %d", report.BinaryBytes)
	}
	if !strings.HasSuffix(report.PlistPath, ".desktop") {
		t.Fatalf("expected .desktop path in PlistPath, got %q", report.PlistPath)
	}

	// Verify the built output is a genuine Linux ELF binary (starts with 0x7F "ELF").
	binBytes, err := os.ReadFile(report.BinaryPath)
	if err != nil {
		t.Fatalf("read built Linux ELF: %v", err)
	}
	if len(binBytes) < 4 || binBytes[0] != 0x7f || binBytes[1] != 'E' || binBytes[2] != 'L' || binBytes[3] != 'F' {
		t.Fatalf("built Linux binary %q does not start with ELF magic header", report.BinaryPath)
	}

	// Verify lib/libdemo.so.1 was bundled into <bundle>/lib/.
	bundledSO := filepath.Join(report.BundlePath, "lib", "libdemo.so.1")
	gotSO, err := os.ReadFile(bundledSO)
	if err != nil {
		t.Fatalf("expected bundled libdemo.so.1 in bundle/lib: %v", err)
	}
	if !bytes.Equal(gotSO, fakeSO) {
		t.Fatalf("bundled shared library mismatch")
	}
}

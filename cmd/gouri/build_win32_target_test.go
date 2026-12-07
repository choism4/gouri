package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildCrossCompileWindowsExeAndDLLBundling(t *testing.T) {
	repoRoot := repoRootDir(t)
	smokeDir := filepath.Join(repoRoot, "examples", "smoke-app")

	// Copy examples/smoke-app into a temp project with a fake WebView2Loader.dll in lib/.
	tmpRoot := t.TempDir()
	projectDir := filepath.Join(tmpRoot, "win-smoke")
	copyDirTree(t, smokeDir, projectDir)

	goMod := "module win-smoke\n\ngo 1.25.0\n\nrequire github.com/choism4/gouri v0.1.0\n\nreplace github.com/choism4/gouri => " + repoRoot + "\n"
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
	fakeDLL := []byte("MZ-synthetic-loader-dll")
	if err := os.WriteFile(filepath.Join(libDir, "WebView2Loader.dll"), fakeDLL, 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(tmpRoot, "out")
	t.Setenv("GOOS", "windows")
	t.Setenv("GOARCH", "amd64")

	var stdout, stderr bytes.Buffer
	if err := dispatch([]string{
		"build",
		"--dir", projectDir,
		"--out", outDir,
		"--json",
	}, &stdout, &stderr); err != nil {
		t.Fatalf("GOOS=windows gouri build failed: %v\nstderr:\n%s", err, stderr.String())
	}

	var report BuildReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal build report: %v\nraw:\n%s", err, stdout.String())
	}
	if !strings.HasSuffix(report.BinaryPath, ".exe") {
		t.Fatalf("expected Windows BinaryPath ending in .exe, got %q", report.BinaryPath)
	}
	if report.PlistPath != "" {
		t.Fatalf("expected empty PlistPath for Windows target, got %q", report.PlistPath)
	}
	if report.BinaryBytes <= 0 {
		t.Fatalf("expected positive BinaryBytes, got %d", report.BinaryBytes)
	}

	// Verify the built output is a genuine Windows PE binary (starts with "MZ").
	binBytes, err := os.ReadFile(report.BinaryPath)
	if err != nil {
		t.Fatalf("read built Windows exe: %v", err)
	}
	if len(binBytes) < 2 || binBytes[0] != 'M' || binBytes[1] != 'Z' {
		t.Fatalf("built Windows binary %q does not start with PE MZ header", report.BinaryPath)
	}

	// Verify lib/WebView2Loader.dll was bundled alongside the .exe.
	bundledDLL := filepath.Join(outDir, "WebView2Loader.dll")
	gotDLL, err := os.ReadFile(bundledDLL)
	if err != nil {
		t.Fatalf("expected bundled WebView2Loader.dll next to exe: %v", err)
	}
	if !bytes.Equal(gotDLL, fakeDLL) {
		t.Fatalf("bundled DLL mismatch")
	}
}

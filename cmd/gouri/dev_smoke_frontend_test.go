package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func writeSmokeTestProject(t *testing.T, conf string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gouri.conf.json"), []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/smoketest\n\ngo 1.25.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDevSmokeRunsBeforeBuildWhenFrontendDistMissing(t *testing.T) {
	dir := t.TempDir()
	appDir := filepath.Join(dir, "gouri-backend")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "dist")); !os.IsNotExist(err) {
		t.Fatal("dist must start absent")
	}
	conf := `{
  "productName": "Smoke",
  "version": "0.1.0",
  "identifier": "com.example.smoke",
  "build": {
    "frontendDist": "../dist",
    "beforeBuildCommand": "node -e \"require('fs').mkdirSync('../dist',{recursive:true});require('fs').writeFileSync('../dist/index.html','ok')\""
  }
}`
	if err := os.WriteFile(filepath.Join(appDir, "gouri.conf.json"), []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	sess, err := startDevFrontend(context.Background(), devProject{dir: appDir}, "", true, false, &stdout, &stderr)
	if err != nil {
		t.Fatalf("startDevFrontend failed: %v\nstderr:\n%s", err, stderr.String())
	}
	defer sess.stop()
	if !strings.Contains(stderr.String(), "running beforeBuildCommand") {
		t.Fatalf("expected stderr to announce beforeBuildCommand, got %q", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "dist", "index.html")); err != nil {
		t.Fatalf("expected beforeBuildCommand to create dist/index.html: %v", err)
	}
}

func TestDevSmokeSkipsBeforeBuildWhenFrontendDistExists(t *testing.T) {
	appDir := writeSmokeTestProject(t, `{
  "productName": "Smoke",
  "version": "0.1.0",
  "identifier": "com.example.smoke",
  "build": {
    "frontendDist": "./dist",
    "beforeBuildCommand": "node -e \"process.exit(99)\""
  }
}`)
	if err := os.MkdirAll(filepath.Join(appDir, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	sess, err := startDevFrontend(context.Background(), devProject{dir: appDir}, "", true, false, &stdout, &stderr)
	if err != nil {
		t.Fatalf("beforeBuildCommand must not run when dist exists: %v\nstderr:\n%s", err, stderr.String())
	}
	defer sess.stop()
	if strings.Contains(stderr.String(), "running beforeBuildCommand") {
		t.Fatalf("unexpected beforeBuildCommand message: %q", stderr.String())
	}
}

func TestDevSmokeMissingDistWithoutBeforeBuildNamesNextSteps(t *testing.T) {
	appDir := writeSmokeTestProject(t, `{
  "productName": "Smoke",
  "version": "0.1.0",
  "identifier": "com.example.smoke",
  "build": {
    "frontendDist": "./dist"
  }
}`)
	var stdout, stderr bytes.Buffer
	sess, err := startDevFrontend(context.Background(), devProject{dir: appDir}, "", true, false, &stdout, &stderr)
	if err != nil {
		t.Fatalf("startDevFrontend should defer missing dist check: %v", err)
	}
	defer sess.stop()
	_, err = (devProject{dir: appDir, requireDist: true}).stageFrontend(mustParseConfig(t, appDir))
	if err == nil {
		t.Fatal("expected missing frontendDist error")
	}
	for _, want := range []string{"unable to find your web assets", "beforeBuildCommand", "--dev-url"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err.Error(), want)
		}
	}
}

func TestDevSmokeMissingDistAfterNoOpBeforeBuildNamesNextSteps(t *testing.T) {
	appDir := writeSmokeTestProject(t, `{
  "productName": "Smoke",
  "version": "0.1.0",
  "identifier": "com.example.smoke",
  "build": {
    "frontendDist": "./dist",
    "beforeBuildCommand": "node -e \"\""
  }
}`)
	var stdout, stderr bytes.Buffer
	sess, err := startDevFrontend(context.Background(), devProject{dir: appDir}, "", true, false, &stdout, &stderr)
	if err != nil {
		t.Fatalf("startDevFrontend failed: %v", err)
	}
	defer sess.stop()
	_, err = (devProject{dir: appDir, requireDist: true}).stageFrontend(mustParseConfig(t, appDir))
	if err == nil || !strings.Contains(err.Error(), "unable to find your web assets") || !strings.Contains(err.Error(), "--dev-url") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func mustParseConfig(t *testing.T, appDir string) core.Config {
	t.Helper()
	project, err := loadBuildProject(appDir, resolveTargetOS(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer project.close()
	return project.cfg
}

func TestShouldDisableATBridge(t *testing.T) {
	empty := func(string) (string, bool) { return "", false }
	if shouldDisableATBridge("darwin", empty, func() bool { return false }) {
		t.Fatal("must not set NO_AT_BRIDGE on macOS")
	}
	if shouldDisableATBridge("windows", empty, func() bool { return false }) {
		t.Fatal("must not set NO_AT_BRIDGE on Windows")
	}
	if !shouldDisableATBridge("linux", empty, func() bool { return false }) {
		t.Fatal("expected NO_AT_BRIDGE=1 on Linux with no accessibility bus")
	}
	if shouldDisableATBridge("linux", empty, func() bool { return true }) {
		t.Fatal("must keep accessibility on Linux when bus exists")
	}
	userZero := func(k string) (string, bool) {
		if k == "NO_AT_BRIDGE" {
			return "0", true
		}
		return "", false
	}
	if shouldDisableATBridge("linux", userZero, func() bool { return false }) {
		t.Fatal("must respect user NO_AT_BRIDGE=0")
	}
	spiSet := func(k string) (string, bool) {
		if k == "AT_SPI_BUS_ADDRESS" {
			return "unix:path=/tmp/at-spi", true
		}
		return "", false
	}
	if shouldDisableATBridge("linux", spiSet, func() bool { return false }) {
		t.Fatal("must respect AT_SPI_BUS_ADDRESS")
	}
}

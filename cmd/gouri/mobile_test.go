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

const mobileTestConfig = `{
  "$schema": "https://gouri.dev/schema/v1.json",
  "productName": "Demo App",
  "version": "1.2.3",
  "identifier": "io.example.demo-app",
  "build": {
    "frontendDist": "./dist"
  },
  "app": {
    "windows": [
      {
        "label": "main",
        "title": "Demo App",
        "width": 800,
        "height": 600,
        "resizable": true
      }
    ],
    "security": {
      "csp": "default-src 'self'"
    }
  }
}
`

func writeMobileTestProject(t *testing.T, config string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, core.ConfigFileName), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestMobileInitBothScaffoldsAndMergesConfig(t *testing.T) {
	dir := writeMobileTestProject(t, mobileTestConfig)

	var out, errOut bytes.Buffer
	if err := dispatch([]string{"mobile", "init", "both", "--dir", dir, "--json"}, &out, &errOut); err != nil {
		t.Fatalf("gouri mobile init both failed: %v\nstderr:\n%s", err, errOut.String())
	}
	var report MobileInitReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal mobile init report: %v\nraw:\n%s", err, out.String())
	}
	if strings.Join(report.Platforms, ",") != "ios,android" {
		t.Fatalf("platforms = %v, want [ios android]", report.Platforms)
	}
	if !report.ConfigUpdated {
		t.Fatal("expected ConfigUpdated == true")
	}

	wantFiles := []string{
		filepath.Join("mobile", "ios", "README.md"),
		filepath.Join("mobile", "ios", "Info.plist"),
		filepath.Join("mobile", "ios", "Sources", "AppDelegate.swift"),
		filepath.Join("mobile", "android", "README.md"),
		filepath.Join("mobile", "android", "app", "build.gradle.kts"),
		filepath.Join("mobile", "android", "app", "src", "main", "AndroidManifest.xml"),
		filepath.Join("mobile", "android", "app", "src", "main", "java", "io", "example", "demo_app", "MainActivity.kt"),
	}
	if len(report.FilesWritten) != len(wantFiles) {
		t.Fatalf("filesWritten = %v, want %d files", report.FilesWritten, len(wantFiles))
	}
	for _, rel := range wantFiles {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Fatalf("expected scaffolded file %s: %v", rel, err)
		}
	}

	plist, err := os.ReadFile(filepath.Join(dir, "mobile", "ios", "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Demo App", "io.example.demo-app", "1.2.3"} {
		if !strings.Contains(string(plist), want) {
			t.Errorf("Info.plist missing %q:\n%s", want, plist)
		}
	}
	activity, err := os.ReadFile(filepath.Join(dir, "mobile", "android", "app", "src", "main", "java", "io", "example", "demo_app", "MainActivity.kt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(activity), "package io.example.demo_app") {
		t.Errorf("MainActivity.kt has wrong package:\n%s", activity)
	}

	merged, err := os.ReadFile(filepath.Join(dir, core.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	// Existing formatting/order survives: the original document is a prefix
	// apart from the inserted mobile section before the closing brace.
	if !strings.Contains(string(merged), `"productName": "Demo App"`) ||
		strings.Index(string(merged), `"app"`) > strings.Index(string(merged), `"mobile"`) {
		t.Errorf("merged config lost original layout:\n%s", merged)
	}
	cfg, err := core.ParseConfig(merged)
	if err != nil {
		t.Fatalf("merged config does not parse: %v\n%s", err, merged)
	}
	if cfg.Mobile == nil || cfg.Mobile.IOS == nil || cfg.Mobile.Android == nil {
		t.Fatalf("merged config missing mobile platforms: %+v", cfg.Mobile)
	}
	if cfg.Mobile.IOS.MinimumVersion != core.DefaultIOSMinimumVersion {
		t.Errorf("ios minimumVersion = %q, want %q", cfg.Mobile.IOS.MinimumVersion, core.DefaultIOSMinimumVersion)
	}
	if cfg.Mobile.Android.MinSDK != core.DefaultAndroidMinSDK || cfg.Mobile.Android.TargetSDK != core.DefaultAndroidTargetSDK {
		t.Errorf("android sdk = %d/%d, want %d/%d", cfg.Mobile.Android.MinSDK, cfg.Mobile.Android.TargetSDK, core.DefaultAndroidMinSDK, core.DefaultAndroidTargetSDK)
	}
}

func TestMobileInitSinglePlatformThenAddOther(t *testing.T) {
	dir := writeMobileTestProject(t, mobileTestConfig)

	var out, errOut bytes.Buffer
	if err := dispatch([]string{"mobile", "init", "ios", "--dir", dir}, &out, &errOut); err != nil {
		t.Fatalf("mobile init ios failed: %v\n%s", err, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "mobile", "android")); !os.IsNotExist(err) {
		t.Fatal("did not expect mobile/android after ios-only init")
	}

	// Adding the second platform merges into the existing mobile section
	// instead of aborting on it.
	out.Reset()
	errOut.Reset()
	if err := dispatch([]string{"mobile", "init", "android", "--dir", dir, "--json"}, &out, &errOut); err != nil {
		t.Fatalf("mobile init android after ios failed: %v\n%s", err, errOut.String())
	}
	merged, err := os.ReadFile(filepath.Join(dir, core.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(merged)
	if err != nil {
		t.Fatalf("merged config does not parse: %v\n%s", err, merged)
	}
	if cfg.Mobile == nil || cfg.Mobile.IOS == nil || cfg.Mobile.Android == nil {
		t.Fatalf("expected both platforms after second init: %+v\n%s", cfg.Mobile, merged)
	}
	if strings.Count(string(merged), `"mobile"`) != 1 {
		t.Errorf("expected exactly one mobile section:\n%s", merged)
	}
}

func TestMobileInitAbortsWhenAlreadyInitialized(t *testing.T) {
	dir := writeMobileTestProject(t, mobileTestConfig)
	var out, errOut bytes.Buffer
	if err := dispatch([]string{"mobile", "init", "--dir", dir}, &out, &errOut); err != nil {
		t.Fatalf("first mobile init (default both) failed: %v\n%s", err, errOut.String())
	}

	// Tamper with a scaffold file; a second init must abort and leave it alone.
	readme := filepath.Join(dir, "mobile", "ios", "README.md")
	if err := os.WriteFile(readme, []byte("user edits\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	configBefore, err := os.ReadFile(filepath.Join(dir, core.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errOut.Reset()
	err = dispatch([]string{"mobile", "init", "ios", "--dir", dir}, &out, &errOut)
	if err == nil {
		t.Fatal("expected second mobile init ios to abort")
	}
	if !strings.Contains(err.Error(), "nothing written") || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("abort error should explain nothing was written and mention --force, got: %v", err)
	}
	got, err := os.ReadFile(readme)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "user edits\n" {
		t.Fatalf("aborted init overwrote %s: %q", readme, got)
	}
	configAfter, err := os.ReadFile(filepath.Join(dir, core.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(configBefore, configAfter) {
		t.Fatal("aborted init modified gouri.conf.json")
	}

	// --force overwrites scaffold files but keeps existing config values.
	out.Reset()
	errOut.Reset()
	if err := dispatch([]string{"mobile", "init", "ios", "--dir", dir, "--force", "--json"}, &out, &errOut); err != nil {
		t.Fatalf("mobile init ios --force failed: %v\n%s", err, errOut.String())
	}
	var report MobileInitReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.ConfigUpdated {
		t.Fatal("expected ConfigUpdated == false when --force keeps existing mobile.ios values")
	}
	got, err = os.ReadFile(readme)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) == "user edits\n" || !strings.Contains(string(got), "Demo App") {
		t.Fatalf("--force did not regenerate %s:\n%s", readme, got)
	}
}

func TestMobileInitErrors(t *testing.T) {
	t.Run("missing config", func(t *testing.T) {
		var out, errOut bytes.Buffer
		err := dispatch([]string{"mobile", "init", "ios", "--dir", t.TempDir()}, &out, &errOut)
		if err == nil || !strings.Contains(err.Error(), "gouri init") {
			t.Fatalf("expected missing-config error pointing at gouri init, got: %v", err)
		}
	})

	t.Run("invalid platform", func(t *testing.T) {
		dir := writeMobileTestProject(t, mobileTestConfig)
		var out, errOut bytes.Buffer
		err := dispatch([]string{"mobile", "init", "windows", "--dir", dir}, &out, &errOut)
		if err == nil || !strings.Contains(err.Error(), "unknown mobile platform") {
			t.Fatalf("expected unknown platform error, got: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "mobile")); !os.IsNotExist(err) {
			t.Fatal("invalid platform must not scaffold anything")
		}
	})

	t.Run("extra arguments", func(t *testing.T) {
		dir := writeMobileTestProject(t, mobileTestConfig)
		var out, errOut bytes.Buffer
		if err := dispatch([]string{"mobile", "init", "ios", "android", "--dir", dir}, &out, &errOut); err == nil {
			t.Fatal("expected error for extra arguments")
		}
	})

	t.Run("invalid existing config", func(t *testing.T) {
		dir := writeMobileTestProject(t, `{"productName":"X","identifier":"io.example.x","bogus":true}`)
		var out, errOut bytes.Buffer
		if err := dispatch([]string{"mobile", "init", "ios", "--dir", dir}, &out, &errOut); err == nil {
			t.Fatal("expected error for invalid existing config")
		}
		if _, err := os.Stat(filepath.Join(dir, "mobile")); !os.IsNotExist(err) {
			t.Fatal("invalid config must not scaffold anything")
		}
	})

	t.Run("unknown mobile subcommand", func(t *testing.T) {
		var out, errOut bytes.Buffer
		err := dispatch([]string{"mobile", "build"}, &out, &errOut)
		if err == nil || !strings.Contains(err.Error(), "unknown mobile subcommand") {
			t.Fatalf("expected unknown mobile subcommand error, got: %v", err)
		}
		if !strings.Contains(errOut.String(), "gouri mobile init") {
			t.Fatalf("expected usage on stderr, got:\n%s", errOut.String())
		}
	})
}

func TestMobileHelp(t *testing.T) {
	for _, args := range [][]string{{"mobile"}, {"mobile", "--help"}, {"mobile", "help"}} {
		var out, errOut bytes.Buffer
		if err := dispatch(args, &out, &errOut); err != nil {
			t.Fatalf("dispatch(%v) failed: %v", args, err)
		}
		if !strings.Contains(out.String(), "gouri mobile init [ios|android|both]") {
			t.Fatalf("dispatch(%v) help missing usage:\n%s", args, out.String())
		}
	}

	var out, errOut bytes.Buffer
	if err := dispatch([]string{"mobile", "init", "--help"}, &out, &errOut); err != nil {
		t.Fatalf("mobile init --help failed: %v", err)
	}
	if !strings.Contains(errOut.String(), "Usage: gouri mobile init") {
		t.Fatalf("mobile init --help missing usage:\n%s", errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if err := dispatch([]string{"--help"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "mobile") {
		t.Fatalf("top-level help missing mobile:\n%s", out.String())
	}
}

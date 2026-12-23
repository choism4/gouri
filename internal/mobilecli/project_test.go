// SPDX-License-Identifier: Apache-2.0 OR MIT
package mobilecli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInitArgs(t *testing.T) {
	t.Setenv("CI", "")

	opts, err := initArgs("android", []string{"--ci", "--skip-targets-install", "-c", "a.json", "--config=b.json5", "--config", `{"version":"2.0.0"}`})
	if err != nil {
		t.Fatalf("initArgs android: %v", err)
	}
	if !opts.ci || opts.reinstall || len(opts.configs) != 3 {
		t.Fatalf("unexpected android init opts: %+v", opts)
	}

	opts, err = initArgs("ios", []string{"-r"})
	if err != nil || !opts.reinstall {
		t.Fatalf("initArgs ios -r: (%+v, %v)", opts, err)
	}
	if _, err := initArgs("android", []string{"--reinstall-deps"}); err == nil {
		t.Fatal("expected android to reject --reinstall-deps")
	}
	if _, err := initArgs("android", []string{"-c"}); err == nil {
		t.Fatal("expected missing --config value error")
	}
	if _, err := initArgs("ios", []string{"--config="}); err == nil {
		t.Fatal("expected empty --config= value error")
	}

	t.Setenv("CI", "true")
	opts, err = initArgs("android", nil)
	if err != nil || !opts.ci {
		t.Fatalf("expected CI=true to enable --ci: (%+v, %v)", opts, err)
	}
}

func TestLoadConfigAndOverlays(t *testing.T) {
	root := t.TempDir()
	if _, err := load(root, "android", nil); err == nil || !strings.Contains(err.Error(), "gouri.conf.json") {
		t.Fatalf("expected missing config error, got %v", err)
	}

	// Base + platform overlay + JSON5 file + inline JSON overlay.
	if err := os.WriteFile(filepath.Join(root, "gouri.conf.json"), []byte(`{
		"productName": "Demo App",
		"identifier": "com.example.demo",
		"version": "1.0.0"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "gouri.android.conf.json"), []byte(`{"version":"1.1.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "extra.json5"), []byte(`{ /* comment */ version: "1.2.0", }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "extra.toml"), []byte("version = \"1.3.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	in := []string{"extra.json5"}
	p, err := load(root, "android", in)
	if err != nil {
		t.Fatalf("load json5: %v", err)
	}
	if in[0] != "extra.json5" {
		t.Fatalf("load mutated caller slice: %q", in[0])
	}
	if p.Version == nil || *p.Version != "1.2.0" {
		t.Fatalf("version = %v, want 1.2.0", p.Version)
	}
	if p.Bundle.Android.MinSDKVersion != 24 {
		t.Fatalf("default minSdkVersion = %d, want 24", p.Bundle.Android.MinSDKVersion)
	}
	if p.app.Name() != "demo-app" {
		t.Fatalf("app.Name() = %q, want demo-app", p.app.Name())
	}

	p, err = load(root, "android", []string{"extra.toml", `{"version":"1.4.0"}`})
	if err != nil {
		t.Fatalf("load toml+inline: %v", err)
	}
	if p.Version == nil || *p.Version != "1.4.0" {
		t.Fatalf("version = %v, want 1.4.0", p.Version)
	}

	// Falls back to tauri.conf.json when gouri.conf.json is absent.
	tauriRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(tauriRoot, "tauri.conf.json"), []byte(`{"productName":"T","identifier":"com.example.t"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := load(tauriRoot, "ios", nil); err != nil {
		t.Fatalf("load tauri.conf.json fallback: %v", err)
	}

	// Rejects missing required fields.
	badRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(badRoot, "gouri.conf.json"), []byte(`{"productName":"OnlyName"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := load(badRoot, "android", nil); err == nil || !strings.Contains(err.Error(), "identifier") {
		t.Fatalf("expected missing identifier error, got %v", err)
	}
}

func TestRunHelpAndErrors(t *testing.T) {
	var out, diag bytes.Buffer
	if err := Run("unknown", nil, t.TempDir(), &out, &diag); err == nil {
		t.Fatal("expected unknown target error")
	}
	if err := Run("android", []string{"--help"}, t.TempDir(), &out, &diag); err != nil || !strings.Contains(out.String(), "gouri android <init|dev|build|run|open>") {
		t.Fatalf("unexpected help: %q, %v", out.String(), err)
	}
	if err := Run("ios", []string{"bogus"}, t.TempDir(), &out, &diag); err == nil || !strings.Contains(err.Error(), "unknown ios command") {
		t.Fatalf("unexpected bogus command err: %v", err)
	}
	if runtime.GOOS != "darwin" {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "gouri.conf.json"), []byte(`{"productName":"Demo","identifier":"com.example.demo"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Run("ios", []string{"init"}, root, &out, &diag); err == nil || !strings.Contains(err.Error(), "macOS") {
			t.Fatalf("expected macOS error on %s, got %v", runtime.GOOS, err)
		}
	}
}

func TestAndroidInitGeneratesProjectAndPluginSources(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "gouri.conf.json"), []byte(`{
		"productName": "Sample App",
		"identifier": "com.example.sample",
		"version": "1.2.3",
		"bundle": { "android": { "minSdkVersion": 26 } }
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	pluginDir := filepath.Join(t.TempDir(), "plugin-android")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEP_TAURI_PLUGIN_EXAMPLE_ANDROID_LIBRARY_PATH", pluginDir)

	p, err := load(root, "android", nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	var out bytes.Buffer
	if err := p.initAndroid(&out); err != nil {
		t.Fatalf("initAndroid: %v", err)
	}
	projDir := filepath.Join(root, "gen", "android")
	for _, rel := range []string{
		"settings.gradle",
		"tauri.settings.gradle",
		"app/build.gradle.kts",
		"app/tauri.build.gradle.kts",
		"app/tauri.properties",
		"app/proguard-tauri.pro",
		"tauri-android/build.gradle.kts",
		"app/src/main/java/com/example/sample/MainActivity.kt",
		"app/src/main/java/com/example/sample/generated",
	} {
		if _, err := os.Stat(filepath.Join(projDir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("expected generated %s: %v", rel, err)
		}
	}
	settings, err := os.ReadFile(filepath.Join(projDir, "tauri.settings.gradle"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(settings), "tauri-android") || !strings.Contains(string(settings), "plugin-android") {
		t.Fatalf("tauri.settings.gradle missing expected library paths:\n%s", string(settings))
	}
}

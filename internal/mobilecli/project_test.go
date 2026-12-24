// SPDX-License-Identifier: Apache-2.0 OR MIT
package mobilecli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func assertExitCode(t *testing.T, err error, want int) {
	t.Helper()
	var ec interface{ ExitCode() int }
	if !errors.As(err, &ec) || ec.ExitCode() != want {
		t.Fatalf("err = %v, want ExitCode() = %d", err, want)
	}
}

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
	// Stacked short flags on iOS (-rc a.json).
	opts, err = initArgs("ios", []string{"-rc", "a.json"})
	if err != nil || !opts.reinstall || len(opts.configs) != 1 || opts.configs[0] != "a.json" {
		t.Fatalf("initArgs ios -rc a.json: (%+v, %v)", opts, err)
	}
	if _, err := initArgs("android", []string{"--reinstall-deps"}); err == nil {
		t.Fatal("expected android to reject --reinstall-deps")
	} else {
		assertExitCode(t, err, 2)
	}
	if _, err := initArgs("android", []string{"-c"}); err == nil {
		t.Fatal("expected missing -c value error")
	} else {
		assertExitCode(t, err, 2)
	}
	// Empty --config= passes through to config error handling like clap.
	opts, err = initArgs("ios", []string{"--config="})
	if err != nil || len(opts.configs) != 1 || opts.configs[0] != "" {
		t.Fatalf("expected empty --config= to pass through: (%+v, %v)", opts, err)
	}
	if _, err := load(t.TempDir(), "ios", opts.configs); err == nil {
		t.Fatal("expected load to reject empty config overlay")
	}

	// CI env var strictly accepts only true/false (or empty/unset).
	t.Setenv("CI", "true")
	opts, err = initArgs("android", nil)
	if err != nil || !opts.ci {
		t.Fatalf("expected CI=true to enable --ci: (%+v, %v)", opts, err)
	}
	t.Setenv("CI", "false")
	opts, err = initArgs("android", nil)
	if err != nil || opts.ci {
		t.Fatalf("expected CI=false to disable --ci: (%+v, %v)", opts, err)
	}
	t.Setenv("CI", "maybe")
	if _, err := initArgs("android", nil); err == nil {
		t.Fatal("expected CI=maybe to fail")
	} else {
		assertExitCode(t, err, 2)
	}
}

func TestLoadConfigAndOverlays(t *testing.T) {
	root := t.TempDir()
	if _, err := load(root, "android", nil); err == nil || !strings.Contains(err.Error(), "gouri.conf.json") {
		t.Fatalf("expected missing config error, got %v", err)
	}

	// Platform overlay takes effect without being clobbered by a later -c overlay (kills mutation #03).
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
	pPlat, err := load(root, "android", nil)
	if err != nil {
		t.Fatalf("load platform overlay: %v", err)
	}
	if pPlat.Version == nil || *pPlat.Version != "1.1.0" {
		t.Fatalf("platform overlay ignored: version = %v, want 1.1.0", pPlat.Version)
	}

	// Base + platform overlay + JSON5 file + TOML + inline JSON overlays.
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
	if p.app.Name() != "demo-app" || p.app.StylizedName() != "Demo App" {
		t.Fatalf("app = (%q, %q), want (demo-app, Demo App)", p.app.Name(), p.app.StylizedName())
	}

	p, err = load(root, "android", []string{"extra.toml", `{"version":"1.4.0"}`})
	if err != nil {
		t.Fatalf("load toml+inline: %v", err)
	}
	if p.Version == nil || *p.Version != "1.4.0" {
		t.Fatalf("version = %v, want 1.4.0", p.Version)
	}

	// Discovery of .conf.json5 and Tauri.toml / platform overlays.
	j5Root := t.TempDir()
	if err := os.WriteFile(filepath.Join(j5Root, "tauri.conf.json5"), []byte(`{productName:"J5",identifier:"com.example.j5",version:"0.1.0",}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(j5Root, "tauri.ios.conf.json5"), []byte(`{version:"0.2.0",}`), 0o644); err != nil {
		t.Fatal(err)
	}
	pj5, err := load(j5Root, "ios", nil)
	if err != nil || pj5.Version == nil || *pj5.Version != "0.2.0" {
		t.Fatalf("json5 discovery/overlay = (%+v, %v)", pj5, err)
	}

	tomlRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(tomlRoot, "Tauri.toml"), []byte("productName = \"Toml\"\nidentifier = \"com.example.toml\"\nversion = \"2.0.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tomlRoot, "Tauri.android.toml"), []byte("version = \"2.1.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pt, err := load(tomlRoot, "android", nil)
	if err != nil || pt.Version == nil || *pt.Version != "2.1.0" {
		t.Fatalf("toml discovery/overlay = (%+v, %v)", pt, err)
	}

	// Rejects missing identifier AND rejects empty productName with valid identifier (kills mutation #08).
	badIDRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(badIDRoot, "gouri.conf.json"), []byte(`{"productName":"OnlyName"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := load(badIDRoot, "android", nil); err == nil || !strings.Contains(err.Error(), "identifier") {
		t.Fatalf("expected missing identifier error, got %v", err)
	}
	badNameRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(badNameRoot, "gouri.conf.json"), []byte(`{"productName":"","identifier":"com.example.valid"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := load(badNameRoot, "android", nil); err == nil || !strings.Contains(err.Error(), "productName") {
		t.Fatalf("expected empty productName error, got %v", err)
	}
}

func TestRunHelpAndErrors(t *testing.T) {
	var out, diag bytes.Buffer
	if err := Run("unknown", nil, t.TempDir(), &out, &diag); err == nil {
		t.Fatal("expected unknown target error")
	} else {
		assertExitCode(t, err, 2)
	}
	if err := Run("android", []string{"--help"}, t.TempDir(), &out, &diag); err != nil || !strings.Contains(out.String(), "gouri android <init|dev|build|run|open>") {
		t.Fatalf("unexpected help: %q, %v", out.String(), err)
	}
	out.Reset()
	if err := Run("android", []string{"init", "--help"}, t.TempDir(), &out, &diag); err != nil || !strings.Contains(out.String(), "gouri android init") {
		t.Fatalf("unexpected init --help: %q, %v", out.String(), err)
	}
	out.Reset()
	if err := Run("ios", []string{"init", "-h"}, t.TempDir(), &out, &diag); err != nil || !strings.Contains(out.String(), "--reinstall-deps") {
		t.Fatalf("unexpected ios init -h: %q, %v", out.String(), err)
	}
	if err := Run("ios", []string{"bogus"}, t.TempDir(), &out, &diag); err == nil || !strings.Contains(err.Error(), "unknown ios command") {
		t.Fatalf("unexpected bogus command err: %v", err)
	} else {
		assertExitCode(t, err, 2)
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
	var out, diag bytes.Buffer
	if err := p.initAndroid(&out, &diag); err != nil {
		t.Fatalf("initAndroid: %v", err)
	}
	if !strings.Contains(out.String(), "Project generated successfully!") && !strings.Contains(diag.String(), "Project generated successfully!") {
		t.Fatalf("expected victory report, got out=%q diag=%q", out.String(), diag.String())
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
	// Assert generated BuildTask.kt embeds the running gouri absolute path (matching tauri-cli 2.12.6 init.rs:125-134).
	buildTaskPath := filepath.Join(projDir, "buildSrc/src/main/java/com/example/sample/kotlin/BuildTask.kt")
	bt, err := os.ReadFile(buildTaskPath)
	if err != nil {
		t.Fatalf("read BuildTask.kt: %v", err)
	}
	wantBin := currentGouriBinary()
	if !filepath.IsAbs(wantBin) {
		t.Fatalf("currentGouriBinary() = %q, want absolute path", wantBin)
	}
	wantEsc := strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(wantBin, `\`, `\\`), `"`, `\"`), `$`, `\$`)
	if !strings.Contains(string(bt), `val executable = "`+wantEsc+`"`) {
		t.Fatalf("expected BuildTask.kt to invoke %q:\n%s", wantEsc, string(bt))
	}
	if strings.Contains(string(bt), `val executable = "gouri"`) {
		t.Fatalf("BuildTask.kt must not use bare gouri from PATH:\n%s", string(bt))
	}
	for _, tc := range []struct{ in, want string }{
		{`C:\bin\gouri.exe`, `C:\bin\gouri`},
		{`C:\bin\gouri.cmd`, `C:\bin\gouri`},
		{`C:\bin\gouri.bat`, `C:\bin\gouri`},
		{`/usr/local/bin/gouri`, `/usr/local/bin/gouri`},
	} {
		if got := trimWindowsExecExt(tc.in); got != tc.want {
			t.Fatalf("trimWindowsExecExt(%q) = %q, want %q", tc.in, got, tc.want)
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

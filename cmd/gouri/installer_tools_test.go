package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// cargo metadata --no-deps --format-version 1 (from src-tauri), followed by
// the .tauri suffix used in tauri-bundler 2.10.6 on Windows and Linux.
func TestInstallerToolsCargoTargets(t *testing.T) {
	for _, tc := range []struct {
		name                               string
		workspace                          bool
		parent, child, env, buildEnv, want string
	}{
		{"simple", false, "", "", "", "", "src-tauri/target/.tauri"},
		{"workspace", true, "", "", "", "", "target/.tauri"},
		{"parent-config", true, "obj", "", "", "", "obj/.tauri"},
		{"nested-config", true, "obj", "custom", "", "", "src-tauri/custom/.tauri"},
		{"relative", false, "", "", "other", "", "src-tauri/other/.tauri"},
		{"build-env", false, "", "custom", "", "build-env", "src-tauri/build-env/.tauri"},
		{"env-precedence", true, "obj", "custom", "other", "build-env", "src-tauri/other/.tauri"},
		{"absolute", true, "", "", "$ROOT/absolute", "", "absolute/.tauri"},
		{"explicit-current", false, "", "", ".", "", "src-tauri/.tauri"},
		{"toml-env", true, "obj", "custom", "", "top", "src-tauri/top/.tauri"},
		{"implicit-parent", false, "obj", "", "", "", "obj/.tauri"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			src, out := filepath.Join(root, "src-tauri"), filepath.Join(root, "backend")
			writeTestFile(t, filepath.Join(src, "tauri.conf.json"), `{"identifier":"org.example.notes","bundle":{"use-local-tools-dir":true}}`)
			writeTestFile(t, filepath.Join(src, "Cargo.toml"), "[package]\nname='example'\nversion='1.0.0'\nedition='2021'\n")
			writeTestFile(t, filepath.Join(src, "src", "main.rs"), "fn main() {}\n")
			if tc.workspace {
				writeTestFile(t, filepath.Join(root, "Cargo.toml"), "[workspace]\nresolver='2'\nmembers=['src-tauri']\n")
			}
			for parent, dir := range map[string]string{root: tc.parent, src: tc.child} {
				if dir != "" {
					writeTestFile(t, filepath.Join(parent, ".cargo", "config.toml"), "[build]\ntarget-dir='"+dir+"'\n")
				}
			}
			translated, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{SrcTauriDir: src, OutputDir: out})
			if err != nil {
				t.Fatal(err)
			}
			for _, warning := range translated.Warnings {
				if strings.Contains(warning, "bundle.") {
					t.Error(warning)
				}
			}
			cfg, err := core.ParseConfig(translated.ConfigJSON)
			if err != nil || !cfg.Bundle.UseLocalToolsDir {
				t.Fatalf("local tools setting: %s %v", translated.ConfigJSON, err)
			}
			t.Setenv("CARGO_TARGET_DIR", strings.ReplaceAll(tc.env, "$ROOT", root))
			t.Setenv("CARGO_BUILD_TARGET_DIR", tc.buildEnv)
			got, err := installerToolsDir(out, filepath.Join(out, "release"), cfg.Bundle)
			if err != nil || got != filepath.Join(root, tc.want) {
				t.Errorf("path %q, want %q: %v", got, filepath.Join(root, tc.want), err)
			}
		})
	}
	for _, bad := range []string{`"true"`, `null`, `1`} {
		_, _, err := migrate.TranslateConfigBytes([]byte(`{"identifier":"org.example.notes","bundle":{"useLocalToolsDir":`+bad+`}}`), "Demo")
		if err == nil || !strings.Contains(err.Error(), "bundle.useLocalToolsDir") {
			t.Errorf("expected error for %s, got %v", bad, err)
		}
	}
}

// Mirror tauri-bundler windows/util.rs with platform-native path separators.
func TestInstallerToolsDirectorySelection(t *testing.T) {
	for _, tc := range []struct{ local, cache, output, system, want string }{
		{"app/target", "Windows/System32/user", "app/release", "Windows/System32", "app/target/.tauri"},
		{"", "user/cache", "app/release", "Windows/System32", "user/cache/tauri"},
		{"", "windows/SYSTEM32/user", "app/release", "Windows/System32", "app/release/.tauri"},
		{"", "Windows/System32/user", "app/release", "", "Windows/System32/user/tauri"},
		{"", "", "app/release", "Windows/System32", "app/release/.tauri"},
		{"", "Windows/System32/user", "Windows/System32/app/release", "Windows/System32", ""},
		{"Windows/System32/app", "", "app/release", "Windows/System32", ""},
		{"", "Windows/System32extra/user", "app/release", "Windows/System32", "Windows/System32extra/user/tauri"},
	} {
		p := filepath.FromSlash
		got, err := selectToolsDirectory(p(tc.local), p(tc.cache), p(tc.output), p(tc.system))
		if got != p(tc.want) || (err != nil) != (tc.want == "") {
			t.Errorf("%+v: %q %v", tc, got, err)
		}
	}
}

func TestInstallerToolsCache(t *testing.T) {
	t.Setenv("GOURI_WEBVIEW2_BOOTSTRAPPER", "")
	t.Setenv("CARGO_TARGET_DIR", "")
	t.Setenv("CARGO_BUILD_TARGET_DIR", "")
	var calls atomic.Int32
	const payload = "MZ test installer"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, payload)
	}))
	defer server.Close()
	dir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	cfg := installerTestConfig()
	cfg.Bundle.UseLocalToolsDir = true
	cfg.Bundle.Windows = &core.WindowsBundleConfig{WebviewInstallMode: &core.WebviewInstallMode{Type: core.WebviewInstallEmbedBootstrapper}}
	tools := filepath.Join(dir, "target", ".tauri")
	const name = "MicrosoftEdgeWebview2Setup.exe"
	for i := 0; i < 2; i++ {
		path, err := webview2Download(tools, "GOURI_WEBVIEW2_BOOTSTRAPPER", server.URL, name)
		if err != nil || path != filepath.Join(tools, name) {
			t.Fatalf("bootstrapper path %q: %v", path, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("expected one download, got %d", calls.Load())
	}
	opts, err := resolveNSISOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	_, err = nsisTemplateData(dir, work, cfg, app, "x64", opts, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(work, name)); err != nil || string(data) != payload {
		t.Fatalf("NSIS local cache: %q %v", data, err)
	}
	writeTestFile(t, filepath.Join(app.dir, "wix", "x64", name), "MZ wix installer")
	msi, err := resolveMSIOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	work = t.TempDir()
	_, _, err = msiTemplateData(dir, work, cfg, app, "x64", msi)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(work, name)); err != nil || string(data) != "MZ wix installer" {
		t.Fatalf("WiX output: %q %v", data, err)
	}
}

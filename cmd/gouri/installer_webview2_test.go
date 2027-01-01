package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// tauri-build 2.7.6 and tauri-cli 2.12.6 append the configured directory
// to Windows resources. These destinations come from tauri-utils 2.10.4
// ResourcePaths::new. The small files stand in for a runtime and are not run.
func fixedRuntimeFixture(t *testing.T) (string, builtApp, core.Config) {
	t.Helper()
	dir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	src := filepath.Join(dir, "src-tauri")
	writeTestFile(t, filepath.Join(src, "tauri.conf.json"), `{
		"identifier":"org.example.notes",
		"bundle":{"windows":{"webviewInstallMode":{"type":"fixedRuntime","path":"./tools/Runtime 123"}}}
	}`)
	writeTestFile(t, filepath.Join(src, "src/main.rs"), "fn main() {}\n")
	files := map[string]string{
		"tools/Runtime 123/msedgewebview2.exe": "This is a fixture.\n",
		"tools/Runtime 123/icudtl.dat":         "data\n",
		"tools/Runtime 123/locales/en.pak":     "locale\n",
	}
	for name, data := range files {
		writeTestFile(t, filepath.Join(src, name), data)
	}
	result, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{SrcTauriDir: src, OutputDir: dir, ProjectRoot: dir})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := core.ParseConfig(result.ConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	cfg := installerTestConfig()
	cfg.Bundle.Windows = parsed.Bundle.Windows
	m := cfg.Bundle.Windows.WebviewInstallMode
	if m == nil || m.Path != "./tools/Runtime 123" || m.Source != "src-tauri/tools/Runtime 123" {
		t.Fatalf("webviewInstallMode: %+v", m)
	}
	old := len(app.claims)
	if got, err := bundleBinaryResources(dir, cfg, app.dir, "linux", app.claims); err != nil || len(got) != 0 {
		t.Fatalf("fixedRuntime on Linux: %v, %v", got, err)
	}
	if _, err := bundleBinaryResources(dir, cfg, app.dir, "windows", app.claims); err != nil {
		t.Fatal(err)
	}
	if len(app.claims) != old+len(files) {
		t.Fatalf("unexpected installed files %v", app.claims.files())
	}
	for name, data := range files {
		target := filepath.Join(app.dir, name)
		b, err := os.ReadFile(target)
		if _, claimed := app.claims[claimKey(target)]; !claimed || err != nil || string(b) != data {
			t.Errorf("runtime file %q: %q claimed %t err %v", name, b, claimed, err)
		}
	}
	return dir, app, cfg
}

func TestRenderNSISAndMSIFixedRuntime(t *testing.T) {
	dir, app, cfg := fixedRuntimeFixture(t)
	nsis, err := resolveNSISOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	data, err := nsisTemplateData(dir, t.TempDir(), cfg, app, "x64", nsis, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	msi, err := resolveMSIOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	tpl, d, err := msiTemplateData(dir, work, cfg, app, "x64", msi)
	if err != nil {
		t.Fatal(err)
	}
	if data["install_webview2_mode"] != "" || d.data["install_webview"] != false {
		t.Fatalf("system WebView2 install requested: NSIS %v, MSI %v", data["install_webview2_mode"], d.data["install_webview"])
	}
	ntpl, err := nsisTemplateFS.ReadFile("nsis_template/installer.nsi")
	if err != nil {
		t.Fatal(err)
	}
	nsi, err := renderNSISTemplate(string(ntpl), data)
	if err != nil {
		t.Fatal(err)
	}
	wxs, err := renderMSITemplate(tpl, d, work, msi)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Runtime 123", "msedgewebview2.exe", "icudtl.dat", "en.pak"} {
		if !strings.Contains(nsi, name) || !strings.Contains(wxs, name) {
			t.Errorf("missing %q (NSIS %t, MSI %t)", name, strings.Contains(nsi, name), strings.Contains(wxs, name))
		}
	}
}

func TestFixedRuntimeRejectsInvalidInput(t *testing.T) {
	for _, m := range []string{`null`, `{"type":"fixedRuntime"}`, `{"type":"fixedRuntime","path":null}`, `{"type":"fixedRuntime","path":"a","silent":true}`, `{"type":"unknown"}`} {
		b := []byte(`{"identifier":"org.example.notes","bundle":{"windows":{"webviewInstallMode":` + m + `}}}`)
		if _, _, err := migrate.TranslateConfigBytes(b, "notes"); err == nil || !strings.Contains(err.Error(), "webviewInstallMode") {
			t.Errorf("%s: got %v", m, err)
		}
	}
	cfg := installerTestConfig()
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "input"), "file")
	for _, path := range []string{"", "missing", "input", "."} {
		cfg.Bundle.Windows = &core.WindowsBundleConfig{WebviewInstallMode: &core.WebviewInstallMode{Type: "fixedRuntime", Path: path}}
		if _, err := bundleBinaryResources(dir, cfg, t.TempDir(), "windows", outputClaims{}); err == nil {
			t.Errorf("invalid runtime folder %q accepted", path)
		}
	}
}

func TestBuildNSISAllOptionsFixedRuntime(t *testing.T) {
	if _, err := exec.LookPath("makensis"); err != nil {
		t.Skip(err)
	}
	dir, app, cfg := fixedRuntimeFixture(t)
	if _, err := buildNSIS(dir, t.TempDir(), cfg, app, "amd64", io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestBuildMSIAllOptionsFixedRuntime(t *testing.T) {
	if _, _, err := findWix(); err != nil {
		t.Skip(err)
	}
	dir, app, cfg := fixedRuntimeFixture(t)
	if _, err := buildMSI(dir, t.TempDir(), cfg, app, "amd64", nil); err != nil {
		t.Fatal(err)
	}
}

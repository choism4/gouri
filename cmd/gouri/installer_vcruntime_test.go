package main

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// Expected paths produced by tauri-bundler 2.10.6 vc_runtime_dlls for
// this directory structure. An empty redistributable is not installed.
func TestRenderNSISAndMSIVCRuntime(t *testing.T) {
	base := filepath.Join(t.TempDir(), "vc redist[1]")
	t.Setenv("VCTOOLS_REDIST_DIR", base)
	dir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	for _, arch := range []string{"x64", "x86", "arm64"} {
		for _, version := range []string{"14.9.1", "14.40.0-preview.9", "14.40.0", "14.41", "not-a-version"} {
			for _, name := range []string{"msvcp140.dll", "vcruntime140.dll", "more/excluded.dll", "info.txt"} {
				p := filepath.Join(base, version, arch, "Microsoft.VC143.CRT", name)
				writeTestFile(t, p, arch+" "+version+" "+name)
			}
		}
		folder := filepath.Join(base, "14.40.0", arch, "Microsoft.VC143.CRT")
		want := []string{filepath.Join(folder, "msvcp140.dll"), filepath.Join(folder, "vcruntime140.dll")}
		got, err := vcRuntimeDLLs(base, arch)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("DLLs %v, %v, want %v", got, err, want)
		}
		cfg := installerTestConfig()
		cfg.Bundle.Windows = &core.WindowsBundleConfig{BundleVCRuntime: true}
		nsis, err := resolveNSISOptions(cfg)
		if err != nil {
			t.Fatal(err)
		}
		nd, err := nsisTemplateData(dir, t.TempDir(), cfg, app, arch, nsis, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		ntpl, err := nsisTemplateFS.ReadFile("nsis_template/installer.nsi")
		if err != nil {
			t.Fatal(err)
		}
		nsi, err := renderNSISTemplate(string(ntpl), nd)
		if err != nil {
			t.Fatal(err)
		}
		msi, err := resolveMSIOptions(cfg)
		if err != nil {
			t.Fatal(err)
		}
		work := t.TempDir()
		tpl, d, err := msiTemplateData(dir, work, cfg, app, arch, msi)
		if err != nil {
			t.Fatal(err)
		}
		wxs, err := renderMSITemplate(tpl, d, work, msi)
		if err != nil {
			t.Fatal(err)
		}
		for _, script := range []string{nsi, wxs} {
			for _, name := range []string{"msvcp140.dll", "vcruntime140.dll"} {
				if !strings.Contains(script, name) {
					t.Errorf("%s missing %s", arch, name)
				}
			}
			if strings.Contains(script, "excluded.dll") || strings.Contains(script, "info.txt") {
				t.Errorf("%s included a file outside the runtime DLL list", arch)
			}
		}
	}
}

func TestBundleVCRuntimeConfiguration(t *testing.T) {
	for _, key := range []string{"bundleVCRuntime", "bundle-vc-runtime", "bundleVcRuntime"} {
		cfg, _, err := migrate.TranslateConfigBytes([]byte(`{"identifier":"org.example.demo","bundle":{"windows":{"`+key+`":true}}}`), "demo")
		if err != nil || cfg.Bundle.Windows == nil || !cfg.Bundle.Windows.BundleVCRuntime {
			t.Errorf("%s config %+v, %v", key, cfg.Bundle.Windows, err)
		}
	}
	base := t.TempDir()
	t.Setenv("VCTOOLS_REDIST_DIR", base)
	_, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	cfg := installerTestConfig()
	if _, err := windowsInstallerPayload(app, cfg, "x64"); err != nil {
		t.Fatal(err)
	}
	cfg.Bundle.Windows = &core.WindowsBundleConfig{BundleVCRuntime: true}
	if _, err := windowsInstallerPayload(app, cfg, "x64"); err == nil || !strings.Contains(err.Error(), "bundleVCRuntime") {
		t.Errorf("missing runtime: %v", err)
	}
	folder := filepath.Join(base, "14.40.0", "x64", "Microsoft.VC143.CRT")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := vcRuntimeDLLs(base, "x64"); err == nil {
		t.Error("accepted empty runtime directory")
	}
	writeTestFile(t, filepath.Join(folder, "vcruntime140.dll"), "redist")
	existing := filepath.Join(app.dir, "VCRUNTIME140.dll")
	writeTestFile(t, existing, "explicit")
	if err := app.claims.claim(existing, "a bundled DLL"); err != nil {
		t.Fatal(err)
	}
	payload, err := windowsInstallerPayload(app, cfg, "x64")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, f := range payload {
		if strings.EqualFold(f.rel, "vcruntime140.dll") {
			count++
			if f.src != existing {
				t.Errorf("overrode application DLL with %s", f.src)
			}
		}
	}
	if count != 1 {
		t.Errorf("got %d copies of runtime DLL", count)
	}
}

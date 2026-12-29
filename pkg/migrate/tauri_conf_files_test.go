package migrate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/json5"
	"github.com/choism4/gouri/pkg/core"
)

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestJSON5ToJSON(t *testing.T) {
	src := `// tauri.conf.json5
{
  $schema: 'https://schema.tauri.app/config/2',
  productName: "Five", /* block */
  version: '1.0.0',
  identifier: 'com.example.five',
  app: {
    windows: [{ title: 'It\'s \x41', width: 0x320, height: +600, x: .5, y: 5., }, ],
  },
  'build': { frontendDist: "../dist", },
  str: "line \
continued",
}`
	out, err := json5.ToJSON([]byte(src))
	if err != nil {
		t.Fatalf("json5.ToJSON: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	win := got["app"].(map[string]any)["windows"].([]any)[0].(map[string]any)
	if win["title"] != "It's A" || win["width"] != float64(800) || win["height"] != float64(600) || win["x"] != 0.5 || win["y"] != float64(5) {
		t.Fatalf("window = %v", win)
	}
	if got["str"] != "line continued" || got["$schema"] != "https://schema.tauri.app/config/2" {
		t.Fatalf("got %v", got)
	}
	for _, bad := range []string{`{a: Infinity}`, `{a: 1,,}`, `{a: 'x}`, `{/* x`} {
		if _, err := json5.ToJSON([]byte(bad)); err == nil {
			t.Errorf("json5.ToJSON(%q) = nil error, want error", bad)
		}
	}
}

func TestTranslateProjectConfigJSON5AndPlatformOverlays(t *testing.T) {
	root := t.TempDir()
	srcTauri := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(srcTauri, "tauri.conf.json5"), `{
  productName: 'Layered',
  version: '1.2.3',
  identifier: 'com.example.layered',
  build: { frontendDist: '../dist' },
  app: { windows: [{ label: 'main', title: 'Layered', width: 1000, height: 700 }] },
}`)
	writeFile(t, filepath.Join(srcTauri, "tauri.macos.conf.json"), `{
  "app": { "windows": [{ "label": "main", "title": "Layered", "width": 1000, "height": 700, "titleBarStyle": "Overlay", "hiddenTitle": true }] },
  "bundle": { "macOS": { "minimumSystemVersion": "12.0" } }
}`)
	writeFile(t, filepath.Join(srcTauri, "tauri.windows.conf.json"), `{ "productName": "Layered Win" }`)
	outDir := filepath.Join(root, "gouri-backend")

	res, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: srcTauri, OutputDir: outDir, ProjectRoot: root})
	if err != nil {
		t.Fatalf("TranslateProjectConfig: %v", err)
	}
	if res.Config.ProductName != "Layered" || res.Config.Build.FrontendDist != "../dist" {
		t.Fatalf("base config = %+v", res.Config)
	}
	if len(res.PlatformOverlays) != 2 {
		t.Fatalf("overlays = %v, want macos+windows", res.PlatformOverlays)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(outDir, core.ConfigFileName), string(res.ConfigJSON))
	for name, data := range res.PlatformOverlays {
		writeFile(t, filepath.Join(outDir, name), string(data))
	}
	mac, err := core.LoadConfigForTarget(filepath.Join(outDir, core.ConfigFileName), "darwin")
	if err != nil {
		t.Fatal(err)
	}
	if w := mac.App.Windows[0]; w.TitleBarStyle != "Overlay" || !w.HiddenTitle {
		t.Fatalf("macOS window overlay lost: %+v", w)
	}
	if mac.Bundle.MacOS == nil || mac.Bundle.MacOS.MinimumSystemVersion == nil || *mac.Bundle.MacOS.MinimumSystemVersion != "12.0" {
		t.Fatalf("macOS bundle overlay lost: %+v", mac.Bundle.MacOS)
	}
	win, err := core.LoadConfigForTarget(filepath.Join(outDir, core.ConfigFileName), "windows")
	if err != nil {
		t.Fatal(err)
	}
	if win.ProductName != "Layered Win" || win.App.Windows[0].TitleBarStyle != "" {
		t.Fatalf("windows config = %+v", win)
	}
	linux, err := core.LoadConfigForTarget(filepath.Join(outDir, core.ConfigFileName), "linux")
	if err != nil {
		t.Fatal(err)
	}
	if linux.ProductName != "Layered" {
		t.Fatalf("linux must use the base config, got %q", linux.ProductName)
	}
}

func TestUntranslatedTauriKeysAreReported(t *testing.T) {
	conf := []byte(`{
  "productName": "Keys", "version": "1.0.0", "identifier": "com.example.keys",
  "mainBinaryName": "keys-bin",
  "build": { "frontendDist": "../dist", "beforeDevCommand": "", "features": ["x"] },
  "app": {
    "withGlobalTauri": true,
    "windows": [{ "title": "Keys", "tabbingIdentifier": "group", "unrecognizedOption": true, "focus": true, "create": false, "maximized": false, "x": 10 }],
    "security": { "csp": null, "capabilities": [{"identifier": "inline"}], "freezePrototype": false, "assetProtocol": {"enable": true, "scope": ["$HOME/**"]}, "dangerousDisableAssetCspModification": ["style-src"], "pattern": {"use": "brownfield"} }
  },
  "bundle": { "active": true, "targets": "all", "externalBin": ["bin/sidecar"], "createUpdaterArtifacts": true },
  "plugins": { "fs": { "requireLiteralLeadingDot": false }, "shell": { "open": true }, "log": { "level": "info" } }
}`)
	cfg, _, warnings, err := TranslateConfigBytesWithJSON(conf, "keys")
	if err != nil {
		t.Fatal(err)
	}
	if d := cfg.App.Security.DangerousDisableAssetCSPModification; d == nil || !slices.Equal(d.Directives, []string{"style-src"}) {
		t.Errorf("dangerousDisableAssetCspModification = %+v", d)
	}
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{
		"app.windows[0].unrecognizedOption",
		"plugins.log",
	} {
		if !strings.Contains(joined, want+" is not supported") {
			t.Errorf("missing warning for %s in:\n%s", want, joined)
		}
	}
	// Keys set to Tauri's defaults change nothing and are not reported.
	// app.withGlobalTauri is translated (window.__TAURI__ is injected), and so
	// are app.security.capabilities and the settings for pkg/tauriplugin.
	if len(cfg.Build.Features) != 1 || cfg.Build.Features[0] != "x" {
		t.Fatalf("lost features: %v", cfg.Build.Features)
	}
	for _, quiet := range []string{"build.features", "mainBinaryName", "app.windows[0].create", "app.withGlobalTauri", "app.security.capabilities", "app.security.assetProtocol", "app.security.dangerousDisableAssetCspModification", "bundle.externalBin", "app.windows[0].focus", "app.windows[0].maximized", "app.windows[0].tabbingIdentifier", "app.windows[0].x", "bundle.active", "bundle.targets", "freezePrototype", "app.security.pattern", "beforeDevCommand", "plugins.shell"} {
		if strings.Contains(joined, quiet+" is not supported") {
			t.Errorf("unexpected warning for default-valued %s:\n%s", quiet, joined)
		}
	}
}

func TestTranslateConfigTauriWindowDefaultsAndFrontendDistForms(t *testing.T) {
	cfg, confBytes, _, err := TranslateConfigBytesWithJSON([]byte(`{
  "productName": "Defaults", "version": "1.0.0", "identifier": "com.example.defaults",
  "build": { "frontendDist": ["index.html", "app.js"] },
  "app": { "windows": [{ "label": "main" }] }
}`), "defaults")
	if err != nil {
		t.Fatal(err)
	}
	w := cfg.App.Windows[0]
	if w.Width != 800 || w.Height != 600 || w.Title != "Tauri App" {
		t.Fatalf("window = %+v, want Tauri defaults 800x600 \"Tauri App\"", w)
	}
	if !reflect.DeepEqual(cfg.Build.FrontendDistFiles, []string{"index.html", "app.js"}) {
		t.Fatalf("frontendDist files = %v", cfg.Build.FrontendDistFiles)
	}
	if _, err := core.ParseConfig(confBytes); err != nil {
		t.Fatalf("emitted gouri.conf.json does not parse: %v", err)
	}

	cfg, _, warnings, err := TranslateConfigBytesWithJSON([]byte(`{
  "productName": "Remote", "version": "1.0.0", "identifier": "com.example.remote",
  "build": { "frontendDist": "https://app.example.com" },
  "app": { "windows": [{ "title": "Remote" }] }
}`), "remote")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Build.DevURL != "" || cfg.Build.FrontendDist != "https://app.example.com" || cfg.Build.FrontendURL() != "https://app.example.com/" {
		t.Fatalf("remote frontendDist handling = %+v", cfg.Build)
	}
	if strings.Contains(strings.Join(warnings, "\n"), "cannot load") {
		t.Fatalf("unexpected frontendDist warning: %v", warnings)
	}
}

func TestRunRebasesPathsHooksAndResourcesOntoOutputDir(t *testing.T) {
	root := t.TempDir()
	srcTauri := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(root, "package.json"), `{"name":"web"}`)
	writeFile(t, filepath.Join(srcTauri, "src", "main.rs"), "fn main() {}\n")
	writeFile(t, filepath.Join(srcTauri, "tauri.conf.json"), `{
  "productName": "Rebase", "version": "1.0.0", "identifier": "com.example.rebase",
  "build": {
    "frontendDist": "../dist",
    "devUrl": "http://localhost:1420",
    "beforeDevCommand": "npm run dev",
    "beforeBuildCommand": { "script": "npm run build", "cwd": "../web" },
    "before-bundle-command":"npm run pack-assets"
  },
  "app": { "windows": [{ "title": "Rebase" }] },
  "bundle": {
    "icon": ["icons/icon.png"],
    "resources": ["assets/*", "data/config.json", "../shared/lib.txt"],
    "macOS": { "entitlements": "Entitlements.plist" },
    "licenseFile": "LICENSE",
    "windows": {
      "allowDowngrades": false,
      "minimumWebview2Version": "110.0.1531.0",
      "webviewInstallMode": { "type": "embedBootstrapper", "silent": false },
      "nsis": {
        "installMode": "both", "languages": ["English", "Korean"], "displayLanguageSelector": true,
        "customLanguageFiles": { "Korean": "nsis/ko.nsh" }, "compression": "bzip2", "startMenuFolder": "Tools",
        "installerHooks": "nsis/hooks.nsh", "headerImage": "nsis/header.bmp", "installerIcon": "icons/setup.ico",
        "template": "nsis/installer.nsi", "installerTarget": "x86-unicode"
      }
    }
  }
}`)
	outDir := filepath.Join(root, "apps", "desktop")
	rep, err := Run(Options{SourcePath: root, OutputDir: outDir, NoCompat: true, EmitMain: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	b := rep.Config.Build
	if b.FrontendDist != "../../dist" {
		t.Errorf("frontendDist = %q, want ../../dist", b.FrontendDist)
	}
	if b.BeforeDevCommand == nil || b.BeforeDevCommand.Script != "npm run dev" || b.BeforeDevCommand.Cwd != "../.." {
		t.Errorf("beforeDevCommand = %+v, want cwd ../.. (Tauri runs hooks in the frontend dir)", b.BeforeDevCommand)
	}
	if b.BeforeBuildCommand == nil || b.BeforeBuildCommand.Cwd != "../../web" {
		t.Errorf("beforeBuildCommand = %+v, want explicit cwd rebased to ../../web", b.BeforeBuildCommand)
	}
	if b.BeforeBundleCommand == nil || b.BeforeBundleCommand.Cwd != "../.." || b.BeforeBundleCommand.Script != "npm run pack-assets" {
		t.Errorf("beforeBundleCommand=%+v", b.BeforeBundleCommand)
	}
	if got := rep.Config.Bundle.Icon; len(got) != 1 || got[0] != "../../src-tauri/icons/icon.png" {
		t.Errorf("icon = %v", got)
	}
	if got := rep.Config.Bundle.MacOS.Entitlements; got != "../../src-tauri/Entitlements.plist" {
		t.Errorf("entitlements = %q", got)
	}
	if got := rep.Config.Bundle.LicenseFile; got != "../../src-tauri/LICENSE" {
		t.Errorf("licenseFile = %q", got)
	}
	if w := rep.Config.Bundle.Windows; w == nil || w.AllowDowngrades == nil || *w.AllowDowngrades || w.MinimumWebview2Version != "110.0.1531.0" ||
		w.WebviewInstallMode == nil || w.WebviewInstallMode.Type != "embedBootstrapper" || w.WebviewInstallMode.Silent == nil || *w.WebviewInstallMode.Silent {
		t.Errorf("bundle.windows = %+v", w)
	} else if n := w.NSIS; n == nil || n.InstallMode != "both" || strings.Join(n.Languages, ",") != "English,Korean" || !n.DisplayLanguageSelector ||
		n.CustomLanguageFiles["Korean"] != "../../src-tauri/nsis/ko.nsh" || n.Compression != "bzip2" || n.StartMenuFolder != "Tools" ||
		n.InstallerHooks != "../../src-tauri/nsis/hooks.nsh" || n.HeaderImage != "../../src-tauri/nsis/header.bmp" ||
		n.InstallerIcon != "../../src-tauri/icons/setup.ico" || n.Template != "../../src-tauri/nsis/installer.nsi" || n.InstallerTarget != "x86-unicode" {
		t.Errorf("bundle.windows.nsis = %+v", n)
	}
	for _, w := range rep.Warnings {
		if strings.Contains(w, "bundle.") {
			t.Errorf("unexpected warning: %s", w)
		}
	}
	// Sorted by source (core encodes source->dest maps in key order).
	wantRes := core.BundleResources{
		{Source: "../../shared/lib.txt", Dest: "_up_/shared/lib.txt"},
		{Source: "../../src-tauri/assets/*", Dest: "assets/"},
		{Source: "../../src-tauri/data/config.json", Dest: "data/config.json"},
	}
	if !reflect.DeepEqual(rep.Config.Bundle.Resources, wantRes) {
		t.Errorf("resources = %+v\nwant %+v", rep.Config.Bundle.Resources, wantRes)
	}
	if _, err := core.LoadConfig(filepath.Join(outDir, core.ConfigFileName)); err != nil {
		t.Fatalf("emitted config does not load: %v", err)
	}
}

func TestResolveSourcePathsConfigAtProjectRoot(t *testing.T) {
	// A single-directory app (tauri.conf.json next to index.html, no src-tauri/ and no
	// package.json) is its own project root: output must stay inside it.
	app := filepath.Join(t.TempDir(), "hello")
	writeFile(t, filepath.Join(app, "tauri.conf.json"), `{"productName":"Hello","identifier":"com.example.hello","build":{"frontendDist":["index.html"]}}`)
	writeFile(t, filepath.Join(app, "index.html"), "<h1>hi</h1>")
	root, srcTauri, err := ResolveSourcePaths(app)
	if err != nil {
		t.Fatal(err)
	}
	if root != app || srcTauri != app {
		t.Fatalf("ResolveSourcePaths = (%q, %q), want both %q", root, srcTauri, app)
	}

	// src-tauri passed directly still belongs to its parent project.
	proj := t.TempDir()
	writeFile(t, filepath.Join(proj, "src-tauri", "tauri.conf.json5"), `{productName: 'P', identifier: 'com.example.p'}`)
	root, srcTauri, err = ResolveSourcePaths(filepath.Join(proj, "src-tauri"))
	if err != nil {
		t.Fatal(err)
	}
	if root != proj || srcTauri != filepath.Join(proj, "src-tauri") {
		t.Fatalf("ResolveSourcePaths(src-tauri) = (%q, %q)", root, srcTauri)
	}
	root, srcTauri, err = ResolveSourcePaths(proj)
	if err != nil || root != proj || srcTauri != filepath.Join(proj, "src-tauri") {
		t.Fatalf("ResolveSourcePaths(project with json5) = (%q, %q, %v)", root, srcTauri, err)
	}
}

func TestTauriResourceDest(t *testing.T) {
	cases := map[string]string{
		"assets/*":            "assets/",
		"*.txt":               "./",
		"data/config.json":    "data/config.json",
		"../shared/lib.txt":   "_up_/shared/lib.txt",
		"locales/**/*.ftl":    "locales/",
		`assets\windows.bin`:  "assets/windows.bin",
		"./nested/../a/b.bin": "nested/_up_/a/b.bin",
	}
	for in, want := range cases {
		if got := tauriResourceDest(in); got != want {
			t.Errorf("tauriResourceDest(%q) = %q, want %q", in, got, want)
		}
	}
}

func boolPtr(v bool) *bool { return &v }

func TestTranslateCreateUpdaterArtifacts(t *testing.T) {
	for raw, want := range map[string]core.UpdaterArtifacts{`true`: core.UpdaterArtifactsOn, `"v1Compatible"`: core.UpdaterArtifactsV1Compatible} {
		conf := []byte(`{"productName":"U","version":"1.0.0","identifier":"com.example.u",
  "app":{"windows":[{"title":"U"}]},
  "bundle":{"createUpdaterArtifacts":` + raw + `},
  "plugins":{"updater":{"pubkey":"PUB","endpoints":["https://example.com/latest.json"]}}}`)
		cfg, out, warnings, err := TranslateConfigBytesWithJSON(conf, "u")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Bundle.CreateUpdaterArtifacts != want || !strings.Contains(string(out), `"createUpdaterArtifacts": `+raw) {
			t.Fatalf("%s: translated to %v\n%s", raw, cfg.Bundle.CreateUpdaterArtifacts, out)
		}
		for _, w := range warnings {
			if strings.Contains(w, "createUpdaterArtifacts") {
				t.Fatalf("createUpdaterArtifacts reported as untranslated: %s", w)
			}
		}
	}
}

// bundle.targets and the installer metadata are honoured by gouri build, so migrate carries
// them over instead of reporting them.
func TestTranslateBundleTargetsAndInstallerMetadata(t *testing.T) {
	cfg, confBytes, warnings, err := TranslateConfigBytesWithJSON([]byte(`{
  "productName": "Pkg", "version": "1.0.0", "identifier": "com.example.pkg",
  "bundle": {
    "targets": ["deb", "nsis", "dmg"], "publisher": "Example Co", "homepage": "https://example.com",
    "copyright": "(c) Example", "shortDescription": "Short", "longDescription": "Long\ntext",
    "linux": { "deb": { "depends": ["libfoo1"], "recommends": ["bar"], "section": "utils", "priority": "optional" } },
    "windows": { "wix": { "upgradeCode": "2F5C1A9E-0B1D-4C7E-9F3A-6D8E2B4C1A70" }, "nsis": { "installMode": "perMachine" } }
  }
}`), "pkg")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range warnings {
		if strings.Contains(w, "bundle.") {
			t.Errorf("unexpected warning: %s", w)
		}
	}
	b := cfg.Bundle
	if strings.Join(b.Targets, ",") != "deb,nsis,dmg" || b.Publisher != "Example Co" || b.Homepage != "https://example.com" ||
		b.Copyright != "(c) Example" || b.ShortDescription != "Short" || b.LongDescription != "Long\ntext" ||
		b.Linux == nil || b.Linux.Deb == nil || strings.Join(b.Linux.Deb.Depends, ",") != "libfoo1" || b.Linux.Deb.Section != "utils" {
		t.Fatalf("bundle = %+v", b)
	}
	if b.Windows == nil || b.Windows.Wix == nil || b.Windows.Wix.UpgradeCode != "2F5C1A9E-0B1D-4C7E-9F3A-6D8E2B4C1A70" ||
		b.Windows.NSIS == nil || b.Windows.NSIS.InstallMode != "perMachine" {
		t.Fatalf("bundle.windows = %+v", b.Windows)
	}
	back, err := core.ParseConfig(confBytes)
	if err != nil || strings.Join(back.Bundle.Targets, ",") != "deb,nsis,dmg" || back.Bundle.Linux.Deb.Recommends[0] != "bar" ||
		back.Bundle.Windows == nil || back.Bundle.Windows.NSIS.InstallMode != "perMachine" {
		t.Fatalf("gouri.conf.json round trip: %v %+v", err, back.Bundle)
	}
	// Other bundle.windows keys are still reported, and add no empty windows object.
	other, otherBytes, otherWarnings, err := TranslateConfigBytesWithJSON([]byte(`{"productName":"Pkg","version":"1.0.0","identifier":"com.example.pkg","bundle":{"windows":{"unknownSetting":"other"}}}`), "pkg")
	if err != nil {
		t.Fatal(err)
	}
	if other.Bundle.Windows != nil || strings.Contains(string(otherBytes), `"windows": {}`) || !strings.Contains(strings.Join(otherWarnings, "\n"), "bundle.windows.unknownSetting") {
		t.Fatalf("untranslated bundle.windows: %+v %v", other.Bundle.Windows, otherWarnings)
	}
	// A target Gouri does not build is an error, not a silent drop.
	if _, _, _, err := TranslateConfigBytesWithJSON([]byte(`{"productName":"Pkg","version":"1.0.0","identifier":"com.example.pkg","bundle":{"targets":["updater"]}}`), "pkg"); err == nil {
		t.Fatal("bundle.targets updater must be rejected")
	}
}

// bundle.license and bundle.linux.rpm are carried over for gouri build's .rpm, with the
// template, script and files paths rebased from src-tauri onto gouri.conf.json's directory.
func TestTranslateRpmConfig(t *testing.T) {
	root := t.TempDir()
	srcTauri := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(srcTauri, "tauri.conf.json"), `{
  "productName": "Pkg", "version": "1.0.0", "identifier": "com.example.pkg",
  "bundle": {
    "targets": ["rpm"], "license": "MIT",
    "linux": {
      "deb": { "desktop-template": "linux/deb.desktop" },
      "rpm": {
        "depends": ["libfoo >= 1"], "recommends": ["bar"], "provides": ["pkg-virtual"], "conflicts": ["old"], "obsoletes": ["older"],
        "release": "2", "epoch": 1, "files": { "/usr/share/pkg/extra": "linux/extra" },
        "desktopTemplate": "linux/pkg.desktop", "preInstallScript": "linux/pre.sh", "postInstallScript": "linux/post.sh",
        "pre-remove-script": "linux/preun.sh", "postRemoveScript": "linux/postun.sh",
        "compression": { "type": "zstd", "level": 10 }
      }
    }
  }
}`)
	outDir := filepath.Join(root, "gouri-backend")
	res, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: srcTauri, OutputDir: outDir, ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "bundle.") {
			t.Errorf("unexpected warning: %s", w)
		}
	}
	back, err := core.ParseConfig(res.ConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	b := back.Bundle
	if strings.Join(b.Targets, ",") != "rpm" || b.License != "MIT" || b.Linux == nil || b.Linux.Rpm == nil || b.Linux.Deb == nil {
		t.Fatalf("bundle = %+v", b)
	}
	r := b.Linux.Rpm
	if b.Linux.Deb.DesktopTemplate != "../src-tauri/linux/deb.desktop" || r.DesktopTemplate != "../src-tauri/linux/pkg.desktop" ||
		r.PreInstallScript != "../src-tauri/linux/pre.sh" || r.PostInstallScript != "../src-tauri/linux/post.sh" ||
		r.PreRemoveScript != "../src-tauri/linux/preun.sh" || r.PostRemoveScript != "../src-tauri/linux/postun.sh" ||
		r.Files["/usr/share/pkg/extra"] != "../src-tauri/linux/extra" {
		t.Fatalf("paths not rebased: %+v %+v", r, b.Linux.Deb)
	}
	if r.Release != "2" || r.Epoch != 1 || r.Depends[0] != "libfoo >= 1" || r.Recommends[0] != "bar" || r.Provides[0] != "pkg-virtual" ||
		r.Conflicts[0] != "old" || r.Obsoletes[0] != "older" || r.Compression == nil || r.Compression.Type != "zstd" || *r.Compression.Level != 10 {
		t.Fatalf("rpm = %+v", r)
	}
}

// bundle.linux.appimage (bundleMediaFramework, files) carries over; other AppImage keys
// are still reported.
func TestTranslateAppImageBundleConfig(t *testing.T) {
	cfg, confBytes, warnings, err := TranslateConfigBytesWithJSON([]byte(`{
  "productName": "Pkg", "version": "1.0.0", "identifier": "com.example.pkg",
  "bundle": { "linux": { "appimage": { "bundleMediaFramework": true, "files": { "/usr/share/pkg/readme.txt": "readme.txt" }, "bundleXdgOpen": true } } }
}`), "pkg")
	if err != nil {
		t.Fatal(err)
	}
	ai := cfg.Bundle.Linux.AppImage
	if ai == nil || !ai.BundleMediaFramework || ai.Files["/usr/share/pkg/readme.txt"] != "readme.txt" {
		t.Fatalf("bundle.linux.appimage = %+v", ai)
	}
	joined := strings.Join(warnings, "\n")
	if !strings.Contains(joined, "bundle.linux.appimage.bundleXdgOpen") || strings.Contains(joined, "bundleMediaFramework") || strings.Contains(joined, "appimage.files") {
		t.Fatalf("warnings = %v", warnings)
	}
	back, err := core.ParseConfig(confBytes)
	if err != nil || back.Bundle.Linux == nil || back.Bundle.Linux.AppImage == nil || !back.Bundle.Linux.AppImage.BundleMediaFramework {
		t.Fatalf("gouri.conf.json round trip: %v %+v", err, back.Bundle.Linux)
	}
}

func TestTranslateDebConfig(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(src, "tauri.conf.json"), `{"bundle":{"linux":{"deb":{
        "depends":["extra"],"provides":["viewer"],"replaces":["old"],"conflicts":["other"],
        "files":{"/usr/share/metainfo/viewer.xml":"package/viewer.xml","usr/bin/helper":"bin/helper"},
        "changelog":"notes","pre-install-script":"before","postInstallScript":"after",
        "preRemoveScript":"about-to-remove","post-remove-script":"removed"
    }}}}`)
	translated, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: src, OutputDir: filepath.Join(root, "generated")})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(translated.Warnings, "\n"), "bundle.linux.deb") {
		t.Fatal(translated.Warnings)
	}
	got, err := core.ParseConfig(translated.ConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	want := &core.DebConfig{
		Depends: []string{"extra"}, Provides: []string{"viewer"}, Replaces: []string{"old"}, Conflicts: []string{"other"},
		Files:     map[string]string{"/usr/share/metainfo/viewer.xml": "../src-tauri/package/viewer.xml", "usr/bin/helper": "../src-tauri/bin/helper"},
		Changelog: "../src-tauri/notes", PreInstallScript: "../src-tauri/before", PostInstallScript: "../src-tauri/after",
		PreRemoveScript: "../src-tauri/about-to-remove", PostRemoveScript: "../src-tauri/removed",
	}
	if got.Bundle.Linux == nil || !reflect.DeepEqual(got.Bundle.Linux.Deb, want) {
		t.Fatalf("converted config:\n%s", translated.ConfigJSON)
	}
}

func TestBundleActivationFromTauri(t *testing.T) {
	for _, tt := range []struct {
		raw     string
		active  bool
		targets core.BundleTargets
	}{
		{`{"active":true}`, true, nil},
		{`{"active":true,"targets":[]}`, true, core.BundleTargets{}},
		{`{"active":false,"targets":"all"}`, false, core.BundleTargets{"all"}},
		{`{"targets":"deb"}`, false, core.BundleTargets{"deb"}},
		{`{"createUpdaterArtifacts":true}`, false, nil},
	} {
		_, raw, warnings, err := TranslateConfigBytesWithJSON([]byte(`{"bundle":`+tt.raw+`}`), "viewer")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.Join(warnings, "\n"), "bundle.active") {
			t.Errorf("unexpected warning %v", warnings)
		}
		got, err := core.ParseConfig(raw)
		if err != nil {
			t.Fatal(err)
		}
		b := got.Bundle
		if b.Active == nil || *b.Active != tt.active || !reflect.DeepEqual(b.Targets, tt.targets) {
			t.Errorf("%s: %s", tt.raw, raw)
		}
	}
}

func TestTauriBundleMapKeysAreData(t *testing.T) {
	// These two different destinations are also spellings of one Tauri field.
	// Only structured values inside a WiX language map accept field aliases.
	for _, tc := range []struct{ name, bundle string }{
		{"linux", `"linux":{"pacman":{"files":{"icon-path":"one","iconPath":"two"}}}`},
		{"windows", `"windows":{"wix":{"language":{"icon-path":{"locale-path":"one.wxl"},"iconPath":{"localePath":"two.wxl"}}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(`{"productName":"Demo","version":"1.2.3","identifier":"org.example.demo","app":{"windows":[{}]},"bundle":{` + tc.bundle + `}}`)
			_, data, warnings, err := TranslateConfigBytesWithJSON(raw, "Demo")
			if err != nil || len(warnings) > 0 {
				t.Fatalf("translate: %v, %v", err, warnings)
			}
			var cfg core.Config
			if err := json.Unmarshal(data, &cfg); err != nil {
				t.Fatal(err)
			}
			if tc.name == "linux" {
				if got := cfg.Bundle.Linux.Pacman.Files; !reflect.DeepEqual(got, map[string]string{"icon-path": "one", "iconPath": "two"}) {
					t.Fatalf("destinations: %v", got)
				}
			} else {
				want := []core.WixLanguageEntry{{Language: "icon-path", LocalePath: "one.wxl"}, {Language: "iconPath", LocalePath: "two.wxl"}}
				if got := cfg.Bundle.Windows.Wix.Language.Entries(); !slices.Equal(got, want) {
					t.Fatalf("languages: %v", got)
				}
			}
		})
	}
}

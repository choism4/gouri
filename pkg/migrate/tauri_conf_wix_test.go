package migrate

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestTranslateWixConfigRebasesPaths(t *testing.T) {
	root := t.TempDir()
	srcTauri := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(root, "package.json"), `{"name":"web"}`)
	writeFile(t, filepath.Join(srcTauri, "src", "main.rs"), "fn main() {}\n")
	writeFile(t, filepath.Join(srcTauri, "tauri.conf.json"), `{
  "productName": "Wix", "version": "1.0.0", "identifier": "com.example.wix",
  "build": { "frontendDist": "../dist" },
  "app": { "windows": [{ "title": "Wix" }] },
  "bundle": {
    "licenseFile": "LICENSE.rtf",
    "windows": {
      "allowDowngrades": false,
      "minimumWebview2Version": "110.0.1531.0",
      "webviewInstallMode": { "type": "offlineInstaller", "silent": true },
      "wix": {
        "upgradeCode": "2F5C1A9E-0B1D-4C7E-9F3A-6D8E2B4C1A70",
        "version": "1.0.0.5",
        "language": { "en-US": {}, "ko-KR": { "locale-path": "wix/ko.wxl" } },
        "template": "wix/main.wxs", "fragmentPaths": ["wix/extra.wxs"],
        "componentRefs": ["Extra"], "featureRefs": ["F"], "componentGroupRefs": ["G"], "featureGroupRefs": ["FG"], "mergeRefs": ["M"],
        "enableElevatedUpdateTask": true, "bannerPath": "wix/banner.bmp", "dialogImagePath": "wix/dialog.bmp", "fipsCompliant": true
      }
    }
  }
}`)
	outDir := filepath.Join(root, "apps", "desktop")
	rep, err := Run(Options{SourcePath: root, OutputDir: outDir, NoCompat: true, EmitMain: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range rep.Warnings {
		if strings.Contains(w, "bundle.") {
			t.Errorf("unexpected warning: %s", w)
		}
	}
	b := rep.Config.Bundle
	if b.LicenseFile != "../../src-tauri/LICENSE.rtf" {
		t.Errorf("licenseFile = %q", b.LicenseFile)
	}
	w := b.Windows
	if w == nil || w.Wix == nil || w.AllowDowngrades == nil || *w.AllowDowngrades || w.MinimumWebview2Version != "110.0.1531.0" ||
		w.WebviewInstallMode == nil || w.WebviewInstallMode.Type != core.WebviewInstallOfflineInstaller {
		t.Fatalf("bundle.windows = %+v", w)
	}
	x := w.Wix
	if x.UpgradeCode != "2F5C1A9E-0B1D-4C7E-9F3A-6D8E2B4C1A70" || x.Version != "1.0.0.5" || x.Template != "../../src-tauri/wix/main.wxs" ||
		strings.Join(x.FragmentPaths, ",") != "../../src-tauri/wix/extra.wxs" || x.BannerPath != "../../src-tauri/wix/banner.bmp" ||
		x.DialogImagePath != "../../src-tauri/wix/dialog.bmp" || !x.EnableElevatedUpdateTask || !x.FipsCompliant ||
		strings.Join(x.ComponentRefs, ",") != "Extra" || strings.Join(x.FeatureRefs, ",") != "F" || strings.Join(x.ComponentGroupRefs, ",") != "G" ||
		strings.Join(x.FeatureGroupRefs, ",") != "FG" || strings.Join(x.MergeRefs, ",") != "M" {
		t.Errorf("bundle.windows.wix = %+v", x)
	}
	var langs []string
	for _, e := range x.Language.Entries() {
		langs = append(langs, e.Language+"="+e.LocalePath)
	}
	if strings.Join(langs, ",") != "en-US=,ko-KR=../../src-tauri/wix/ko.wxl" {
		t.Errorf("wix.language = %v", langs)
	}
	back, err := core.LoadConfig(filepath.Join(outDir, core.ConfigFileName))
	if err != nil {
		t.Fatalf("emitted config does not load: %v", err)
	}
	if e := back.Bundle.Windows.Wix.Language.Entries(); len(e) != 2 || e[1].LocalePath != "../../src-tauri/wix/ko.wxl" {
		t.Errorf("wix.language after a gouri.conf.json round trip = %+v", e)
	}
}

// SPDX-License-Identifier: Apache-2.0 OR MIT

package mobilecli

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauricli/mobile/ios"
	"github.com/choism4/gouri/pkg/migrate"
)

// The same Tauri config must produce the same mobile build settings before
// and after gouri migrate, including per-target overrides and rebased paths.
func TestMigratedMobileBundles(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src-tauri")
	dst := filepath.Join(root, "backend")
	write := func(dir, name, body string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(src, "tauri.conf.json", `{
  "productName":"Notes","identifier":"org.example.notes","version":"1.2.3",
  "bundle":{
   "fileAssociations":[{"ext":["notes"],"name":"Notes","contentTypes":["org.example.note"]}],
   "android":{"min-sdk-version":25,"versionCode":100,"debug-application-id-suffix":".debug","auto-increment-version-code":true},
   "iOS":{"template":"xcode/template.yml","frameworks":["MapKit","UIKit.framework","vendor/Kit.xcframework","libExample.a"],
    "minimum-system-version":"16.0","development-team":"TESTTEAM","info-plist":"xcode/Custom.plist"}
  }
 }`)
	write(src, "tauri.ios.conf.json5", `{"bundle":{"iOS":{"bundle-version":"82",},},}`)
	write(src, "Tauri.android.toml", "[bundle.android]\nversionCode = 200\nauto-increment-version-code = false\n")
	for _, file := range []string{"Info.plist", "Info.ios.plist", "xcode/Custom.plist", "xcode/template.yml"} {
		write(src, file, "")
	}
	write(root, "xcode/template.yml", "name: frontend")
	migrateResult, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{SrcTauriDir: src, OutputDir: dst, FrontendDir: root, ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	write(dst, "gouri.conf.json", string(migrateResult.ConfigJSON))
	if len(migrateResult.PlatformOverlays) != 2 {
		t.Fatalf("missing overlays: %v", migrateResult.PlatformOverlays)
	}
	for name, data := range migrateResult.PlatformOverlays {
		write(dst, name, string(data))
	}
	get := func(dir, target string, cfg ...string) *project {
		t.Helper()
		p, err := load(dir, target, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := get(dst, "android")
	android := a.androidConfig().Bundle.Android
	if !reflect.DeepEqual(android, get(src, "android").androidConfig().Bundle.Android) ||
		android.VersionCode == nil ||
		*android.VersionCode != 200 ||
		android.MinSDKVersion != 25 ||
		android.AutoIncrementVersionCode ||
		android.DebugApplicationIDSuffix == nil || *android.DebugApplicationIDSuffix != ".debug" {
		t.Fatalf("Android settings %#v", android)
	}
	if err := a.initAndroid(io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	for file, parts := range map[string][]string{
		"build.gradle.kts": {"minSdk = 25", `applicationIdSuffix = ".debug"`},
		"tauri.properties": {"tauri.android.versionName=1.2.3", "tauri.android.versionCode=200"},
	} {
		raw, err := os.ReadFile(filepath.Join(dst, "gen", "android", "app", file))
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range parts {
			if !strings.Contains(string(raw), part) {
				t.Errorf("%s missing %q", file, part)
			}
		}
	}
	override := get(dst, "android", `{"bundle":{"android":{"versionCode":300,"debugApplicationIdSuffix":null}}}`)
	if cfg := override.androidConfig().Bundle.Android; cfg.VersionCode == nil || *cfg.VersionCode != 300 || cfg.DebugApplicationIDSuffix != nil {
		t.Errorf("CLI patch %#v", cfg)
	}
	for _, dir := range []string{src, dst} {
		p := get(dir, "ios")
		build, err := p.iosBuildDeps(io.Discard, io.Discard, nil, iosHooks{})
		if err != nil {
			t.Fatal(err)
		}
		dev, err := p.iosDevTauriConfig()
		if err != nil {
			t.Fatal(err)
		}
		cfg := build.TauriConfig.Bundle.IOS
		templateDir := src
		if dir == dst {
			templateDir = root
		}
		if !reflect.DeepEqual(dev.Bundle.IOS, cfg) || dev.Raw.Identifier != p.Identifier || dev.Raw.ProductName == nil || *dev.Raw.ProductName != p.ProductName {
			t.Fatalf("%s: dev and build disagree: %#v, %#v", dir, dev, cfg)
		}
		checkString := func(name string, got *string, want string) {
			t.Helper()
			if got == nil {
				t.Errorf("missing %s", name)
			} else if *got != want {
				t.Errorf("%s = %q, want %q", name, *got, want)
			}
		}
		checkString("minimumSystemVersion", cfg.MinimumSystemVersion, "16.0")
		checkString("bundleVersion", cfg.BundleVersion, "82")
		checkString("developmentTeam", cfg.DevelopmentTeam, "TESTTEAM")
		checkString("template", cfg.Template, filepath.Join(templateDir, "xcode", "template.yml"))
		if len(cfg.Frameworks) != 4 || !slices.Equal(cfg.Frameworks[:2], []string{"MapKit", "UIKit.framework"}) ||
			filepath.Join(dir, cfg.Frameworks[2]) != filepath.Join(src, "vendor", "Kit.xcframework") ||
			filepath.Join(dir, cfg.Frameworks[3]) != filepath.Join(src, "libExample.a") {
			t.Fatalf("frameworks %v", cfg.Frameworks)
		}
		if !reflect.DeepEqual(build.PlistInputs, dev.PlistInputs) || dev.FileAssociationsPlist["CFBundleDocumentTypes"] == nil {
			t.Fatal("iOS plist inputs differ between build and dev")
		}
		want := []string{"generated", filepath.Join(src, "Info.plist"), filepath.Join(src, "Info.ios.plist"), filepath.Join(src, "xcode", "Custom.plist")}
		if paths := ios.SourcePlistPaths("generated", dir, dev, nil); !slices.Equal(paths, want) {
			t.Errorf("paths %v, want %v", paths, want)
		}
	}
}

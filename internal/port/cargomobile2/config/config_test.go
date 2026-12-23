// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/cargomobile2/android"
	applecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }
func u32Ptr(u uint32) *uint32 { return &u }

func TestDiscoverLoadWriteAndMetadata(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := Raw{}
	raw.App.Name = "demo"
	raw.App.Identifier = "com.example.demo"
	if err := raw.Write(root); err != nil {
		t.Fatal(err)
	}
	foundRoot, ok, err := DiscoverRoot(nested)
	if err != nil || !ok {
		t.Fatalf("DiscoverRoot = %q ok=%v err=%v", foundRoot, ok, err)
	}
	cfg, origin, err := LoadOrGen(nested, func() (Raw, error) {
		t.Fatal("should load existing mobile.toml, not generate")
		return Raw{}, nil
	})
	if err != nil || origin.FreshlyMinted() {
		t.Fatalf("LoadOrGen origin=%v err=%v", origin, err)
	}
	if cfg.App.Name() != "demo" || cfg.App.Identifier() != "com.example.demo" {
		t.Fatalf("unexpected app: %+v", cfg.App)
	}
	cargoTOML := strings.Join([]string{
		"[package]",
		`name = "demo"`,
		`version = "0.1.0"`,
		"[package.metadata.cargo-android]",
		"supported = false",
		"no-default-features = true",
		"vulkan-validation = false",
		`app-activity-name = ".Main"`,
		`app-theme-parent = "Theme.App"`,
		`cargo-args = ["--locked"]`,
		`features = ["f1"]`,
		`app-sources = ["src/a"]`,
		`app-plugins = ["p1"]`,
		`project-dependencies = ["pd1"]`,
		`app-dependencies = ["ad1"]`,
		`app-dependencies-platform = ["adp1"]`,
		`app-permissions = ["INTERNET"]`,
		"[package.metadata.cargo-apple]",
		"supported = true",
		"[package.metadata.cargo-apple.ios]",
		"no-default-features = true",
		`cargo-args = ["--ios"]`,
		`features = ["if1"]`,
		`libraries = ["z"]`,
		`frameworks = ["UIKit"]`,
		`valid-archs = ["arm64"]`,
		`vendor-frameworks = ["VF.framework"]`,
		`vendor-sdks = ["VSDK"]`,
		`asset-catalogs = ["Assets.xcassets"]`,
		`pod-options = ["--repo-update"]`,
		`additional-targets = ["ext"]`,
		`command-line-arguments = ["--flag"]`,
		"[package.metadata.cargo-apple.macos]",
		"no-default-features = true",
		`frameworks = ["AppKit"]`,
		`features = ["mf1"]`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(root, "Cargo.toml"), []byte(cargoTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	meta, err := LoadMetadata(root)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Android.Supported || !meta.Android.NoDefaultFeatures || meta.Android.VulkanValidation == nil || *meta.Android.VulkanValidation ||
		meta.Android.AppActivityName == nil || *meta.Android.AppActivityName != ".Main" ||
		meta.Android.AppThemeParent == nil || *meta.Android.AppThemeParent != "Theme.App" ||
		!reflect.DeepEqual(meta.Android.CargoArgs, []string{"--locked"}) ||
		!reflect.DeepEqual(meta.Android.Features, []string{"f1"}) ||
		!reflect.DeepEqual(meta.Android.AppSources, []string{"src/a"}) ||
		!reflect.DeepEqual(meta.Android.AppPlugins, []string{"p1"}) ||
		!reflect.DeepEqual(meta.Android.ProjectDependencies, []string{"pd1"}) ||
		!reflect.DeepEqual(meta.Android.AppDependencies, []string{"ad1"}) ||
		!reflect.DeepEqual(meta.Android.AppDependenciesPlatform, []string{"adp1"}) ||
		!reflect.DeepEqual(meta.Android.AppPermissions, []string{"INTERNET"}) {
		t.Fatalf("unexpected android metadata: %+v", meta.Android)
	}
	if !meta.Apple.Supported || !meta.Apple.IOS.NoDefaultFeatures ||
		!reflect.DeepEqual(meta.Apple.IOS.CargoArgs, []string{"--ios"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.Features, []string{"if1"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.Libraries, []string{"z"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.Frameworks, []string{"UIKit"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.ValidArchs, []string{"arm64"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.VendorFrameworks, []string{"VF.framework"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.VendorSDKs, []string{"VSDK"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.AssetCatalogs, []string{"Assets.xcassets"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.PodOptions, []string{"--repo-update"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.AdditionalTargets, []string{"ext"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.CommandLineArguments, []string{"--flag"}) ||
		!meta.Apple.MacOS.NoDefaultFeatures ||
		!reflect.DeepEqual(meta.Apple.MacOS.Frameworks, []string{"AppKit"}) ||
		!reflect.DeepEqual(meta.Apple.MacOS.Features, []string{"mf1"}) {
		t.Fatalf("unexpected apple metadata: %+v", meta.Apple)
	}
	bike := cfg.BuildABike(nil)
	got, err := bike.Render("{{app.name}}:{{app.identifier}}", nil)
	if err != nil || got != "demo:com.example.demo" {
		t.Fatalf("BuildABike render = %q err %v", got, err)
	}
}

func TestRawAllKeysRoundTripAndStrictTOML(t *testing.T) {
	root := t.TempDir()
	orig := Raw{
		App: rawApp(),
		Apple: &applecfg.Raw{
			DevelopmentTeam:        strPtr("TEAM1"),
			ProjectDir:             strPtr("gen/ios"),
			IOSNoDefaultFeatures:   boolPtr(true),
			IOSFeatures:            []string{"a", "b"},
			MacOSNoDefaultFeatures: boolPtr(false),
			MacOSFeatures:          []string{"c"},
			BundleVersion:          strPtr("1.2.3.4"),
			BundleVersionShort:     strPtr("1.2.3"),
			IOSVersion:             strPtr("15.0"),
			MacOSVersion:           strPtr("13.0"),
			UseLegacyBuildSystem:   boolPtr(false),
			EnableBitcode:          boolPtr(true),
			ExportOptionsPlistPath: strPtr("Export.plist"),
		},
		Android: &android.Raw{
			MinSDKVersion:     u32Ptr(26),
			ProjectDir:        strPtr("gen/and"),
			NoDefaultFeatures: boolPtr(true),
			Features:          []string{"x"},
			LogcatFilterSpecs: []string{"*:S"},
		},
	}
	if err := orig.Write(root); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, FileName()))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `\a`) {
		t.Fatalf("Write emitted invalid TOML escape \\a: %s", string(data))
	}
	parsed, err := ParseRawTOML(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(parsed, orig) {
		t.Fatalf("roundtrip mismatch:\ngot:  %+v\nwant: %+v", parsed, orig)
	}
	// Strict bool check: `no-default-features = 1` must fail.
	if _, err := ParseRawTOML("[app]\nname=\"a\"\nidentifier=\"com.a.b\"\n[android]\nno-default-features = 1\n"); err == nil {
		t.Fatal("expected strict bool error for 1")
	}
	// Control character \a must be emitted as \u0007 (valid TOML), never \a.
	if q := quoteTOMLString("bell\a"); q != `"bell\u0007"` {
		t.Fatalf("quoteTOMLString bell = %q", q)
	}
	// LoadOrGen writes mobile.toml when freshly minted.
	freshDir := t.TempDir()
	_, origin, err := LoadOrGen(freshDir, func() (Raw, error) {
		r := Raw{}
		r.App.Name = "fresh"
		r.App.Identifier = "com.example.fresh"
		return r, nil
	})
	if err != nil || !origin.FreshlyMinted() {
		t.Fatalf("LoadOrGen fresh origin=%v err=%v", origin, err)
	}
	if _, err := os.Stat(filepath.Join(freshDir, FileName())); err != nil {
		t.Fatalf("LoadOrGen must write %s: %v", FileName(), err)
	}
}

func rawApp() app.Raw {
	return app.Raw{
		Name:         "demo",
		LibName:      strPtr("demo_lib"),
		StylizedName: strPtr("Demo"),
		Identifier:   "com.example.demo",
		AssetDir:     strPtr("res"),
		TemplatePack: strPtr("bevy"),
	}
}

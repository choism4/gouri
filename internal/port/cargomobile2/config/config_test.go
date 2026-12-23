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
	cfg, origin, err := LoadOrGenForOS(nested, func() (Raw, error) {
		t.Fatal("should load existing mobile.toml, not generate")
		return Raw{}, nil
	}, "linux")
	if err != nil || origin.FreshlyMinted() {
		t.Fatalf("LoadOrGen origin=%v err=%v", origin, err)
	}
	if cfg.App.Name() != "demo" || cfg.App.Identifier() != "com.example.demo" {
		t.Fatalf("unexpected app: %+v", cfg.App)
	}
	// On macOS, missing [apple] returns "`apple.development-team` must be specified".
	if _, _, err := LoadOrGenForOS(nested, nil, "darwin"); err == nil || !strings.Contains(err.Error(), "`apple.development-team` must be specified") {
		t.Fatalf("darwin missing [apple] err = %v", err)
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
		`app-sources = ["src/a", "a,b"]`,
		`app-plugins = ["p1"]`,
		`project-dependencies = ["pd1"]`,
		`app-dependencies = ["ad1"]`,
		`app-dependencies-platform = ["adp1"]`,
		`app-permissions = ["INTERNET"]`,
		`asset-packs = [{ name = "p", delivery_type = "install-time" }]`,
		`env-vars = { FOO = "bar" }`,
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
		`pods = [{ name = "Alamofire", version = "5.0" }]`,
		`pod-options = ["--repo-update"]`,
		`additional-targets = ["ext"]`,
		`pre-build-scripts = [{ name = "pre", script = "echo hi", show-env-vars = true }]`,
		`post-compile-scripts = [{ name = "pc", path = "pc.sh" }]`,
		`post-build-scripts = [{ name = "pb", shell = "/bin/sh" }]`,
		`command-line-arguments = ["--flag"]`,
		"[package.metadata.cargo-apple.macos]",
		"no-default-features = true",
		`frameworks = ["AppKit"]`,
		`features = ["mf1"]`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(root, "Cargo.toml"), []byte(cargoTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	meta, err := LoadMetadataForOS(root, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	if meta.Android.Supported || !meta.Android.NoDefaultFeatures || meta.Android.VulkanValidation == nil || *meta.Android.VulkanValidation ||
		meta.Android.AppActivityName == nil || *meta.Android.AppActivityName != ".Main" ||
		meta.Android.AppThemeParent == nil || *meta.Android.AppThemeParent != "Theme.App" ||
		!reflect.DeepEqual(meta.Android.CargoArgs, []string{"--locked"}) ||
		!reflect.DeepEqual(meta.Android.Features, []string{"f1"}) ||
		!reflect.DeepEqual(meta.Android.AppSources, []string{"src/a", "a,b"}) ||
		len(meta.Android.AssetPacks) != 1 || meta.Android.AssetPacks[0].Name != "p" ||
		meta.Android.EnvVars["FOO"] != "bar" ||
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
		len(meta.Apple.IOS.Pods) != 1 || meta.Apple.IOS.Pods[0].Name != "Alamofire" ||
		len(meta.Apple.IOS.PreBuildScripts) != 1 ||
		len(meta.Apple.IOS.PostCompileScripts) != 1 ||
		len(meta.Apple.IOS.PostBuildScripts) != 1 ||
		!reflect.DeepEqual(meta.Apple.IOS.PodOptions, []string{"--repo-update"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.AdditionalTargets, []string{"ext"}) ||
		!reflect.DeepEqual(meta.Apple.IOS.CommandLineArguments, []string{"--flag"}) ||
		!meta.Apple.MacOS.NoDefaultFeatures ||
		!reflect.DeepEqual(meta.Apple.MacOS.Frameworks, []string{"AppKit"}) ||
		!reflect.DeepEqual(meta.Apple.MacOS.Features, []string{"mf1"}) {
		t.Fatalf("unexpected apple metadata: %+v", meta.Apple)
	}
	// Apple metadata supported = false must override the seeded true default.
	appleOff := filepath.Join(t.TempDir())
	if err := os.WriteFile(filepath.Join(appleOff, "Cargo.toml"), []byte("[package]\nname=\"d\"\nversion=\"0.1.0\"\n[package.metadata.cargo-apple]\nsupported = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	offMeta, err := LoadMetadataForOS(appleOff, "darwin")
	if err != nil || offMeta.Apple.Supported || !offMeta.Android.Supported {
		t.Fatalf("expected apple.supported=false android.supported=true, got apple=%v android=%v err=%v", offMeta.Apple.Supported, offMeta.Android.Supported, err)
	}
	// Positional tuple forms for pods and asset-packs work like Cargo/serde,
	// and non-macOS hosts drop [package.metadata.cargo-apple] before typed decoding.
	tupleDir := t.TempDir()
	tupleCargo := strings.Join([]string{
		"[package]",
		`name = "game"`,
		`version = "0.1.0"`,
		"[package.metadata.cargo-android]",
		`asset-packs = [["levels", "on-demand"]]`,
		"[package.metadata.cargo-apple.ios]",
		`pods = [["RealmSwift", "10.0"]]`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(tupleDir, "Cargo.toml"), []byte(tupleCargo), 0o644); err != nil {
		t.Fatal(err)
	}
	tm, err := LoadMetadataForOS(tupleDir, "darwin")
	if err != nil || len(tm.Android.AssetPacks) != 1 || tm.Android.AssetPacks[0].Name != "levels" || tm.Android.AssetPacks[0].DeliveryType != "on-demand" ||
		len(tm.Apple.IOS.Pods) != 1 || tm.Apple.IOS.Pods[0].Name != "RealmSwift" || tm.Apple.IOS.Pods[0].Version == nil || *tm.Apple.IOS.Pods[0].Version != "10.0" {
		t.Fatalf("tuple Cargo.toml metadata = %+v err %v", tm, err)
	}
	// Positional pod with length 1 must fail like serde ("invalid length 1, expected struct Pod with 2 elements");
	// named table {name="Short"} stays valid with nil version, and >2 positions stay ignored.
	shortPosDir := t.TempDir()
	shortPosCargo := "[package]\nname = \"game\"\nversion = \"0.1.0\"\n[package.metadata.cargo-apple.macos]\npods = [[\"Short\"]]\n"
	if err := os.WriteFile(filepath.Join(shortPosDir, "Cargo.toml"), []byte(shortPosCargo), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMetadataForOS(shortPosDir, "darwin"); err == nil || !strings.Contains(err.Error(), "invalid length 1, expected struct Pod with 2 elements") {
		t.Fatalf("expected invalid length 1 error for positional pod, got %v", err)
	}
	podEdgeDir := t.TempDir()
	podEdgeCargo := "[package]\nname = \"game\"\nversion = \"0.1.0\"\n[package.metadata.cargo-apple.macos]\npods = [{ name = \"Short\" }, [\"Extra\", \"1.0\", \"ignored\"]]\n"
	if err := os.WriteFile(filepath.Join(podEdgeDir, "Cargo.toml"), []byte(podEdgeCargo), 0o644); err != nil {
		t.Fatal(err)
	}
	pm, err := LoadMetadataForOS(podEdgeDir, "darwin")
	if err != nil || len(pm.Apple.MacOS.Pods) != 2 ||
		pm.Apple.MacOS.Pods[0].Name != "Short" || pm.Apple.MacOS.Pods[0].Version != nil ||
		pm.Apple.MacOS.Pods[1].Name != "Extra" || pm.Apple.MacOS.Pods[1].Version == nil || *pm.Apple.MacOS.Pods[1].Version != "1.0" {
		t.Fatalf("edge pods metadata = %+v err %v", pm, err)
	}
	badAppleDir := t.TempDir()
	badAppleCargo := strings.Join([]string{
		"[package]",
		`name = "game"`,
		`version = "0.1.0"`,
		"[package.metadata.cargo-apple]",
		"supported = 1",
		"[package.metadata.cargo-android]",
		`asset-packs = [["levels", "on-demand"]]`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(badAppleDir, "Cargo.toml"), []byte(badAppleCargo), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, goos := range []string{"linux", "windows"} {
		nm, err := LoadMetadataForOS(badAppleDir, goos)
		if err != nil || !nm.Apple.Supported || len(nm.Android.AssetPacks) != 1 {
			t.Fatalf("%s must ignore [package.metadata.cargo-apple]: meta=%+v err=%v", goos, nm, err)
		}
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
			PlistPairs:             []applecfg.PListPair{{Key: "K", Value: applecfg.PlistString("V")}},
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
	parsed, err := ParseRawTOMLForOS(string(data), "darwin")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(parsed, orig) {
		t.Fatalf("roundtrip mismatch:\ngot:  %+v\nwant: %+v", parsed, orig)
	}
	// On Linux and Windows, bad [apple] tables must be ignored (matches #[cfg(target_os = "macos")]).
	for _, goos := range []string{"linux", "windows"} {
		for _, appleBody := range []string{
			`development-team = ""`,
			`project-dir = "../up"`,
			`development-team = 1`,
			`development-team = "TEAM1"`,
		} {
			doc := "[app]\nname=\"demo\"\nidentifier=\"com.example.demo\"\n[apple]\n" + appleBody + "\n"
			r, err := ParseRawTOMLForOS(doc, goos)
			if err != nil {
				t.Fatalf("%s must ignore [apple] (%s), got err: %v", goos, appleBody, err)
			}
			cfg, err := FromRawForOS(t.TempDir(), r, goos)
			if err != nil || cfg.Apple != nil {
				t.Fatalf("%s FromRawForOS must leave Apple nil (%s): apple=%v err=%v", goos, appleBody, cfg.Apple, err)
			}
			// Also test populated Raw passed directly to FromRawForOS (kills `|| raw.Apple != nil`).
			populated := Raw{App: rawApp(), Apple: &applecfg.Raw{DevelopmentTeam: strPtr("")}}
			pcfg, err := FromRawForOS(t.TempDir(), populated, goos)
			if err != nil || pcfg.Apple != nil {
				t.Fatalf("%s FromRawForOS with populated Apple must ignore it: apple=%v err=%v", goos, pcfg.Apple, err)
			}
		}
	}
	// Strict bool check: `no-default-features = 1` must fail.
	if _, err := ParseRawTOML("[app]\nname=\"a\"\nidentifier=\"com.a.b\"\n[android]\nno-default-features = 1\n"); err == nil {
		t.Fatal("expected strict bool error for 1")
	}
	// Duplicate keys and inline tables.
	if _, err := ParseRawTOML("[app]\nname=\"a\"\nname=\"b\"\nidentifier=\"com.a.b\"\n"); err == nil {
		t.Fatal("expected duplicate key error")
	}
	if _, err := ParseRawTOML("app = { name = \"d\", identifier = \"com.a.b\" }\n"); err != nil {
		t.Fatalf("inline table app failed: %v", err)
	}
	// Control character \a must be emitted as \u0007 (valid TOML), never \a.
	bellRaw := Raw{App: rawApp()}
	bell := "bell\a"
	bellRaw.App.StylizedName = &bell
	doc, err := MarshalRawTOML(bellRaw)
	if err != nil || strings.Contains(doc, `\a`) || !strings.Contains(doc, `\u0007`) {
		t.Fatalf("MarshalRawTOML bell = %q err %v", doc, err)
	}
	// LoadOrGen writes mobile.toml when freshly minted (with Apple config so it passes on macOS too).
	freshDir := t.TempDir()
	_, origin, err := LoadOrGen(freshDir, func() (Raw, error) {
		r := Raw{
			Apple: &applecfg.Raw{DevelopmentTeam: strPtr("TEAM123")},
		}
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
	// On macOS, LoadOrGenForOS without [apple] fails requiring apple.development-team.
	freshMac := t.TempDir()
	if _, _, err := LoadOrGenForOS(freshMac, func() (Raw, error) {
		r := Raw{}
		r.App.Name = "fresh"
		r.App.Identifier = "com.example.fresh"
		return r, nil
	}, "darwin"); err == nil || !strings.Contains(err.Error(), "`apple.development-team` must be specified") {
		t.Fatalf("LoadOrGenForOS darwin without [apple] err = %v", err)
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

func TestApplePlistPairsRecursiveAndNestedDict(t *testing.T) {
	src := strings.Join([]string{
		"[app]",
		`name = "demo"`,
		`identifier = "com.example.demo"`,
		"[apple]",
		`development-team = "TEAM1"`,
		"plist-pairs = [",
		`  { key = "flag", value = true },`,
		`  { key = "arr", value = ["a", false, { dictionary = [{ key = "inner", value = "val" }] }] },`,
		`  { key = "dict", value = { dictionary = [`,
		`    { key = "sub", value = { dictionary = [{ key = "b", value = true }] } },`,
		`    { key = "list", value = ["x", "y"] },`,
		`  ] } },`,
		"]",
	}, "\n") + "\n"
	parsed, err := ParseRawTOMLForOS(src, "darwin")
	if err != nil {
		t.Fatalf("ParseRawTOML nested plist failed: %v", err)
	}
	if parsed.Apple == nil || len(parsed.Apple.PlistPairs) != 3 {
		t.Fatalf("unexpected plist-pairs: %+v", parsed.Apple)
	}
	// Array/tuple form of PListPair (`[["K", "V"]]`) works like serde.
	tupleDoc := "[app]\nname=\"d\"\nidentifier=\"com.a.b\"\n[apple]\ndevelopment-team=\"T\"\nplist-pairs = [[\"K\", \"V\"]]\n"
	tupleParsed, err := ParseRawTOMLForOS(tupleDoc, "darwin")
	if err != nil || len(tupleParsed.Apple.PlistPairs) != 1 || tupleParsed.Apple.PlistPairs[0].Key != "K" || tupleParsed.Apple.PlistPairs[0].Value != applecfg.PlistString("V") {
		t.Fatalf("tuple plist-pairs = %+v err %v", tupleParsed.Apple, err)
	}
	// Verify custom nested dictionary string serialization (matches apple/config/raw.rs).
	cfg, err := FromRawForOS(t.TempDir(), parsed, "darwin")
	if err != nil {
		t.Fatalf("FromRawForOS failed: %v", err)
	}
	data, err := cfg.Apple.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON failed: %v", err)
	}
	got := string(data)
	for _, want := range []string{
		`"key":"flag","value":true`,
		`"value":["a",false,"{inner: val}"]`,
		`"value":"{sub: {b: true},list: [x,y]}"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("JSON missing %s in %s", want, got)
		}
	}
	// Verify upstream TOML Serialize quirk: PlistDictionary serializes as a
	// formatted string "{k: v,...}" (matching src/apple/config/raw.rs), which
	// re-parses as PlistString rather than PlistDictionary.
	tomlDoc, err := MarshalRawTOML(parsed)
	if err != nil {
		t.Fatalf("MarshalRawTOML nested plist failed: %v", err)
	}
	for _, want := range []string{
		`value = ["a", false, "{inner: val}"]`,
		`value = "{sub: {b: true},list: [x,y]}"`,
	} {
		if !strings.Contains(tomlDoc, want) {
			t.Fatalf("MarshalRawTOML missing %s in:\n%s", want, tomlDoc)
		}
	}
	reParsed, err := ParseRawTOMLForOS(tomlDoc, "darwin")
	if err != nil {
		t.Fatalf("re-parsing serialized plist TOML failed: %v", err)
	}
	if _, ok := reParsed.Apple.PlistPairs[2].Value.(applecfg.PlistString); !ok {
		t.Fatalf("expected re-parsed PlistDictionary string quirk to decode as PlistString, got %T", reParsed.Apple.PlistPairs[2].Value)
	}
	// Invalid nested plist variants must be rejected.
	invalid := []string{
		`{ key = "bad_int", value = 42 }`,
		`{ key = "bad_nested", value = ["ok", 1] }`,
		`{ key = "bad_dict_key", value = { other = "x" } }`,
		`{ key = "bad_dict_type", value = { dictionary = "nope" } }`,
		`{ key = "bad_pair_missing_val", value = { dictionary = [{ key = "k" }] } }`,
		`{ key = "bad_pair_missing_key", value = { dictionary = [{ value = "v" }] } }`,
		`{ key = "bad_pair_key_type", value = { dictionary = [{ key = 1, value = "v" }] } }`,
		`{ key = "bad_pair_shape", value = { dictionary = ["nope"] } }`,
	}
	for _, pair := range invalid {
		doc := "[app]\nname=\"d\"\nidentifier=\"com.a.b\"\n[apple]\ndevelopment-team=\"T\"\nplist-pairs = [" + pair + "]\n"
		if _, err := ParseRawTOMLForOS(doc, "darwin"); err == nil {
			t.Fatalf("expected error for invalid plist pair %s", pair)
		}
	}
}

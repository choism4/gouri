// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Upstream unit tests translated from tauri-utils 2.10.4 src/config.rs:4157-5518
// and src/platform.rs:417-462, plus parse.rs, json5, and RFC 7396 merge tests.

package tauriutils

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAndroidProtocolHostname(t *testing.T) {
	const key = "androidTauriProtocolHostname"
	for _, tc := range []struct{ input, wantErr string }{
		{"app.example.com", ""},
		{"a-b.c", ""},
		{"app.1banana", ""},
		{"app.0xaf", "must not be an IP address"},
		{"127.0.0.1", "must not be an IP address"},
		{"x.test", "special-use top-level domain `.test`"},
		{"a.localhost", "must not be `localhost` or a subdomain"},
		{"abc..com", "labels of 1 to 63"},
		{strings.Repeat("a", 64) + ".net", "labels of 1 to 63"},
		{strings.Repeat("ab.", 85) + "net", "longer than 253"},
		{"app.example.com.", "must not end with a dot. Use `app.example.com` instead"},
		{"한글.com", "Use `xn--bj0bj06e.com` instead"},
		{"b.-c", "labels starting or ending with a hyphen"},
		{"", "at least two labels"},
	} {
		c, err := UnmarshalConfigJSON(`{"identifier":"org.example.app","app":{"android-tauri-protocol-hostname":"` + tc.input + `"}}`)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%q got %v, want %s", tc.input, err, tc.wantErr)
			}
		} else if err != nil || !strings.Contains(MarshalConfigJSON(c), `"`+key+`":"`+tc.input+`"`) {
			t.Errorf("roundtrip %q: %v", tc.input, err)
		}
	}
}

func TestDefaults(t *testing.T) {
	app := DefaultAppConfig()
	if len(app.Windows) != 0 {
		t.Fatalf("expected empty windows, got %d", len(app.Windows))
	}
	if app.Security.Csp != nil || app.Security.DevCsp != nil || app.Security.FreezePrototype {
		t.Fatalf("unexpected security defaults: %+v", app.Security)
	}
	if app.Security.DangerousDisableAssetCspModification.IsList || app.Security.DangerousDisableAssetCspModification.Flag {
		t.Fatalf("unexpected dangerousDisableAssetCspModification default: %+v", app.Security.DangerousDisableAssetCspModification)
	}
	if app.Security.AssetProtocol.Enable || app.Security.Pattern.Use != "brownfield" {
		t.Fatalf("unexpected assetProtocol/pattern default: %+v", app.Security)
	}
	if app.TrayIcon != nil || app.MacOSPrivateAPI || app.WithGlobalTauri || app.EnableGTKAppID || app.AppDirectoriesOverride != nil {
		t.Fatalf("unexpected app defaults: %+v", app)
	}

	build := DefaultBuildConfig()
	if build.Runner != nil || build.DevURL != nil || build.FrontendDist != nil || build.RemoveUnusedCommands {
		t.Fatalf("unexpected build defaults: %+v", build)
	}
	if !build.Windows.StaticVCRuntime {
		t.Fatalf("expected staticVCRuntime default true")
	}

	bundle := DefaultBundleConfig()
	if bundle.Active || bundle.Targets.Kind != BundleTargetAll || bundle.CreateUpdaterArtifacts.IsString || bundle.CreateUpdaterArtifacts.Bool {
		t.Fatalf("unexpected bundle defaults: %+v", bundle)
	}
	if bundle.MacOS.MinimumSystemVersion == nil || *bundle.MacOS.MinimumSystemVersion != "10.13" || !bundle.MacOS.HardenedRuntime {
		t.Fatalf("unexpected macOS defaults: %+v", bundle.MacOS)
	}
	if bundle.MacOS.Dmg.WindowSize != (Size{Width: 660, Height: 400}) ||
		bundle.MacOS.Dmg.AppPosition != (Position{X: 180, Y: 170}) ||
		bundle.MacOS.Dmg.ApplicationFolderPosition != (Position{X: 480, Y: 170}) {
		t.Fatalf("unexpected dmg defaults: %+v", bundle.MacOS.Dmg)
	}
	if bundle.Linux.Rpm.Release != "1" || bundle.Linux.Rpm.Epoch != 0 {
		t.Fatalf("unexpected rpm defaults: %+v", bundle.Linux.Rpm)
	}
	if bundle.Ios.MinimumSystemVersion != "15.0" {
		t.Fatalf("unexpected iOS default: %q", bundle.Ios.MinimumSystemVersion)
	}
	if bundle.Android.MinSDKVersion != 24 || bundle.Android.AutoIncrementVersionCode {
		t.Fatalf("unexpected android defaults: %+v", bundle.Android)
	}
	if !bundle.Windows.AllowDowngrades || bundle.Windows.WebviewInstallMode.Type != "downloadBootstrapper" || !bundle.Windows.WebviewInstallMode.Silent {
		t.Fatalf("unexpected windows defaults: %+v", bundle.Windows)
	}

	win := DefaultWindowConfig()
	if win.Label != "main" || !win.Create || !win.DragDropEnabled || win.Width != 800.0 || win.Height != 600.0 || win.Title != "Tauri App" {
		t.Fatalf("unexpected window defaults: %+v", win)
	}
	if !win.Resizable || !win.Maximizable || !win.Minimizable || !win.Closable || !win.Focus || !win.Focusable || !win.Visible || !win.Decorations || !win.Shadow || !win.AllowLinkPreview || !win.GeneralAutofillEnabled {
		t.Fatalf("unexpected window bool defaults: %+v", win)
	}
}

func TestWindowConfigDefaultSameAsDeserialize(t *testing.T) {
	cfg, err := UnmarshalConfigJSON(`{"identifier":"com.example.app","app":{"windows":[{}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.App.Windows) != 1 {
		t.Fatalf("expected 1 window")
	}
	got, _ := cfg.App.Windows[0].MarshalJSON()
	want, _ := DefaultWindowConfig().MarshalJSON()
	if string(got) != string(want) {
		t.Fatalf("window default mismatch:\n  got : %s\n  want: %s", got, want)
	}
}

func TestAppDirectoriesOverride(t *testing.T) {
	// Root
	for _, path := range []string{"./", "$DATA/my-app"} {
		ado, err := decodeAppDirectoriesOverride(path)
		if err != nil || ado.IsDirectories || ado.Root != path {
			t.Fatalf("root %q failed: %+v err=%v", path, ado, err)
		}
	}
	// Directories with aliases
	ado, err := decodeAppDirectoriesOverride(map[string]any{
		"log": "$DATA/logs", "cache": "$CACHE/my-app", "local-data": "data",
	})
	if err != nil || !ado.IsDirectories || ado.Directories.LocalData == nil || *ado.Directories.LocalData != "data" {
		t.Fatalf("directories failed: %+v err=%v", ado, err)
	}
	// Unknown field rejected
	if _, err := decodeAppDirectoriesOverride(map[string]any{"logs": "x"}); err == nil || !strings.Contains(err.Error(), "unknown field `logs`") {
		t.Fatalf("expected unknown field `logs`, got %v", err)
	}
	// Supported variables accepted
	for _, v := range AppDirectoriesOverrideVariables {
		for _, p := range []string{v, v + "/my-app", v + "/../my-app"} {
			if _, err := decodeAppDirectoriesOverride(p); err != nil {
				t.Fatalf("expected %q accepted, got %v", p, err)
			}
		}
	}
	// Unsupported variables rejected
	for _, v := range []string{"$APPCONFIG", "$APPDATA", "$APPLOCALDATA", "$APPCACHE", "$APPLOG", "$EXE", "$FONT", "$RESOURCE", "$RUNTIME", "$TEMPLATE", "$UNKNOWN"} {
		if _, err := decodeAppDirectoriesOverride(v + "/my-app"); err == nil || !strings.Contains(err.Error(), "unsupported base directory variable `"+v+"`") {
			t.Fatalf("expected %q rejected, got %v", v, err)
		}
		if _, err := decodeAppDirectoriesOverride(map[string]any{"log": v}); err == nil || !strings.Contains(err.Error(), "unsupported base directory variable") {
			t.Fatalf("expected map %q rejected, got %v", v, err)
		}
	}
}

func TestParseHexColor(t *testing.T) {
	cases := []struct {
		in   string
		want Color
	}{
		{"fff", Color{255, 255, 255, 255}},
		{"#fff", Color{255, 255, 255, 255}},
		{"#000000", Color{0, 0, 0, 255}},
		{"#000000ff", Color{0, 0, 0, 255}},
		{"#00ff00ff", Color{0, 255, 0, 255}},
		{" fff ", Color{255, 255, 255, 255}},
	}
	for _, tc := range cases {
		got, err := ParseColor(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseColor(%q) = (%v, %v), want %v", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"#€€", "#€", "#+f+f+f", "#12", "#12345"} {
		if _, err := ParseColor(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestRunnerConfig(t *testing.T) {
	r, err := decodeRunnerConfig("cargo")
	if err != nil || r.GetCmd() != "cargo" || r.GetCwd() != nil || r.GetArgs() != nil {
		t.Fatalf("unexpected runner string: %+v err=%v", r, err)
	}
	r2, err := decodeRunnerConfig(map[string]any{
		"cmd":  "my_runner",
		"cwd":  "/tmp/build",
		"args": []any{"--quiet", "--verbose"},
	})
	if err != nil || r2.GetCmd() != "my_runner" || *r2.GetCwd() != "/tmp/build" || !reflect.DeepEqual(*r2.GetArgs(), []string{"--quiet", "--verbose"}) {
		t.Fatalf("unexpected runner object: %+v err=%v", r2, err)
	}
	def := DefaultRunnerConfig()
	if def.GetCmd() != "cargo" {
		t.Fatalf("expected default runner cargo, got %q", def.GetCmd())
	}
}

func TestHeaderSourceDeterministic(t *testing.T) {
	hs := HeaderSource{
		Kind: HeaderSourceMap,
		Map: map[string]string{
			"key3": "'value3'",
			"key1": "'value1' 'value2'",
			"key2": "'value4'",
		},
	}
	want := "key1 'value1' 'value2'; key2 'value4'; key3 'value3'"
	for i := 0; i < 10; i++ {
		if got := hs.String(); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	var jb jsonBuf
	HeaderSource{Kind: HeaderSourceMap, Map: map[string]string{"b": "2", "a": "1"}}.writeJSON(&jb)
	if jb.b.String() != `{"a":"1","b":"2"}` {
		t.Fatalf("unexpected JSON: %s", jb.b.String())
	}
	if got := (HeaderSource{Kind: HeaderSourceInline, Inline: "same-origin"}).String(); got != "same-origin" {
		t.Fatalf("got %q", got)
	}
	if got := (HeaderSource{Kind: HeaderSourceList, List: []string{"https://a.example", "https://b.example"}}).String(); got != "https://a.example, https://b.example" {
		t.Fatalf("got %q", got)
	}
}

func TestCspMethodsAndDeterministicJSON(t *testing.T) {
	src := CspDirectiveSources{IsInline: true, Inline: "'self' 'unsafe-inline'"}
	if !src.Contains("'self'") {
		t.Fatalf("expected Contains 'self'")
	}
	src.Push("https://example.com")
	if !src.Contains("https://example.com") {
		t.Fatalf("expected Contains after Push")
	}
	c := Csp{
		DirectiveMap: map[string]CspDirectiveSources{
			"script-src":  {List: []string{"'self'"}},
			"default-src": {IsInline: true, Inline: "'none'"},
		},
	}
	var jb jsonBuf
	c.writeJSON(&jb)
	want := `{"default-src":"'none'","script-src":["'self'"]}`
	if jb.b.String() != want {
		t.Fatalf("got %s, want %s", jb.b.String(), want)
	}
	dm := (Csp{IsPolicy: true, Policy: "default-src 'self'; img-src data:"}).ToDirectiveMap()
	if !reflect.DeepEqual(dm["default-src"].ToSlice(), []string{"'self'"}) || !reflect.DeepEqual(dm["img-src"].ToSlice(), []string{"data:"}) {
		t.Fatalf("unexpected directive map: %#v", dm)
	}
}

func TestConfigParseHierarchyAndOverlay(t *testing.T) {
	dir := t.TempDir()
	// TOML base + JSON5 platform overlay
	if err := os.WriteFile(filepath.Join(dir, "Tauri.toml"), []byte("identifier = \"com.example.toml\"\nproductName = \"Base\"\n[app]\nwithGlobalTauri = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tauri.macos.conf.json5"), []byte("// overlay\n{ productName: 'MacApp', app: { withGlobalTauri: true, }, }"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !FolderHasConfigurationFile(TargetMacOS, dir) {
		t.Fatalf("expected FolderHasConfigurationFile true")
	}
	if !IsConfigurationFile(TargetMacOS, filepath.Join(dir, "tauri.macos.conf.json5")) {
		t.Fatalf("expected IsConfigurationFile true")
	}
	val, paths, err := ReadFrom(TargetMacOS, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("expected 2 paths, got %v", paths)
	}
	cfg, err := DecodeConfigValue(val)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Identifier != "com.example.toml" || cfg.ProductName == nil || *cfg.ProductName != "MacApp" || !cfg.App.WithGlobalTauri {
		t.Fatalf("unexpected merged config: %+v", cfg)
	}
	// Unsupported extension (in an empty directory with no fallback config file)
	emptyDir := t.TempDir()
	if _, _, err := Parse(TargetLinux, filepath.Join(emptyDir, "tauri.yaml")); err == nil || !strings.Contains(err.Error(), "unsupported format encountered yaml") {
		t.Fatalf("expected unsupported format error, got %v", err)
	}
}

func TestPlatformHelpers(t *testing.T) {
	if TargetFromTriple("x86_64-apple-darwin") != TargetMacOS ||
		TargetFromTriple("x86_64-pc-windows-msvc") != TargetWindows ||
		TargetFromTriple("aarch64-linux-android") != TargetAndroid ||
		TargetFromTriple("aarch64-apple-ios") != TargetIos ||
		TargetFromTriple("x86_64-unknown-linux-gnu") != TargetLinux {
		t.Fatalf("TargetFromTriple mismatch")
	}
	if !TargetAndroid.IsMobile() || !TargetIos.IsMobile() || TargetLinux.IsMobile() || !TargetMacOS.IsDesktop() {
		t.Fatalf("mobile/desktop classification mismatch")
	}
	if WindowsAppIconResourceID != 32512 || AndroidAssetProtocolURIPrefix != "asset://localhost/" {
		t.Fatalf("platform constant mismatch")
	}
	// ResourceDirFrom cargo output dir check
	pkg := PackageInfo{Name: "MyApp", Version: "1.0.0", CrateName: "my-app"}
	exe := filepath.Join(t.TempDir(), "target", "debug", "app")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(exe), ".cargo-lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := resourceDirFromOS("linux", exe, pkg, Env{}, isCargoOutputDirectory)
	if err != nil || got != filepath.Dir(exe) {
		t.Fatalf("expected %q, got %q (%v)", filepath.Dir(exe), got, err)
	}
	if got, err := resourceDirFromOS("android", exe, pkg, Env{}, isCargoOutputDirectory); err != nil || got != AndroidAssetProtocolURIPrefix {
		t.Fatalf("expected android prefix, got %q (%v)", got, err)
	}
}

func TestVersionFromPackageJSON(t *testing.T) {
	dir := t.TempDir()
	pj := filepath.Join(dir, "package.json")
	if err := os.WriteFile(pj, []byte(`{"version":"2.3.4-beta.1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	pjJSON, err := json.Marshal(pj)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := UnmarshalConfigJSON(`{"identifier":"com.example.v","version":` + string(pjJSON) + `}`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version == nil || *cfg.Version != "2.3.4-beta.1" {
		t.Fatalf("unexpected version: %v", cfg.Version)
	}
}

func TestColorFormats(t *testing.T) {
	for _, tc := range []struct {
		format ColorFormat
		v      any
		want   Color
		fail   string
	}{
		{TupleColor, []any{uint64(0), uint64(64), uint64(255), uint64(8)}, Color{0, 64, 255, 8}, ""},
		{TupleColor, []any{uint64(0), uint64(0), uint64(256), uint64(0)}, Color{}, "invalid value: integer `256`, expected u8"},
		{TupleColor, "#000", Color{}, `invalid type: string "#000", expected tuple struct Color`},
		{RadixColor, " #0cf ", Color{0, 204, 255, 255}, ""},
		{RadixColor, " 0cf ", Color{}, "Invalid hex color length"},
		{RadixColor, "αβγ", Color{}, "invalid digit found in string"},
		{RadixColor, "+1+f+0", Color{1, 15, 0, 255}, ""},
		{CurrentColor, " 0cf ", Color{0, 204, 255, 255}, ""},
		{CurrentColor, "+1+f+0", Color{}, "Invalid hex color, must only contain"},
	} {
		got, err := tc.format.Decode(tc.v)
		if got != tc.want || (err == nil) != (tc.fail == "") || err != nil && !strings.HasPrefix(err.Error(), tc.fail) {
			t.Errorf("format %d %v: got %+v, %v, want %+v, %q", tc.format, tc.v, got, err, tc.want, tc.fail)
		}
	}
}

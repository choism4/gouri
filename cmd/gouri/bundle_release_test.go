package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

func TestBundleMacOSFrameworksPreservesDylibAndFrameworkSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink preservation test skipped on Windows")
	}

	appDir := t.TempDir()
	contentsDir := filepath.Join(t.TempDir(), "Demo.app", "Contents")

	// Create versioned dylib + symlink under native/
	nativeDir := filepath.Join(appDir, "native")
	if err := os.MkdirAll(nativeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nativeDir, "libfoo.7.dylib"), []byte("FOO7_DYLIB"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("libfoo.7.dylib", filepath.Join(nativeDir, "libfoo.dylib")); err != nil {
		t.Fatal(err)
	}

	// Create a .framework bundle with standard macOS Versions/Current -> A symlink layout.
	fwDir := filepath.Join(nativeDir, "Sample.framework")
	if err := os.MkdirAll(filepath.Join(fwDir, "Versions", "A", "Resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fwDir, "Versions", "A", "Sample"), []byte("FRAMEWORK_BIN"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("A", filepath.Join(fwDir, "Versions", "Current")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("Versions", "Current", "Sample"), filepath.Join(fwDir, "Sample")); err != nil {
		t.Fatal(err)
	}

	cfg := core.Config{
		ProductName: "Demo",
		Identifier:  "com.example.demo",
		Version:     "1.0.0",
		Bundle: core.BundleConfig{
			MacOS: &core.MacOSBundleConfig{
				Frameworks: []string{
					"native/libfoo.dylib",
					"native/libfoo.7.dylib",
					"native/Sample.framework",
				},
			},
		},
	}

	bundled, err := bundleFrameworks(appDir, cfg, contentsDir)
	if err != nil {
		t.Fatalf("bundleFrameworks() error: %v", err)
	}
	if len(bundled) != 3 {
		t.Fatalf("len(bundled) = %d, want 3 (%v)", len(bundled), bundled)
	}

	fwOutDir := filepath.Join(contentsDir, "Frameworks")

	// Verify libfoo.dylib remained a symlink pointing to libfoo.7.dylib.
	linkPath := filepath.Join(fwOutDir, "libfoo.dylib")
	linfo, err := os.Lstat(linkPath)
	if err != nil {
		t.Fatalf("Lstat(libfoo.dylib): %v", err)
	}
	if linfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected libfoo.dylib to be a symlink, got mode %v", linfo.Mode())
	}
	target, err := os.Readlink(linkPath)
	if err != nil || target != "libfoo.7.dylib" {
		t.Fatalf("Readlink(libfoo.dylib) = (%q, %v), want libfoo.7.dylib", target, err)
	}

	// Verify real versioned dylib exists and is executable.
	realInfo, err := os.Lstat(filepath.Join(fwOutDir, "libfoo.7.dylib"))
	if err != nil || realInfo.Mode()&os.ModeSymlink != 0 || realInfo.Mode().Perm()&0o111 == 0 {
		t.Fatalf("unexpected libfoo.7.dylib stat: err=%v mode=%v", err, realInfo)
	}

	// Verify .framework bundle and its internal symlink were preserved.
	curLink := filepath.Join(fwOutDir, "Sample.framework", "Versions", "Current")
	curInfo, err := os.Lstat(curLink)
	if err != nil || curInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected Sample.framework/Versions/Current symlink preserved, err=%v", err)
	}
	curTarget, err := os.Readlink(curLink)
	if err != nil || curTarget != "A" {
		t.Fatalf("Readlink(Versions/Current) = (%q, %v), want A", curTarget, err)
	}
}

func TestResolveMacOSSignConfigAndCodesignArgs(t *testing.T) {
	appDir := t.TempDir()
	entPath := filepath.Join(appDir, "Entitlements.plist")
	if err := os.WriteFile(entPath, []byte("<plist></plist>"), 0o644); err != nil {
		t.Fatal(err)
	}

	rawCfg := []byte(`{
		"productName": "ReleaseDemo",
		"identifier": "com.example.releasedemo",
		"version": "1.2.3",
		"bundle": {
			"macOS": {
				"frameworks": ["frameworks/libcore.dylib"],
				"signingIdentity": "Developer ID Application: Example Corp (TEAM123456)",
				"entitlements": "Entitlements.plist",
				"hardenedRuntime": true
			}
		}
	}`)
	cfg, err := core.ParseConfig(rawCfg)
	if err != nil {
		t.Fatalf("ParseConfig() error: %v", err)
	}

	// 1. Config values resolve cleanly.
	t.Setenv("GOURI_CODESIGN_IDENTITY", "")
	signCfg, err := resolveMacOSSignConfig(appDir, cfg, "", "", false)
	if err != nil {
		t.Fatalf("resolveMacOSSignConfig() error: %v", err)
	}
	if signCfg.Identity != "Developer ID Application: Example Corp (TEAM123456)" || !signCfg.HardenedRuntime || signCfg.Entitlements != entPath || !signCfg.Explicit {
		t.Fatalf("unexpected signCfg: %+v", signCfg)
	}

	// Nested artifact args: includes --options runtime --timestamp, excludes --entitlements.
	nestedArgs := codesignArgsForArtifact("/tmp/App.app/Contents/Frameworks/libcore.dylib", signCfg, false)
	wantNested := []string{
		"--force", "--sign", "Developer ID Application: Example Corp (TEAM123456)",
		"--options", "runtime", "--timestamp",
		"/tmp/App.app/Contents/Frameworks/libcore.dylib",
	}
	if !reflect.DeepEqual(nestedArgs, wantNested) {
		t.Fatalf("nested codesign args = %v, want %v", nestedArgs, wantNested)
	}

	// Bundle args: includes --options runtime --timestamp AND --entitlements.
	bundleArgs := codesignArgsForArtifact("/tmp/App.app", signCfg, true)
	wantBundle := []string{
		"--force", "--sign", "Developer ID Application: Example Corp (TEAM123456)",
		"--options", "runtime", "--timestamp",
		"--entitlements", entPath,
		"/tmp/App.app",
	}
	if !reflect.DeepEqual(bundleArgs, wantBundle) {
		t.Fatalf("bundle codesign args = %v, want %v", bundleArgs, wantBundle)
	}

	// 2. Ad-hoc default omits --options runtime and --timestamp even if HardenedRuntime is true.
	adHocCfg := macOSSignConfig{Identity: "-", HardenedRuntime: true}
	adHocArgs := codesignArgsForArtifact("/tmp/App.app", adHocCfg, true)
	wantAdHoc := []string{"--force", "--sign", "-", "/tmp/App.app"}
	if !reflect.DeepEqual(adHocArgs, wantAdHoc) {
		t.Fatalf("ad-hoc codesign args = %v, want %v", adHocArgs, wantAdHoc)
	}

	// 3. Env var overrides config, CLI flag overrides env var.
	t.Setenv("GOURI_CODESIGN_IDENTITY", "Developer ID Application: Env Override (ENV123)")
	envCfg, err := resolveMacOSSignConfig(appDir, cfg, "", "", false)
	if err != nil || envCfg.Identity != "Developer ID Application: Env Override (ENV123)" {
		t.Fatalf("env override failed: %+v, err=%v", envCfg, err)
	}
	flagCfg, err := resolveMacOSSignConfig(appDir, cfg, "Developer ID Application: Flag Override (FLG123)", "", false)
	if err != nil || flagCfg.Identity != "Developer ID Application: Flag Override (FLG123)" {
		t.Fatalf("flag override failed: %+v, err=%v", flagCfg, err)
	}
}

func TestSignMacOSBundleInsideOutOrderingAndVerify(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test skipped on Windows")
	}

	root := t.TempDir()
	bundlePath := filepath.Join(root, "Demo.app")
	fwDir := filepath.Join(bundlePath, "Contents", "Frameworks")
	nestedFw := filepath.Join(fwDir, "Engine.framework")
	nestedLib := filepath.Join(nestedFw, "Versions", "A", "Libraries", "libinner.dylib")
	topDylib := filepath.Join(fwDir, "libouter.1.dylib")
	topSymlink := filepath.Join(fwDir, "libouter.dylib")

	if err := os.MkdirAll(filepath.Dir(nestedLib), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nestedLib, []byte("INNER"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(topDylib, []byte("OUTER"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("libouter.1.dylib", topSymlink); err != nil {
		t.Fatal(err)
	}

	entPath := filepath.Join(root, "Entitlements.plist")
	if err := os.WriteFile(entPath, []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}

	type recordedCall struct {
		name string
		args []string
	}
	var calls []recordedCall
	mockRunner := func(name string, args ...string) ([]byte, error) {
		calls = append(calls, recordedCall{name: name, args: append([]string(nil), args...)})
		return []byte("ok"), nil
	}

	signCfg := macOSSignConfig{
		Identity:        "Developer ID Application: Example Corp (TEAM999)",
		Entitlements:    entPath,
		HardenedRuntime: true,
		Explicit:        true,
	}
	if err := signMacOSBundle(bundlePath, signCfg, mockRunner); err != nil {
		t.Fatalf("signMacOSBundle() error: %v", err)
	}

	// Expected order:
	// 0: nestedLib (deepest)
	// 1: Engine.framework
	// 2: libouter.1.dylib (same depth as Engine.framework, sorted lexicographically after Engine.framework)
	// 3: Demo.app (outer bundle, with entitlements)
	// 4: codesign --verify --deep --strict Demo.app
	if len(calls) != 5 {
		t.Fatalf("expected 5 codesign invocations, got %d: %+v", len(calls), calls)
	}

	lastArg := func(c recordedCall) string {
		return c.args[len(c.args)-1]
	}
	if lastArg(calls[0]) != nestedLib {
		t.Fatalf("call[0] target = %q, want deepest nested dylib %q", lastArg(calls[0]), nestedLib)
	}
	if lastArg(calls[1]) != nestedFw {
		t.Fatalf("call[1] target = %q, want %q", lastArg(calls[1]), nestedFw)
	}
	if lastArg(calls[2]) != topDylib {
		t.Fatalf("call[2] target = %q, want %q", lastArg(calls[2]), topDylib)
	}
	// Symlink libouter.dylib must NOT have been signed directly.
	for _, c := range calls {
		if lastArg(c) == topSymlink {
			t.Fatalf("symlink %q must not be passed directly to codesign", topSymlink)
		}
	}
	if lastArg(calls[3]) != bundlePath {
		t.Fatalf("call[3] target = %q, want bundle %q", lastArg(calls[3]), bundlePath)
	}
	if !strings.Contains(strings.Join(calls[3].args, " "), "--entitlements "+entPath) {
		t.Fatalf("expected --entitlements on bundle call, got %v", calls[3].args)
	}
	if !reflect.DeepEqual(calls[4].args, []string{"--verify", "--deep", "--strict", bundlePath}) {
		t.Fatalf("call[4] verify args = %v", calls[4].args)
	}
}

func TestDMGAndNotarizeCommandFlow(t *testing.T) {
	root := t.TempDir()
	bundlePath := filepath.Join(root, "Demo.app")
	if err := os.MkdirAll(filepath.Join(bundlePath, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundlePath, "Contents", "MacOS", "Demo"), []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	dmgPath := filepath.Join(root, "Demo.dmg")

	var recorded []string
	mockRunner := func(name string, args ...string) ([]byte, error) {
		recorded = append(recorded, name+" "+strings.Join(args, " "))
		return []byte("ok"), nil
	}

	if err := createDMG(bundlePath, dmgPath, "Demo", mockRunner); err != nil {
		t.Fatalf("createDMG() error: %v", err)
	}
	if len(recorded) != 1 || !strings.Contains(recorded[0], "hdiutil create -volname Demo") || !strings.Contains(recorded[0], "-format UDZO "+dmgPath) {
		t.Fatalf("unexpected hdiutil command: %v", recorded)
	}

	// Ad-hoc identity must be rejected for notarization.
	if err := notarizeMacOSArtifact(bundlePath, dmgPath, macOSSignConfig{Identity: "-"}, notarizeConfig{Profile: "my-profile"}, mockRunner); err == nil {
		t.Fatal("expected notarization with ad-hoc identity to fail")
	}

	// Valid Developer ID + keychain profile runs codesign dmg -> notarytool submit -> stapler app -> stapler dmg -> spctl.
	recorded = nil
	signCfg := macOSSignConfig{Identity: "Developer ID Application: Example Corp (TEAM123)", HardenedRuntime: true}
	if err := notarizeMacOSArtifact(bundlePath, dmgPath, signCfg, notarizeConfig{Profile: "gouri-notary"}, mockRunner); err != nil {
		t.Fatalf("notarizeMacOSArtifact() error: %v", err)
	}
	if len(recorded) != 5 {
		t.Fatalf("expected 5 notarization commands, got %d: %v", len(recorded), recorded)
	}
	if !strings.HasPrefix(recorded[0], "codesign --force --sign Developer ID Application: Example Corp (TEAM123) --timestamp "+dmgPath) {
		t.Fatalf("unexpected dmg sign cmd: %s", recorded[0])
	}
	if !strings.Contains(recorded[1], "xcrun notarytool submit "+dmgPath+" --keychain-profile gouri-notary --wait") {
		t.Fatalf("unexpected notarytool cmd: %s", recorded[1])
	}
	if recorded[2] != "xcrun stapler staple "+bundlePath {
		t.Fatalf("unexpected stapler app cmd: %s", recorded[2])
	}
	if recorded[3] != "xcrun stapler staple "+dmgPath {
		t.Fatalf("unexpected stapler dmg cmd: %s", recorded[3])
	}
	if recorded[4] != "spctl --assess --type execute -vv "+bundlePath {
		t.Fatalf("unexpected spctl cmd: %s", recorded[4])
	}
}

func TestTauriMacOSSigningDefaults(t *testing.T) {
	t.Setenv("GOURI_CODESIGN_IDENTITY", "")
	cfg := core.Config{}
	cfg.App.TauriWindowDefaults = true
	for _, tt := range []struct {
		name     string
		flags    macOSBuildFlags
		identity string
		want     bool
	}{
		{"implicit", macOSBuildFlags{}, "", false},
		{"ad hoc", macOSBuildFlags{signIdentity: "-"}, "", true},
		{"configured", macOSBuildFlags{}, "test identity", true},
		{"override", macOSBuildFlags{noSign: true}, "test identity", false},
		{"explicit hardening", macOSBuildFlags{hardenedRuntime: true}, "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			copy := cfg
			copy.Bundle.MacOS = &core.MacOSBundleConfig{SigningIdentity: tt.identity}
			s, err := resolveMacOSSignConfig(t.TempDir(), copy, tt.flags.signIdentity, "", tt.flags.hardenedRuntime)
			if err != nil {
				t.Fatal(err)
			}
			if tt.flags.shouldSignApp(copy, s) != tt.want {
				t.Fatalf("unexpected signing decision for %+v", s)
			}
		})
	}
	if !(macOSBuildFlags{}).shouldSignApp(core.Config{}, macOSSignConfig{}) {
		t.Fatal("native Gouri projects keep their ad hoc default")
	}
}

func TestMigratedMacOSLateSigningOptions(t *testing.T) {
	t.Setenv("GOURI_CODESIGN_IDENTITY", "")
	dir := t.TempDir()
	for _, tc := range []struct {
		bundle string
		want   bool
	}{
		{`{}`, true},
		{`{"macOS":{"bundleName":"Other"}}`, true},
		{`{"macOS":{"hardenedRuntime":false}}`, false},
		{`{"macOS":{"hardened-runtime":true}}`, true},
	} {
		_, data, _, err := migrate.TranslateConfigBytesWithJSON([]byte(`{"identifier":"org.example.options","bundle":`+tc.bundle+`}`), "Demo")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := core.ParseConfig(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, identity := range []string{"", "test identity"} {
			flags := macOSBuildFlags{signIdentity: identity}
			resolved, err := resolveMacOSSignConfig(dir, cfg, identity, "", false)
			if err != nil {
				t.Fatal(err)
			}
			if resolved.HardenedRuntime != tc.want || flags.shouldSignApp(cfg, resolved) != (identity != "") {
				t.Errorf("bundle %s, identity %q: %+v", tc.bundle, identity, resolved)
			}
		}
	}
}

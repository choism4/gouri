package main

import (
	"encoding/json"
	"errors"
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
	binaryPath := filepath.Join(bundlePath, "Contents", "MacOS", "Demo")
	dmgPath := filepath.Join(root, "Demo.dmg")
	const identity = "Developer ID Application: Example Corp (TEAM123)"
	const ticketMarker = "STAPLED-TICKET-DATA"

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

	cfg := core.Config{
		ProductName: "Demo",
		Identifier:  "com.example.demo",
		Version:     "1.0.0",
	}
	alwaysHas := func(string) bool { return true }

	// Ad-hoc identity must be rejected for notarization.
	if _, _, _, err := runMacOSPackageAndNotarize(
		root, root, bundlePath, binaryPath, "", cfg,
		macOSBuildFlags{dmg: true, notarize: true},
		macOSSignConfig{Identity: "-"},
		notarizeConfig{Profile: "my-profile"},
		false, alwaysHas, mockRunner,
	); err == nil {
		t.Fatal("expected notarization with ad-hoc identity to fail")
	}

	// Full --dmg --notarize order:
	// sign app -> verify app -> ditto zip -> sign zip -> submit zip -> staple app
	// -> create DMG (containing stapled app) -> sign DMG -> submit DMG -> staple DMG -> spctl app.
	t.Run("dmg and notarize order with stapled app in dmg", func(t *testing.T) {
		caseRoot := t.TempDir()
		caseBundle := filepath.Join(caseRoot, "Demo.app")
		caseBin := filepath.Join(caseBundle, "Contents", "MacOS", "Demo")
		if err := os.MkdirAll(filepath.Dir(caseBin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(caseBin, []byte("bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		ticketFile := filepath.Join(caseBundle, "Contents", "CodeResources")
		var cmds [][]string
		var stagedTicket string
		var sawCreate bool
		runner := func(name string, args ...string) ([]byte, error) {
			cmds = append(cmds, append([]string{name}, args...))
			// Simulate stapler attaching the ticket to the .app bundle.
			if name == "xcrun" && len(args) >= 3 && args[0] == "stapler" && args[1] == "staple" && args[2] == caseBundle {
				if err := os.WriteFile(ticketFile, []byte(ticketMarker), 0o644); err != nil {
					return nil, err
				}
			}
			// Inspect the staged .app copied into the DMG source folder.
			if name == "hdiutil" && len(args) > 0 && args[0] == "create" {
				sawCreate = true
				for i := 0; i < len(args)-1; i++ {
					if args[i] == "-srcfolder" {
						data, err := os.ReadFile(filepath.Join(args[i+1], "Demo.app", "Contents", "CodeResources"))
						if err == nil {
							stagedTicket = string(data)
						}
					}
				}
			}
			return []byte("ok"), nil
		}
		signCfg := macOSSignConfig{Identity: identity, HardenedRuntime: true, Explicit: true}
		signed, gotDMG, notarized, err := runMacOSPackageAndNotarize(
			caseRoot, caseRoot, caseBundle, caseBin, "", cfg,
			macOSBuildFlags{dmg: true, notarize: true},
			signCfg,
			notarizeConfig{Profile: "gouri-notary"},
			false, alwaysHas, runner,
		)
		if err != nil {
			t.Fatalf("runMacOSPackageAndNotarize() error: %v", err)
		}
		if !signed || !notarized || gotDMG != filepath.Join(caseRoot, "Demo.dmg") {
			t.Fatalf("unexpected result: signed=%v notarized=%v dmg=%q", signed, notarized, gotDMG)
		}
		if !sawCreate {
			t.Fatal("expected hdiutil create to be invoked")
		}
		if stagedTicket != ticketMarker {
			t.Fatalf("app staged inside DMG was not stapled: got %q, want %q", stagedTicket, ticketMarker)
		}

		// Expect 11 commands in exact order.
		want := []string{
			"codesign --force --sign " + identity + " --options runtime --timestamp " + caseBundle,
			"codesign --verify --deep --strict " + caseBundle,
			"ditto -c -k --keepParent --sequesterRsrc " + caseBundle + " <zip>",
			"codesign --force --sign " + identity + " <zip>",
			"xcrun notarytool submit <zip> --keychain-profile gouri-notary --wait",
			"xcrun stapler staple " + caseBundle,
			"hdiutil create <dmg>",
			"codesign --force --sign " + identity + " --timestamp " + gotDMG,
			"xcrun notarytool submit " + gotDMG + " --keychain-profile gouri-notary --wait",
			"xcrun stapler staple " + gotDMG,
			"spctl --assess --type execute -vv " + caseBundle,
		}
		var got []string
		for _, c := range cmds {
			line := strings.Join(c, " ")
			if c[0] == "hdiutil" && len(c) > 1 && c[1] == "create" {
				got = append(got, "hdiutil create <dmg>")
				continue
			}
			for _, part := range c {
				if strings.HasSuffix(part, ".zip") && strings.Contains(part, ".gouri-notary-") {
					line = strings.ReplaceAll(line, part, "<zip>")
				}
			}
			got = append(got, line)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("command order mismatch:\n got: %s\nwant: %s", strings.Join(got, "\n      "), strings.Join(want, "\n      "))
		}
	})

	// Tauri DMG path also copies the stapled app.
	t.Run("tauri dmg receives stapled app", func(t *testing.T) {
		t.Setenv("CI", "true")
		t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", "")
		caseRoot := t.TempDir()
		caseBundle := filepath.Join(caseRoot, "Demo.app")
		caseBin := filepath.Join(caseBundle, "Contents", "MacOS", "Demo")
		if err := os.MkdirAll(filepath.Dir(caseBin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(caseBin, []byte("bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		tauriCfg := cfg
		tauriCfg.App.TauriWindowDefaults = true
		stopAtAttach := errors.New("stop at attach")
		var stagedTicket string
		var stepOrder []string
		runner := func(name string, args ...string) ([]byte, error) {
			if name == "xcrun" && len(args) >= 3 && args[0] == "stapler" && args[1] == "staple" && args[2] == caseBundle {
				stepOrder = append(stepOrder, "staple-app")
				if err := os.WriteFile(filepath.Join(caseBundle, "Contents", "CodeResources"), []byte(ticketMarker), 0o644); err != nil {
					return nil, err
				}
			}
			if name == "hdiutil" && len(args) > 0 && args[0] == "create" {
				stepOrder = append(stepOrder, "hdiutil-create")
				for i := 0; i < len(args)-1; i++ {
					if args[i] == "-srcfolder" {
						data, err := os.ReadFile(filepath.Join(args[i+1], "Demo.app", "Contents", "CodeResources"))
						if err == nil {
							stagedTicket = string(data)
						}
					}
				}
			}
			if name == "hdiutil" && len(args) > 0 && args[0] == "attach" {
				return nil, stopAtAttach
			}
			return []byte("ok"), nil
		}
		signCfg := macOSSignConfig{Identity: identity, HardenedRuntime: true, Explicit: true}
		_, _, _, err := runMacOSPackageAndNotarize(
			caseRoot, caseRoot, caseBundle, caseBin, "", tauriCfg,
			macOSBuildFlags{dmg: true, notarize: true},
			signCfg,
			notarizeConfig{Profile: "gouri-notary"},
			false, alwaysHas, runner,
		)
		if !errors.Is(err, stopAtAttach) {
			t.Fatalf("expected stopAtAttach, got %v", err)
		}
		if !reflect.DeepEqual(stepOrder, []string{"staple-app", "hdiutil-create"}) {
			t.Fatalf("stepOrder = %v, want [staple-app hdiutil-create]", stepOrder)
		}
		if stagedTicket != ticketMarker {
			t.Fatalf("app staged inside Tauri DMG was not stapled: got %q, want %q", stagedTicket, ticketMarker)
		}
	})

	// --notarize without --dmg submits zip, staples app, verifies with spctl.
	t.Run("notarize without dmg", func(t *testing.T) {
		caseRoot := t.TempDir()
		caseBundle := filepath.Join(caseRoot, "Demo.app")
		caseBin := filepath.Join(caseBundle, "Contents", "MacOS", "Demo")
		if err := os.MkdirAll(filepath.Dir(caseBin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(caseBin, []byte("bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		var got []string
		runner := func(name string, args ...string) ([]byte, error) {
			line := name + " " + strings.Join(args, " ")
			for _, part := range args {
				if strings.HasSuffix(part, ".zip") && strings.Contains(part, ".gouri-notary-") {
					line = strings.ReplaceAll(line, part, "<zip>")
				}
			}
			got = append(got, line)
			return []byte("ok"), nil
		}
		signCfg := macOSSignConfig{Identity: identity, HardenedRuntime: true, Explicit: true}
		signed, gotDMG, notarized, err := runMacOSPackageAndNotarize(
			caseRoot, caseRoot, caseBundle, caseBin, "", cfg,
			macOSBuildFlags{notarize: true},
			signCfg,
			notarizeConfig{Profile: "gouri-notary"},
			false, alwaysHas, runner,
		)
		if err != nil {
			t.Fatalf("runMacOSPackageAndNotarize() error: %v", err)
		}
		if !signed || !notarized || gotDMG != "" {
			t.Fatalf("unexpected result: signed=%v notarized=%v dmg=%q", signed, notarized, gotDMG)
		}
		want := []string{
			"codesign --force --sign " + identity + " --options runtime --timestamp " + caseBundle,
			"codesign --verify --deep --strict " + caseBundle,
			"ditto -c -k --keepParent --sequesterRsrc " + caseBundle + " <zip>",
			"codesign --force --sign " + identity + " <zip>",
			"xcrun notarytool submit <zip> --keychain-profile gouri-notary --wait",
			"xcrun stapler staple " + caseBundle,
			"spctl --assess --type execute -vv " + caseBundle,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("command order mismatch:\n got: %s\nwant: %s", strings.Join(got, "\n      "), strings.Join(want, "\n      "))
		}
	})

	// --dmg without --notarize: signs DMG for Developer ID, skips DMG signing for ad-hoc (Tauri #12288).
	t.Run("dmg without notarize signing", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			identity string
			wantSign bool
		}{
			{"developer id", identity, true},
			{"ad hoc", "-", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				caseRoot := t.TempDir()
				caseBundle := filepath.Join(caseRoot, "Demo.app")
				caseBin := filepath.Join(caseBundle, "Contents", "MacOS", "Demo")
				if err := os.MkdirAll(filepath.Dir(caseBin), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(caseBin, []byte("bin"), 0o755); err != nil {
					t.Fatal(err)
				}
				var signedDMG bool
				runner := func(name string, args ...string) ([]byte, error) {
					if name == "codesign" && len(args) > 0 && strings.HasSuffix(args[len(args)-1], ".dmg") {
						signedDMG = true
					}
					return []byte("ok"), nil
				}
				signCfg := macOSSignConfig{Identity: tc.identity, Explicit: tc.identity != "-"}
				if _, _, _, err := runMacOSPackageAndNotarize(
					caseRoot, caseRoot, caseBundle, caseBin, "", cfg,
					macOSBuildFlags{dmg: true},
					signCfg,
					notarizeConfig{},
					false, alwaysHas, runner,
				); err != nil {
					t.Fatalf("runMacOSPackageAndNotarize() error: %v", err)
				}
				if signedDMG != tc.wantSign {
					t.Fatalf("signedDMG = %v, want %v", signedDMG, tc.wantSign)
				}
			})
		}
	})
}

func clearNotarizeEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"GOURI_NOTARY_PROFILE",
		"GOURI_APPLE_ID",
		"GOURI_APPLE_TEAM_ID",
		"GOURI_APPLE_PASSWORD",
		"APPLE_ID",
		"APPLE_TEAM_ID",
		"APPLE_PASSWORD",
		"APPLE_APP_SPECIFIC_PASSWORD",
		"APPLE_API_KEY",
		"APPLE_API_ISSUER",
		"APPLE_API_KEY_PATH",
	} {
		t.Setenv(k, "")
	}
}

func TestNotarizeCredentialsAndPrecedence(t *testing.T) {
	writeKeyFile := func(t *testing.T, dir, keyID string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "AuthKey_"+keyID+".p8")
		if err := os.WriteFile(p, []byte("FAKE_KEY_CONTENT"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	t.Run("each credential form", func(t *testing.T) {
		cases := []struct {
			name        string
			flagProfile string
			env         map[string]string
			wantArgs    []string
		}{
			{
				name:        "flag profile",
				flagProfile: "flag-prof",
				wantArgs:    []string{"notarytool", "submit", "/a.zip", "--keychain-profile", "flag-prof", "--wait"},
			},
			{
				name:     "env profile",
				env:      map[string]string{"GOURI_NOTARY_PROFILE": "env-prof"},
				wantArgs: []string{"notarytool", "submit", "/a.zip", "--keychain-profile", "env-prof", "--wait"},
			},
			{
				name: "tauri apple id with APPLE_PASSWORD",
				env: map[string]string{
					"APPLE_ID":       "user@example.invalid",
					"APPLE_PASSWORD": "pw-value",
					"APPLE_TEAM_ID":  "TEAMID0001",
				},
				wantArgs: []string{"notarytool", "submit", "/a.zip", "--apple-id", "user@example.invalid", "--team-id", "TEAMID0001", "--password", "pw-value", "--wait"},
			},
			{
				name: "legacy APPLE_APP_SPECIFIC_PASSWORD",
				env: map[string]string{
					"APPLE_ID":                    "user@example.invalid",
					"APPLE_APP_SPECIFIC_PASSWORD": "legacy-pw-value",
					"APPLE_TEAM_ID":               "TEAMID0001",
				},
				wantArgs: []string{"notarytool", "submit", "/a.zip", "--apple-id", "user@example.invalid", "--team-id", "TEAMID0001", "--password", "legacy-pw-value", "--wait"},
			},
			{
				name: "gouri prefixed apple id",
				env: map[string]string{
					"GOURI_APPLE_ID":       "gouri@example.invalid",
					"GOURI_APPLE_PASSWORD": "gouri-pw-value",
					"GOURI_APPLE_TEAM_ID":  "TEAMID0002",
				},
				wantArgs: []string{"notarytool", "submit", "/a.zip", "--apple-id", "gouri@example.invalid", "--team-id", "TEAMID0002", "--password", "gouri-pw-value", "--wait"},
			},
			{
				name: "api key with explicit path",
				env: map[string]string{
					"APPLE_API_KEY":      "KEYID00001",
					"APPLE_API_ISSUER":   "00000000-0000-0000-0000-000000000001",
					"APPLE_API_KEY_PATH": "/custom/AuthKey.p8",
				},
				wantArgs: []string{"notarytool", "submit", "/a.zip", "--key-id", "KEYID00001", "--key", "/custom/AuthKey.p8", "--issuer", "00000000-0000-0000-0000-000000000001", "--wait"},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				clearNotarizeEnv(t)
				for k, v := range tc.env {
					t.Setenv(k, v)
				}
				nCfg := resolveNotarizeConfig(tc.flagProfile)
				got, err := notarySubmitArgs("/a.zip", nCfg)
				if err != nil {
					t.Fatalf("notarySubmitArgs() error: %v", err)
				}
				if !reflect.DeepEqual(got, tc.wantArgs) {
					t.Fatalf("args = %v, want %v", got, tc.wantArgs)
				}
			})
		}
	})

	t.Run("api key search paths and order", func(t *testing.T) {
		const keyID = "SRCHKEY01"
		const issuer = "00000000-0000-0000-0000-000000000002"
		work := t.TempDir()
		home := t.TempDir()
		t.Chdir(work)
		t.Setenv("HOME", home)
		clearNotarizeEnv(t)
		t.Setenv("APPLE_API_KEY", keyID)
		t.Setenv("APPLE_API_ISSUER", issuer)

		// Ordered lowest priority to highest priority so each new file must win.
		d4 := filepath.Join(home, ".appstoreconnect", "private_keys")
		d3 := filepath.Join(home, ".private_keys")
		d2 := filepath.Join(home, "private_keys")
		d1 := filepath.Join(work, "private_keys")

		steps := []struct {
			name string
			dir  string
			want string
		}{
			{"appstoreconnect private_keys", d4, filepath.Join(d4, "AuthKey_"+keyID+".p8")},
			{"home dot private_keys", d3, filepath.Join(d3, "AuthKey_"+keyID+".p8")},
			{"home private_keys", d2, filepath.Join(d2, "AuthKey_"+keyID+".p8")},
			{"cwd private_keys", d1, filepath.Join("private_keys", "AuthKey_"+keyID+".p8")},
		}
		for _, step := range steps {
			t.Run(step.name, func(t *testing.T) {
				writeKeyFile(t, step.dir, keyID)
				nCfg := resolveNotarizeConfig("")
				got, err := notarySubmitArgs("/a.zip", nCfg)
				if err != nil {
					t.Fatalf("notarySubmitArgs() error: %v", err)
				}
				want := []string{"notarytool", "submit", "/a.zip", "--key-id", keyID, "--key", step.want, "--issuer", issuer, "--wait"}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("args = %v, want %v", got, want)
				}
			})
		}

		// Explicit APPLE_API_KEY_PATH wins over ./private_keys.
		t.Run("explicit path wins over search paths", func(t *testing.T) {
			explicit := filepath.Join(work, "explicit.p8")
			t.Setenv("APPLE_API_KEY_PATH", explicit)
			nCfg := resolveNotarizeConfig("")
			got, err := notarySubmitArgs("/a.zip", nCfg)
			if err != nil {
				t.Fatalf("notarySubmitArgs() error: %v", err)
			}
			want := []string{"notarytool", "submit", "/a.zip", "--key-id", keyID, "--key", explicit, "--issuer", issuer, "--wait"}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("args = %v, want %v", got, want)
			}
		})
	})

	t.Run("precedence", func(t *testing.T) {
		t.Run("flag profile beats env profile", func(t *testing.T) {
			clearNotarizeEnv(t)
			t.Setenv("GOURI_NOTARY_PROFILE", "env-prof")
			got, err := notarySubmitArgs("/a.zip", resolveNotarizeConfig("flag-prof"))
			if err != nil || !reflect.DeepEqual(got, []string{"notarytool", "submit", "/a.zip", "--keychain-profile", "flag-prof", "--wait"}) {
				t.Fatalf("got (%v, %v)", got, err)
			}
		})
		t.Run("profile beats apple id and api key", func(t *testing.T) {
			clearNotarizeEnv(t)
			t.Setenv("GOURI_NOTARY_PROFILE", "env-prof")
			t.Setenv("APPLE_ID", "user@example.invalid")
			t.Setenv("APPLE_PASSWORD", "pw-value")
			t.Setenv("APPLE_TEAM_ID", "TEAMID0001")
			t.Setenv("APPLE_API_KEY", "KEYID00001")
			t.Setenv("APPLE_API_ISSUER", "ISSUER0001")
			t.Setenv("APPLE_API_KEY_PATH", "/k.p8")
			got, err := notarySubmitArgs("/a.zip", resolveNotarizeConfig(""))
			if err != nil || !reflect.DeepEqual(got, []string{"notarytool", "submit", "/a.zip", "--keychain-profile", "env-prof", "--wait"}) {
				t.Fatalf("got (%v, %v)", got, err)
			}
		})
		t.Run("apple id beats api key", func(t *testing.T) {
			clearNotarizeEnv(t)
			t.Setenv("APPLE_ID", "user@example.invalid")
			t.Setenv("APPLE_PASSWORD", "pw-value")
			t.Setenv("APPLE_TEAM_ID", "TEAMID0001")
			t.Setenv("APPLE_API_KEY", "KEYID00001")
			t.Setenv("APPLE_API_ISSUER", "ISSUER0001")
			t.Setenv("APPLE_API_KEY_PATH", "/k.p8")
			got, err := notarySubmitArgs("/a.zip", resolveNotarizeConfig(""))
			want := []string{"notarytool", "submit", "/a.zip", "--apple-id", "user@example.invalid", "--team-id", "TEAMID0001", "--password", "pw-value", "--wait"}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got (%v, %v), want %v", got, err, want)
			}
		})
		t.Run("APPLE_PASSWORD beats APPLE_APP_SPECIFIC_PASSWORD", func(t *testing.T) {
			clearNotarizeEnv(t)
			t.Setenv("APPLE_ID", "user@example.invalid")
			t.Setenv("APPLE_PASSWORD", "tauri-pw")
			t.Setenv("APPLE_APP_SPECIFIC_PASSWORD", "legacy-pw")
			t.Setenv("APPLE_TEAM_ID", "TEAMID0001")
			got, err := notarySubmitArgs("/a.zip", resolveNotarizeConfig(""))
			want := []string{"notarytool", "submit", "/a.zip", "--apple-id", "user@example.invalid", "--team-id", "TEAMID0001", "--password", "tauri-pw", "--wait"}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got (%v, %v), want %v", got, err, want)
			}
		})
		t.Run("apple id without team id fails even when api key set", func(t *testing.T) {
			clearNotarizeEnv(t)
			t.Setenv("APPLE_ID", "user@example.invalid")
			t.Setenv("APPLE_PASSWORD", "pw-value")
			t.Setenv("APPLE_API_KEY", "KEYID00001")
			t.Setenv("APPLE_API_ISSUER", "ISSUER0001")
			t.Setenv("APPLE_API_KEY_PATH", "/k.p8")
			_, err := notarySubmitArgs("/a.zip", resolveNotarizeConfig(""))
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), "team id") {
				t.Fatalf("expected missing team id error, got %v", err)
			}
		})
		t.Run("apple id without password falls through to api key", func(t *testing.T) {
			clearNotarizeEnv(t)
			t.Setenv("APPLE_ID", "user@example.invalid")
			t.Setenv("APPLE_TEAM_ID", "TEAMID0001")
			t.Setenv("APPLE_API_KEY", "KEYID00001")
			t.Setenv("APPLE_API_ISSUER", "ISSUER0001")
			t.Setenv("APPLE_API_KEY_PATH", "/k.p8")
			got, err := notarySubmitArgs("/a.zip", resolveNotarizeConfig(""))
			want := []string{"notarytool", "submit", "/a.zip", "--key-id", "KEYID00001", "--key", "/k.p8", "--issuer", "ISSUER0001", "--wait"}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got (%v, %v), want %v", got, err, want)
			}
		})
	})

	t.Run("missing and half-set variables", func(t *testing.T) {
		work := t.TempDir()
		home := t.TempDir()
		t.Chdir(work)
		t.Setenv("HOME", home)
		cases := []struct {
			name string
			env  map[string]string
		}{
			{"none", nil},
			{"only apple id", map[string]string{"APPLE_ID": "user@example.invalid"}},
			{"only password", map[string]string{"APPLE_PASSWORD": "SECRET_PW_VALUE"}},
			{"apple id and team id without password", map[string]string{"APPLE_ID": "user@example.invalid", "APPLE_TEAM_ID": "TEAMID0001"}},
			{"apple id and password without team id", map[string]string{"APPLE_ID": "user@example.invalid", "APPLE_PASSWORD": "SECRET_PW_VALUE"}},
			{"only api key", map[string]string{"APPLE_API_KEY": "SECRET_KEY_ID"}},
			{"only api issuer", map[string]string{"APPLE_API_ISSUER": "SECRET_ISSUER_VALUE"}},
			{"only api key path", map[string]string{"APPLE_API_KEY_PATH": "/missing.p8"}},
			{"api key and path without issuer", map[string]string{"APPLE_API_KEY": "SECRET_KEY_ID", "APPLE_API_KEY_PATH": "/missing.p8"}},
			{"api key and issuer without key file", map[string]string{"APPLE_API_KEY": "SECRET_KEY_ID", "APPLE_API_ISSUER": "SECRET_ISSUER_VALUE"}},
			{"api key with path separator", map[string]string{"APPLE_API_KEY": "../SECRET_KEY_ID", "APPLE_API_ISSUER": "SECRET_ISSUER_VALUE"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				clearNotarizeEnv(t)
				for k, v := range tc.env {
					t.Setenv(k, v)
				}
				_, err := notarySubmitArgs("/a.zip", resolveNotarizeConfig(""))
				if err == nil {
					t.Fatal("expected error for incomplete credentials")
				}
				for _, secret := range []string{"SECRET_PW_VALUE", "SECRET_KEY_ID", "SECRET_ISSUER_VALUE"} {
					if strings.Contains(err.Error(), secret) {
						t.Fatalf("error leaked secret %q: %v", secret, err)
					}
				}
			})
		}
	})
}

func TestNotarizeSecretsNotInOutput(t *testing.T) {
	const (
		secretPassword = "SUPER_SECRET_PASSWORD_999"
		secretKeyID    = "KEYIDSECRET99"
		secretIssuer   = "11111111-2222-3333-4444-555555555555"
		secretPEM      = "-----BEGIN PRIVATE KEY-----\nSECRETKEYBODYLINE1\n-----END PRIVATE KEY-----"
	)

	checkNoSecrets := func(t *testing.T, label, s string) {
		t.Helper()
		for _, secret := range []string{secretPassword, secretKeyID, secretIssuer, secretPEM, "SECRETKEYBODYLINE1"} {
			if strings.Contains(s, secret) {
				t.Fatalf("%s leaked secret %q:\n%s", label, secret, s)
			}
		}
	}

	root := t.TempDir()
	bundle := filepath.Join(root, "Demo.app")
	bin := filepath.Join(bundle, "Contents", "MacOS", "Demo")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	signCfg := macOSSignConfig{Identity: "Developer ID Application: Example Corp (TEAM123)", HardenedRuntime: true, Explicit: true}
	nCfg := notarizeConfig{
		AppleID:    "user@example.invalid",
		TeamID:     "TEAM123",
		Password:   secretPassword,
		APIKeyID:   secretKeyID,
		APIIssuer:  secretIssuer,
		APIKeyPath: filepath.Join(root, "AuthKey.p8"),
	}
	if err := os.WriteFile(nCfg.APIKeyPath, []byte(secretPEM), 0o600); err != nil {
		t.Fatal(err)
	}

	failingRunner := func(name string, args ...string) ([]byte, error) {
		if name == "xcrun" && len(args) > 0 && args[0] == "notarytool" {
			return []byte("auth failed pw=" + secretPassword + " key=" + secretKeyID + " issuer=" + secretIssuer + "\n" + secretPEM), errors.New("exit status 1: " + secretPassword + " " + secretKeyID + " " + secretIssuer)
		}
		return []byte("ok"), nil
	}

	cfg := core.Config{ProductName: "Demo", Identifier: "com.example.demo", Version: "1.0.0"}
	_, _, _, err := runMacOSPackageAndNotarize(
		root, root, bundle, bin, "", cfg,
		macOSBuildFlags{dmg: true, notarize: true},
		signCfg, nCfg, false,
		func(string) bool { return true },
		failingRunner,
	)
	if err == nil {
		t.Fatal("expected notarization failure")
	}
	checkNoSecrets(t, "notarytool error", err.Error())

	// Also verify JSON report struct never serializes secrets.
	reportJSON, err := json.Marshal(BuildReport{
		ProductName:     "Demo",
		Identifier:      "com.example.demo",
		Version:         "1.0.0",
		SigningIdentity: signCfg.Identity,
		Signed:          true,
		Notarized:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	checkNoSecrets(t, "BuildReport JSON", string(reportJSON))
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

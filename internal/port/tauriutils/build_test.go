// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriutils

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/swiftrs"
)

type fakeEnv struct {
	m map[string]string
}

func (e *fakeEnv) Lookup(k string) (string, bool) {
	v, ok := e.m[k]
	return v, ok
}
func (e *fakeEnv) Set(k, v string) error { e.m[k] = v; return nil }
func (e *fakeEnv) Unset(k string) error  { delete(e.m, k); return nil }

func TestNonMacOSNoop(t *testing.T) {
	lines, err := LinkAppleLibrary("Tauri", "/pkg", "linux", swiftrs.Deps{})
	if err != nil || len(lines) != 0 {
		t.Fatalf("expected nil no-op on linux, got lines=%v err=%v", lines, err)
	}
}

func TestLinkSwiftLibraryRestoresSDKROOT(t *testing.T) {
	var sawSDKRootDuringBuild bool
	var infoTargets []string
	env := &fakeEnv{m: map[string]string{
		"SDKROOT":               "/orig/sdk",
		"CARGO_CFG_TARGET_ARCH": "aarch64",
		"CARGO_CFG_TARGET_OS":   "ios",
		"TARGET":                "aarch64-apple-ios",
		"DEBUG":                 "false",
		"CARGO_MANIFEST_DIR":    "/repo",
		"OUT_DIR":               "/out",
	}}
	deps := swiftrs.Deps{
		Env:      env,
		HostArch: "aarch64",
		Exists: func(p string) bool {
			return p == filepath.Join("/repo/mobile/ios-api", "Package.swift")
		},
		Run: func(spec swiftrs.CmdSpec) (swiftrs.CmdResult, error) {
			if _, ok := env.Lookup("SDKROOT"); ok {
				sawSDKRootDuringBuild = true
			}
			switch spec.Program {
			case "swift":
				if slices.Contains(spec.Args, "-print-target-info") {
					infoTargets = append(infoTargets, spec.Args[1])
					return swiftrs.CmdResult{Stdout: []byte(`{"target":{},"paths":{"runtimeLibraryPaths":["/rlib"]}}`)}, nil
				}
				return swiftrs.CmdResult{}, nil
			case "/usr/bin/clang":
				return swiftrs.CmdResult{Stdout: []byte("libraries: =/c\n")}, nil
			case "xcrun":
				if slices.Contains(spec.Args, "--show-sdk-path") {
					return swiftrs.CmdResult{Stdout: []byte("/sdk/iphoneos\n")}, nil
				}
				return swiftrs.CmdResult{Stdout: []byte("Xcode 16.2\n")}, nil
			}
			return swiftrs.CmdResult{}, nil
		},
	}

	lines, err := LinkAppleLibrary("Tauri", "/repo/mobile/ios-api", "darwin", deps)
	if err != nil {
		t.Fatalf("LinkAppleLibrary: %v", err)
	}
	if sawSDKRootDuringBuild {
		t.Fatal("SDKROOT must be cleared while running SwiftLinker")
	}
	if got, ok := env.Lookup("SDKROOT"); !ok || got != "/orig/sdk" {
		t.Fatalf("SDKROOT not restored: got=%q ok=%v", got, ok)
	}
	if !slices.Equal(infoTargets, []string{"arm64-apple-ios13.0"}) {
		t.Fatalf("default iOS min target = %v, want [arm64-apple-ios13.0]", infoTargets)
	}
	if !slices.Contains(lines, "cargo:rustc-link-lib=static=Tauri") {
		t.Fatalf("missing static link line in %v", lines)
	}

	// Default macOS min version (10.13) when MACOSX_DEPLOYMENT_TARGET is unset.
	infoTargets = nil
	macEnv := &fakeEnv{m: map[string]string{
		"CARGO_CFG_TARGET_ARCH": "aarch64",
		"CARGO_CFG_TARGET_OS":   "macos",
		"TARGET":                "aarch64-apple-darwin",
		"DEBUG":                 "false",
		"CARGO_MANIFEST_DIR":    "/repo",
		"OUT_DIR":               "/out",
	}}
	macDeps := deps
	macDeps.Env = macEnv
	if _, err := LinkAppleLibrary("Tauri", "/repo/mobile/ios-api", "darwin", macDeps); err != nil {
		t.Fatalf("LinkAppleLibrary macos default: %v", err)
	}
	if !slices.Equal(infoTargets, []string{"arm64-apple-macosx10.13"}) {
		t.Fatalf("default macOS min target = %v, want [arm64-apple-macosx10.13]", infoTargets)
	}

	// When SDKROOT was originally unset, it must remain unset.
	delete(env.m, "SDKROOT")
	env.m["MACOSX_DEPLOYMENT_TARGET"] = "11.0"
	env.m["IPHONEOS_DEPLOYMENT_TARGET"] = "15.0"
	if _, err := LinkAppleLibrary("Tauri", "/repo/mobile/ios-api", "macos", deps); err != nil {
		t.Fatalf("LinkAppleLibrary without SDKROOT: %v", err)
	}
	if _, ok := env.Lookup("SDKROOT"); ok {
		t.Fatal("SDKROOT should remain unset")
	}
}

func TestLinkXcodeLibraryTargetsAndFlags(t *testing.T) {
	cases := []struct {
		target, debug, wantConfig, wantSDK, wantArch string
	}{
		{"aarch64-apple-ios", "true", "Debug", "iphoneos", "arm64"},
		{"aarch64-apple-ios-sim", "false", "Release", "iphonesimulator", "arm64"},
		{"x86_64-apple-ios", "false", "Release", "iphonesimulator", "x86_64"},
	}
	for _, tc := range cases {
		var gotSpec swiftrs.CmdSpec
		env := &fakeEnv{m: map[string]string{
			"TARGET":  tc.target,
			"DEBUG":   tc.debug,
			"OUT_DIR": "/out",
			"PATH":    "/usr/bin",
		}}
		deps := swiftrs.Deps{
			Env:    env,
			Exists: func(string) bool { return false },
			Run: func(spec swiftrs.CmdSpec) (swiftrs.CmdResult, error) {
				gotSpec = spec
				return swiftrs.CmdResult{}, nil
			},
		}
		lines, err := LinkAppleLibrary("MyLib", "/src/mylib", "darwin", deps)
		if err != nil {
			t.Fatalf("%s: %v", tc.target, err)
		}
		wantDir := filepath.Join("/out", "derivedData-MyLib")
		wantArgs := []string{
			"build", "-scheme", "MyLib",
			"-configuration", tc.wantConfig,
			"-sdk", tc.wantSDK,
			"-arch", tc.wantArch,
			"-derivedDataPath", wantDir,
			"BUILD_LIBRARY_FOR_DISTRIBUTION=YES",
			"OTHER_SWIFT_FLAGS=-no-verify-emitted-module-interface",
		}
		if gotSpec.Program != "xcodebuild" || !slices.Equal(gotSpec.Args, wantArgs) {
			t.Fatalf("%s: got cmd %s %v, want xcodebuild %v", tc.target, gotSpec.Program, gotSpec.Args, wantArgs)
		}
		if !slices.Equal(gotSpec.Env, []string{"PATH=/usr/bin"}) {
			t.Fatalf("%s: expected cleared env with only PATH, got %v", tc.target, gotSpec.Env)
		}
		libOut := filepath.Join(wantDir, "Build", "Products", tc.wantConfig+"-"+tc.wantSDK)
		wantLines := []string{
			"cargo::rustc-link-search=framework=" + libOut,
			"cargo:rerun-if-changed=/src/mylib",
			"cargo:rustc-link-search=native=" + libOut,
			"cargo:rustc-link-lib=static=MyLib",
		}
		if !slices.Equal(lines, wantLines) {
			t.Fatalf("%s: lines=%v want %v", tc.target, lines, wantLines)
		}
	}

	// Unsupported target is a no-op
	lines, err := LinkAppleLibrary("MyLib", "/src", "darwin", swiftrs.Deps{
		Env:    &fakeEnv{m: map[string]string{"TARGET": "x86_64-unknown-linux-gnu"}},
		Exists: func(string) bool { return false },
	})
	if err != nil || len(lines) != 0 {
		t.Fatalf("expected no-op for linux target, got lines=%v err=%v", lines, err)
	}

	// Missing TARGET and OUT_DIR error
	if _, err := LinkAppleLibrary("MyLib", "/src", "darwin", swiftrs.Deps{
		Env:    &fakeEnv{m: map[string]string{}},
		Exists: func(string) bool { return false },
	}); err == nil {
		t.Fatal("expected error for missing TARGET")
	}
	if _, err := LinkAppleLibrary("MyLib", "/src", "darwin", swiftrs.Deps{
		Env:    &fakeEnv{m: map[string]string{"TARGET": "aarch64-apple-ios"}},
		Exists: func(string) bool { return false },
	}); err == nil {
		t.Fatal("expected error for missing OUT_DIR")
	}

	// xcodebuild non-zero exit errors
	if _, err := LinkAppleLibrary("MyLib", "/src", "darwin", swiftrs.Deps{
		Env:    &fakeEnv{m: map[string]string{"TARGET": "aarch64-apple-ios", "OUT_DIR": "/out"}},
		Exists: func(string) bool { return false },
		Run:    func(swiftrs.CmdSpec) (swiftrs.CmdResult, error) { return swiftrs.CmdResult{ExitCode: 65}, nil },
	}); err == nil {
		t.Fatal("expected error on xcodebuild exit 65")
	}
}

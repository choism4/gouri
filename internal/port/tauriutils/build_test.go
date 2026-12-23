// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriutils

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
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
func (e *fakeEnv) Environ() []string {
	out := make([]string, 0, len(e.m))
	for k, v := range e.m {
		out = append(out, k+"="+v)
	}
	return out
}

func fullSwiftInfoJSON() []byte {
	return []byte(`{"target":{"triple":"arm64-apple-ios13.0","unversionedTriple":"arm64-apple-ios","moduleTriple":"arm64-apple-ios","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":["/rlib"],"runtimeLibraryImportPaths":["/rlib"],"runtimeResourcePath":"/res"}}`)
}

func TestNonMacOSNoop(t *testing.T) {
	lines, err := LinkAppleLibrary("Tauri", "/pkg", "linux", swiftrs.Deps{})
	if err != nil || len(lines) != 0 {
		t.Fatalf("expected nil no-op on linux, got lines=%v err=%v", lines, err)
	}
}

func TestLinkSwiftLibraryHidesSDKROOTWithoutMutatingHost(t *testing.T) {
	t.Setenv("SDKROOT", "/ambient")
	var childEnvs [][]string
	var infoTargets []string
	env := &fakeEnv{m: map[string]string{
		"SDKROOT":               "/orig/sdk",
		"CARGO_CFG_TARGET_ARCH": "aarch64",
		"CARGO_CFG_TARGET_OS":   "ios",
		"TARGET":                "aarch64-apple-ios",
		"DEBUG":                 "false",
		"CARGO_MANIFEST_DIR":    "/repo",
		"OUT_DIR":               "/out",
		"PATH":                  "/custom/bin",
	}}
	deps := swiftrs.Deps{
		Env:      env,
		HostArch: "aarch64",
		Exists: func(p string) bool {
			return p == "/repo/jump/../mobile/ios-api/Package.swift"
		},
		Run: func(spec swiftrs.CmdSpec) (swiftrs.CmdResult, error) {
			childEnvs = append(childEnvs, spec.Env)
			switch spec.Program {
			case "swift":
				if slices.Contains(spec.Args, "-print-target-info") {
					infoTargets = append(infoTargets, spec.Args[1])
					return swiftrs.CmdResult{Stdout: fullSwiftInfoJSON()}, nil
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

	lines, err := LinkAppleLibrary("Tauri", "/repo/jump/../mobile/ios-api", "darwin", deps)
	if err != nil {
		t.Fatalf("LinkAppleLibrary: %v", err)
	}
	for i, ce := range childEnvs {
		for _, kv := range ce {
			if strings.HasPrefix(kv, "SDKROOT=") {
				t.Fatalf("child env %d leaked %q", i, kv)
			}
		}
		if !slices.Contains(ce, "PATH=/custom/bin") {
			t.Fatalf("child env %d missing requested PATH: %v", i, ce)
		}
	}
	// Neither the caller's Env nor the host process ambient SDKROOT may be mutated.
	if got, ok := env.Lookup("SDKROOT"); !ok || got != "/orig/sdk" {
		t.Fatalf("caller SDKROOT mutated: got=%q ok=%v", got, ok)
	}
	if got := os.Getenv("SDKROOT"); got != "/ambient" {
		t.Fatalf("host process SDKROOT mutated: got=%q", got)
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
	if _, err := LinkAppleLibrary("Tauri", "/repo/jump/../mobile/ios-api", "darwin", macDeps); err != nil {
		t.Fatalf("LinkAppleLibrary macos default: %v", err)
	}
	if !slices.Equal(infoTargets, []string{"arm64-apple-macosx10.13"}) {
		t.Fatalf("default macOS min target = %v, want [arm64-apple-macosx10.13]", infoTargets)
	}
}

func TestLinkXcodeLibraryIndependentDefaultsAndFlags(t *testing.T) {
	// Leaving Run nil while providing Env and Exists must NOT panic (fills Run independently).
	_, err := LinkAppleLibrary("NoSuchScheme", t.TempDir(), "darwin", swiftrs.Deps{
		Env:    &fakeEnv{m: map[string]string{"TARGET": "aarch64-apple-ios", "OUT_DIR": t.TempDir(), "PATH": "/nonexistent"}},
		Exists: func(string) bool { return false },
	})
	if err == nil || !strings.Contains(err.Error(), "failed to run xcodebuild") {
		t.Fatalf("expected clean xcodebuild exec error without panic, got %v", err)
	}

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

	lines, err := LinkAppleLibrary("MyLib", "/src", "darwin", swiftrs.Deps{
		Env:    &fakeEnv{m: map[string]string{"TARGET": "x86_64-unknown-linux-gnu"}},
		Exists: func(string) bool { return false },
	})
	if err != nil || len(lines) != 0 {
		t.Fatalf("expected no-op for linux target, got lines=%v err=%v", lines, err)
	}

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

	if _, err := LinkAppleLibrary("MyLib", "/src", "darwin", swiftrs.Deps{
		Env:    &fakeEnv{m: map[string]string{"TARGET": "aarch64-apple-ios", "OUT_DIR": "/out"}},
		Exists: func(string) bool { return false },
		Run: func(swiftrs.CmdSpec) (swiftrs.CmdResult, error) {
			return swiftrs.CmdResult{ExitCode: 65, Stderr: []byte("build failed detail")}, nil
		},
	}); err == nil || !strings.Contains(err.Error(), "build failed detail") {
		t.Fatalf("expected xcodebuild stderr in error, got %v", err)
	}
}

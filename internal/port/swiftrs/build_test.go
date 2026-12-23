// Copyright (c) 2022 Brendan Allan and The swift-rs contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package swiftrs

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type fakeEnv struct {
	m map[string]string
}

func newFakeEnv(m map[string]string) *fakeEnv {
	cp := make(map[string]string, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return &fakeEnv{m: cp}
}

func (e *fakeEnv) Lookup(k string) (string, bool) {
	v, ok := e.m[k]
	return v, ok
}

func (e *fakeEnv) Set(k, v string) error {
	e.m[k] = v
	return nil
}

func (e *fakeEnv) Unset(k string) error {
	delete(e.m, k)
	return nil
}

type fakeDirEntry struct {
	name string
}

func (d fakeDirEntry) Name() string               { return d.name }
func (d fakeDirEntry) IsDir() bool                { return true }
func (d fakeDirEntry) Type() os.FileMode          { return os.ModeDir }
func (d fakeDirEntry) Info() (os.FileInfo, error) { return nil, nil }

func baseSwiftInfoJSON() []byte {
	return []byte(`{"target":{"triple":"arm64-apple-ios13.0","unversionedTriple":"arm64-apple-ios","moduleTriple":"arm64-apple-ios","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":["/usr/lib/swift","/sdk/usr/lib/swift"],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/res"}}`)
}

func TestTargetTriplesAndSDKs(t *testing.T) {
	cases := []struct {
		arch, osName, target string
		wantSDK, wantExt     string
		wantTriple           string
	}{
		{"aarch64", "macos", "aarch64-apple-darwin", "macosx", "osx", "arm64-apple-macosx10.13"},
		{"aarch64", "ios", "aarch64-apple-ios", "iphoneos", "ios", "arm64-apple-ios13.0"},
		{"aarch64", "ios", "aarch64-apple-ios-sim", "iphonesimulator", "iossim", "arm64-apple-ios13.0-simulator"},
		{"x86_64", "ios", "x86_64-apple-ios", "iphonesimulator", "iossim", "x86_64-apple-ios13.0-simulator"},
		{"aarch64", "visionos", "aarch64-apple-visionos", "xros", "xros", "arm64-apple-xros2.0"},
		{"aarch64", "visionos", "aarch64-apple-visionos-sim", "xrsimulator", "xrsimulator", "arm64-apple-xros2.0-simulator"},
	}
	for _, tc := range cases {
		env := newFakeEnv(map[string]string{
			"CARGO_CFG_TARGET_ARCH": tc.arch,
			"CARGO_CFG_TARGET_OS":   tc.osName,
			"TARGET":                tc.target,
		})
		rt, err := readRustTarget(env)
		if err != nil {
			t.Fatalf("%s: readRustTarget: %v", tc.target, err)
		}
		if rt.sdk.String() != tc.wantSDK {
			t.Errorf("%s: sdk=%q want %q", tc.target, rt.sdk.String(), tc.wantSDK)
		}
		if rt.sdk.clangLibExtension() != tc.wantExt {
			t.Errorf("%s: ext=%q want %q", tc.target, rt.sdk.clangLibExtension(), tc.wantExt)
		}
		iosMin, visMin := "13.0", "2.0"
		triple, err := rt.swiftTargetTriple("10.13", &iosMin, &visMin)
		if err != nil {
			t.Fatalf("%s: triple err: %v", tc.target, err)
		}
		if triple != tc.wantTriple {
			t.Errorf("%s: triple=%q want %q", tc.target, triple, tc.wantTriple)
		}
	}

	// Unsupported OS and missing env vars
	if _, err := readRustTarget(newFakeEnv(map[string]string{"CARGO_CFG_TARGET_ARCH": "aarch64", "CARGO_CFG_TARGET_OS": "linux", "TARGET": "x"})); err == nil {
		t.Fatal("expected error for unexpected target OS")
	}
	if _, err := readRustTarget(newFakeEnv(map[string]string{"CARGO_CFG_TARGET_OS": "ios", "TARGET": "aarch64-apple-ios"})); err == nil {
		t.Fatal("expected error for missing arch")
	}
	if _, err := readRustTarget(newFakeEnv(map[string]string{"CARGO_CFG_TARGET_ARCH": "aarch64", "TARGET": "aarch64-apple-ios"})); err == nil {
		t.Fatal("expected error for missing OS")
	}
	if _, err := readRustTarget(newFakeEnv(map[string]string{"CARGO_CFG_TARGET_ARCH": "aarch64", "CARGO_CFG_TARGET_OS": "ios"})); err == nil {
		t.Fatal("expected error for missing TARGET")
	}
	rtIOS := rustTarget{arch: "aarch64", os: osIOS, sdk: sdkIOS}
	if _, err := rtIOS.swiftTargetTriple("10.13", nil, nil); err == nil {
		t.Fatal("expected error for missing ios min version")
	}
	rtVis := rustTarget{arch: "aarch64", os: osVisionOS, sdk: sdkVisionOS}
	if _, err := rtVis.swiftTargetTriple("10.13", nil, nil); err == nil {
		t.Fatal("expected error for missing visionos min version")
	}
}

func TestClampIOSDeploymentTarget(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"arm64-apple-ios13.0", "arm64-apple-ios15.0"},
		{"arm64-apple-ios13.0-simulator", "arm64-apple-ios15.0-simulator"},
		{"arm64-apple-ios15.0", "arm64-apple-ios15.0"},
		{"arm64-apple-ios15.2", "arm64-apple-ios15.2"},
		{"arm64-apple-ios17.2-simulator", "arm64-apple-ios17.2-simulator"},
		{"arm64-apple-macosx10.13", "arm64-apple-macosx10.13"},
		{"arm64-apple-ios0.0", "arm64-apple-ios0.0"},
		{"arm64-apple-iosbad", "arm64-apple-iosbad"},
	}
	for _, tc := range cases {
		if got := clampIOSDeploymentTarget(tc.in, 15); got != tc.want {
			t.Errorf("clampIOSDeploymentTarget(%q, 15) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLinkPreXcode27(t *testing.T) {
	var calls []CmdSpec
	env := newFakeEnv(map[string]string{
		"CARGO_CFG_TARGET_ARCH": "aarch64",
		"CARGO_CFG_TARGET_OS":   "ios",
		"TARGET":                "aarch64-apple-ios-sim",
		"DEBUG":                 "true",
		"CARGO_MANIFEST_DIR":    "/repo",
		"OUT_DIR":               "/out",
		"SWIFT_RS_CLANG":        "/opt/clang",
	})
	deps := Deps{
		Env:      env,
		HostArch: "arm64",
		Run: func(spec CmdSpec) (CmdResult, error) {
			calls = append(calls, spec)
			switch spec.Program {
			case "swift":
				if slices.Contains(spec.Args, "-print-target-info") {
					return CmdResult{Stdout: baseSwiftInfoJSON()}, nil
				}
				return CmdResult{}, nil
			case "/opt/clang":
				return CmdResult{Stdout: []byte("programs: =/p\nlibraries: =/clang/lib\n")}, nil
			case "xcrun":
				if slices.Contains(spec.Args, "--show-sdk-path") {
					return CmdResult{Stdout: []byte("/sdk/iphonesimulator\n")}, nil
				}
				return CmdResult{Stdout: []byte("Xcode 16.4\n")}, nil
			default:
				return CmdResult{}, fmt.Errorf("unexpected cmd: %v", spec)
			}
		},
		Exists:  func(string) bool { return false },
		ReadDir: func(string) ([]os.DirEntry, error) { return nil, os.ErrNotExist },
	}

	lines, err := NewSwiftLinker("10.13").WithIOS("13.0").WithPackage("Tauri", "mobile/ios-api").Link(deps)
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	wantLines := []string{
		"cargo:rustc-link-search=native=/usr/lib/swift",
		"cargo:rustc-link-search=native=/sdk/usr/lib/swift",
		"cargo:rustc-link-lib=clang_rt.iossim",
		"cargo:rustc-link-search=/clang/lib/lib/darwin",
		"cargo:rerun-if-changed=/repo/mobile/ios-api",
		"cargo:rustc-link-search=native=/out/swift-rs/Tauri/arm64-apple-macosx/debug",
		"cargo:rustc-link-lib=static=Tauri",
	}
	if !slices.Equal(lines, wantLines) {
		t.Fatalf("lines:\ngot =%v\nwant=%v", lines, wantLines)
	}
	// Verify legacy -Xswiftc flags (not --triple)
	var swiftBuild CmdSpec
	for _, c := range calls {
		if c.Program == "swift" && c.Args[0] == "build" {
			swiftBuild = c
		}
	}
	if !slices.Contains(swiftBuild.Args, "-Xswiftc") || slices.Contains(swiftBuild.Args, "--triple") {
		t.Fatalf("expected legacy -Xswiftc flags, got %v", swiftBuild.Args)
	}
	if swiftBuild.Dir != "mobile/ios-api" {
		t.Fatalf("swift build Dir = %q, want mobile/ios-api", swiftBuild.Dir)
	}
	if !slices.Contains(swiftBuild.Args, "arm64-apple-ios13.0-simulator") {
		t.Fatalf("expected unclamped ios13.0 target, got %v", swiftBuild.Args)
	}
}

func TestLinkXcode27AndGlobalize(t *testing.T) {
	nmOutput := strings.Join([]string{
		"SwiftRs.o:",
		"0000000000000000 t _retain_object",
		"/out/swift-rs/Tauri/out/Products/Release-iphoneos/libTauri.a(Tauri.o):",
		"0000000000000001 t _log_stdout",
		"0000000000000002 t _log_stdout",
		"0000000000000003 t _register_plugin",
		"0000000000000004 t ___swift_closure_destructor",
		"0000000000000005 t _foo_block_copy_helper",
		"0000000000000006 t _foo_block_destroy_helper",
		"0000000000000007 t _dup_sym",
		"0000000000000008 T _dup_sym",
		"0000000000000009 t _not-c-name",
		"0000000000000010 T _already_global",
		"0000000000000011 t _register_plugin", // already in candidates
		"0000000000000012 t _on_webview_created",
		"0000000000000013 t _run_plugin_command",
	}, "\n")

	var objcopyArgs []string
	var swiftBuildArgs []string
	productsArchive := "/out/swift-rs/Tauri/out/Products/Release-iphoneos/libTauri.a"
	objcopyPath := "/rust/sysroot/lib/rustlib/aarch64-apple-darwin/bin/llvm-objcopy"

	env := newFakeEnv(map[string]string{
		"CARGO_CFG_TARGET_ARCH": "aarch64",
		"CARGO_CFG_TARGET_OS":   "ios",
		"TARGET":                "aarch64-apple-ios",
		"DEBUG":                 "false",
		"CARGO_MANIFEST_DIR":    "/repo",
		"OUT_DIR":               "/out",
	})
	makeDeps := func(hasObjcopy bool, directExists bool) Deps {
		return Deps{
			Env:      env,
			HostArch: "aarch64",
			Run: func(spec CmdSpec) (CmdResult, error) {
				switch spec.Program {
				case "swift":
					if slices.Contains(spec.Args, "-print-target-info") {
						return CmdResult{Stdout: baseSwiftInfoJSON()}, nil
					}
					swiftBuildArgs = spec.Args
					return CmdResult{}, nil
				case "/usr/bin/clang":
					return CmdResult{Stdout: []byte("libraries: =/clang\n")}, nil
				case "xcrun":
					if slices.Contains(spec.Args, "--show-sdk-path") {
						return CmdResult{Stdout: []byte("/sdk/iphoneos\n")}, nil
					}
					return CmdResult{Stdout: []byte("Xcode 27.0\n")}, nil
				case "nm":
					return CmdResult{Stdout: []byte(nmOutput)}, nil
				case "rustc":
					return CmdResult{Stdout: []byte("/rust/sysroot\n")}, nil
				case objcopyPath:
					objcopyArgs = spec.Args
					return CmdResult{}, nil
				default:
					return CmdResult{}, fmt.Errorf("unexpected cmd: %v", spec)
				}
			},
			Exists: func(p string) bool {
				if p == "/out/swift-rs/Tauri/release/libTauri.a" {
					return directExists
				}
				if p == productsArchive {
					return !directExists
				}
				if p == objcopyPath {
					return hasObjcopy
				}
				return false
			},
			ReadDir: func(p string) ([]os.DirEntry, error) {
				if p == "/out/swift-rs/Tauri/out/Products" {
					return []os.DirEntry{fakeDirEntry{name: "Release-iphoneos"}}, nil
				}
				return nil, os.ErrNotExist
			},
		}
	}

	// Case 1: out/Products layout + objcopy present
	lines, err := NewSwiftLinker("10.13").WithIOS("13.0").WithPackage("Tauri", "mobile/ios-api").Link(makeDeps(true, false))
	if err != nil {
		t.Fatalf("Link xcode27: %v", err)
	}
	if !slices.Contains(swiftBuildArgs, "--triple") || !slices.Contains(swiftBuildArgs, "arm64-apple-ios15.0") {
		t.Fatalf("expected --triple arm64-apple-ios15.0, got %v", swiftBuildArgs)
	}
	if slices.Contains(swiftBuildArgs, "-Xswiftc") {
		t.Fatalf("unexpected -Xswiftc on xcode27 cross-compile: %v", swiftBuildArgs)
	}
	if !slices.Contains(lines, "cargo:rustc-link-search=native="+filepath.Dir(productsArchive)) {
		t.Fatalf("expected out/Products search path, got %v", lines)
	}
	wantObjcopy := []string{
		"--globalize-symbol=_on_webview_created",
		"--globalize-symbol=_run_plugin_command",
		productsArchive,
	}
	if !slices.Equal(objcopyArgs, wantObjcopy) {
		t.Fatalf("objcopyArgs = %v, want %v", objcopyArgs, wantObjcopy)
	}

	// Case 2: direct layout + missing objcopy warns
	lines2, err := NewSwiftLinker("10.13").WithIOS("13.0").WithPackage("Tauri", "mobile/ios-api").Link(makeDeps(false, true))
	if err != nil {
		t.Fatalf("Link xcode27 direct: %v", err)
	}
	if !slices.Contains(lines2, "cargo:rustc-link-search=native=/out/swift-rs/Tauri/release") {
		t.Fatalf("expected direct search path, got %v", lines2)
	}
	if !slices.Contains(lines2, "cargo:warning=swift-rs: llvm-objcopy not found (run `rustup component add llvm-tools`); @_cdecl symbols stay internalized on Xcode 27") {
		t.Fatalf("expected missing objcopy warning, got %v", lines2)
	}
}

func TestLinkErrorPaths(t *testing.T) {
	baseEnv := func() *fakeEnv {
		return newFakeEnv(map[string]string{
			"CARGO_CFG_TARGET_ARCH": "aarch64",
			"CARGO_CFG_TARGET_OS":   "ios",
			"TARGET":                "aarch64-apple-ios",
			"DEBUG":                 "true",
			"CARGO_MANIFEST_DIR":    "/repo",
			"OUT_DIR":               "/out",
		})
	}
	// Missing DEBUG
	e := baseEnv()
	_ = e.Unset("DEBUG")
	if _, err := NewSwiftLinker("10.13").WithIOS("13.0").Link(Deps{
		Env: e,
		Run: func(CmdSpec) (CmdResult, error) { return CmdResult{Stdout: baseSwiftInfoJSON()}, nil },
	}); err == nil {
		t.Fatal("expected error for missing DEBUG")
	}

	// Missing libraries: = line in clang
	if _, err := clangLinkSearchPath(Deps{
		Env: baseEnv(),
		Run: func(CmdSpec) (CmdResult, error) { return CmdResult{Stdout: []byte("programs: =/p\n")}, nil },
	}); err == nil {
		t.Fatal("expected error when clang omits libraries line")
	}

	// Non-zero clang exit
	if _, err := clangLinkSearchPath(Deps{
		Env: baseEnv(),
		Run: func(CmdSpec) (CmdResult, error) { return CmdResult{ExitCode: 1}, nil },
	}); err == nil {
		t.Fatal("expected error when clang fails")
	}

	// xcrun --show-sdk-path fails
	if _, err := NewSwiftLinker("10.13").WithIOS("13.0").WithPackage("Tauri", "p").Link(Deps{
		Env: baseEnv(),
		Run: func(spec CmdSpec) (CmdResult, error) {
			if spec.Program == "swift" {
				return CmdResult{Stdout: baseSwiftInfoJSON()}, nil
			}
			if spec.Program == "/usr/bin/clang" {
				return CmdResult{Stdout: []byte("libraries: =/c\n")}, nil
			}
			return CmdResult{ExitCode: 1}, nil
		},
	}); err == nil {
		t.Fatal("expected error when xcrun fails")
	}

	// swift build fails
	if _, err := NewSwiftLinker("10.13").WithIOS("13.0").WithPackage("Tauri", "p").Link(Deps{
		Env: baseEnv(),
		Run: func(spec CmdSpec) (CmdResult, error) {
			if spec.Program == "swift" && slices.Contains(spec.Args, "-print-target-info") {
				return CmdResult{Stdout: baseSwiftInfoJSON()}, nil
			}
			if spec.Program == "swift" {
				return CmdResult{ExitCode: 1}, nil
			}
			if spec.Program == "/usr/bin/clang" {
				return CmdResult{Stdout: []byte("libraries: =/c\n")}, nil
			}
			return CmdResult{Stdout: []byte("/sdk\n")}, nil
		},
	}); err == nil {
		t.Fatal("expected error when swift build fails")
	}

	// xcodeMajorVersion bad formats
	if _, ok := xcodeMajorVersion(Deps{Run: func(CmdSpec) (CmdResult, error) { return CmdResult{Stdout: []byte("Bad\n")}, nil }}); ok {
		t.Fatal("expected !ok for non-Xcode version line")
	}
	if _, ok := xcodeMajorVersion(Deps{Run: func(CmdSpec) (CmdResult, error) { return CmdResult{ExitCode: 1}, nil }}); ok {
		t.Fatal("expected !ok when xcodebuild fails")
	}
}

// Copyright (c) 2023 The swift-rs Developers
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package swiftrs

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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

func (e *fakeEnv) Environ() []string {
	out := make([]string, 0, len(e.m))
	for k, v := range e.m {
		out = append(out, k+"="+v)
	}
	return out
}

type fakeDirEntry struct {
	name string
}

func (d fakeDirEntry) Name() string               { return d.name }
func (d fakeDirEntry) IsDir() bool                { return true }
func (d fakeDirEntry) Type() os.FileMode          { return os.ModeDir }
func (d fakeDirEntry) Info() (os.FileInfo, error) { return nil, nil }

func baseSwiftInfoJSON() []byte {
	return []byte(`{"target":{"triple":"arm64-apple-ios13.0","unversionedTriple":"arm64-apple-ios","moduleTriple":"arm64-apple-ios","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":["/usr/lib/swift","/sdk/usr/lib/swift"],"runtimeLibraryImportPaths":["/sdk/usr/lib/swift"],"runtimeResourcePath":"/usr/lib/swift"},"extraField":{"ignored":true}}`)
}

func TestJoinPath(t *testing.T) {
	cases := []struct {
		base, elem, want string
	}{
		{"/repo", "mobile/ios-api", "/repo/mobile/ios-api"},
		{"/repo/", "mobile/ios-api", "/repo/mobile/ios-api"},
		{"/repo", "/repo/mobile/ios-api", "/repo/mobile/ios-api"},
		{"/repo", "/other/pkg", "/other/pkg"},
		{"/repo/jump/..", "mobile/ios-api", "/repo/jump/../mobile/ios-api"},
		{"/repo/a", "", "/repo/a/"},
		{"/repo/a/", "", "/repo/a/"},
		{"", "", ""},
		{"", "mobile/ios-api", "mobile/ios-api"},
	}
	for _, tc := range cases {
		if got := JoinPath(tc.base, tc.elem); got != tc.want {
			t.Errorf("JoinPath(%q, %q) = %q, want %q", tc.base, tc.elem, got, tc.want)
		}
	}
}

func TestParseSwiftTargetInfoStrict(t *testing.T) {
	// Valid full object with unknown extra fields (including repeated unknown keys) succeeds.
	if _, err := parseSwiftTargetInfo(baseSwiftInfoJSON()); err != nil {
		t.Fatalf("expected valid target info to parse: %v", err)
	}
	dupUnknown := `{"etc":1,"etc":2,"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false,"u":1,"u":2},"paths":{"runtimeLibraryPaths":["/swift"],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"x","p":1,"p":2}}`
	if _, err := parseSwiftTargetInfo([]byte(dupUnknown)); err != nil {
		t.Fatalf("repeated unknown fields should succeed like serde: %v", err)
	}
	// Positional array (sequence) form accepted like serde.
	seqJSON := `[["a","b","c",false],[["/swift"],[],"x"]]`
	seqInfo, err := parseSwiftTargetInfo([]byte(seqJSON))
	if err != nil {
		t.Fatalf("sequence form should succeed like serde: %v", err)
	}
	if !slices.Equal(seqInfo.Paths.RuntimeLibraryPaths, []string{"/swift"}) || seqInfo.Target.Triple != "a" || seqInfo.Paths.RuntimeResourcePath != "x" {
		t.Fatalf("sequence form decoded wrong values: %+v", seqInfo)
	}
	// Valid UTF-16 surrogate pair in string succeeds.
	validPair := `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":["/s/\ud83d\ude00"],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"x"}}`
	if _, err := parseSwiftTargetInfo([]byte(validPair)); err != nil {
		t.Fatalf("valid surrogate pair should succeed: %v", err)
	}

	invalid := []struct {
		name string
		json string
	}{
		{"empty_object", `{}`},
		{"lone_high_surrogate", `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":["\ud800"],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"x"}}`},
		{"lone_low_surrogate", `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":["\udc00"],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"x"}}`},
		{"high_surrogate_followed_by_non_low", `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":["\ud800\u0041"],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"x"}}`},
		{"seq_trailing_element", `[["a","b","c",false],[["/swift"],[],"x"],"extra"]`},
		{"seq_too_short", `[["a","b","c",false]]`},
		{"missing_paths", `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false}}`},
		{"missing_target", `{"paths":{"runtimeLibraryPaths":[],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
		{"null_target", `{"target":null,"paths":{"runtimeLibraryPaths":[],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
		{"missing_triple", `{"target":{"unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":[],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
		{"missing_unversioned", `{"target":{"triple":"a","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":[],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
		{"missing_module", `{"target":{"triple":"a","unversionedTriple":"b","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":[],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
		{"missing_rpath_bool", `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c"},"paths":{"runtimeLibraryPaths":[],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
		{"null_rpath_bool", `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":null},"paths":{"runtimeLibraryPaths":[],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
		{"missing_runtime_lib_paths", `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
		{"missing_import_paths", `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":[],"runtimeResourcePath":"/r"}}`},
		{"missing_resource_path", `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":[],"runtimeLibraryImportPaths":[]}}`},
		{"null_array", `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":null,"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
		{"case_mismatch_key", `{"Target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":[],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
		{"duplicate_top_key", `{"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"target":{"triple":"a","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":[],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
		{"duplicate_nested_key", `{"target":{"triple":"a","triple":"a2","unversionedTriple":"b","moduleTriple":"c","librariesRequireRPath":false},"paths":{"runtimeLibraryPaths":[],"runtimeLibraryImportPaths":[],"runtimeResourcePath":"/r"}}`},
	}
	for _, tc := range invalid {
		if _, err := parseSwiftTargetInfo([]byte(tc.json)); err == nil {
			t.Errorf("%s: expected error for invalid target info %s", tc.name, tc.json)
		}
	}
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

func TestLinkPreXcode27AndMixedArchAndAbsolutePkg(t *testing.T) {
	// Host is aarch64, target is x86_64 simulator; package path is absolute with jump/..
	var calls []CmdSpec
	env := newFakeEnv(map[string]string{
		"CARGO_CFG_TARGET_ARCH": "x86_64",
		"CARGO_CFG_TARGET_OS":   "ios",
		"TARGET":                "x86_64-apple-ios",
		"DEBUG":                 "true",
		"CARGO_MANIFEST_DIR":    "/repo/jump/..",
		"OUT_DIR":               "/out/link/..",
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
					// Return valid JSON with nonzero exit status: upstream still consumes stdout.
					return CmdResult{Stdout: baseSwiftInfoJSON(), ExitCode: 1}, nil
				}
				return CmdResult{}, nil
			case "/opt/clang":
				// Upstream split('=').nth(1) truncates at the second '='.
				return CmdResult{Stdout: []byte("programs: =/p\nlibraries: =/prefix=ver\n")}, nil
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

	absPkg := "/repo/jump/../mobile/ios-api"
	lines, err := NewSwiftLinker("10.13").WithIOS("13.0").WithPackage("Tauri", absPkg).Link(deps)
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	wantLines := []string{
		"cargo:rustc-link-search=native=/usr/lib/swift",
		"cargo:rustc-link-search=native=/sdk/usr/lib/swift",
		"cargo:rustc-link-lib=clang_rt.iossim",
		"cargo:rustc-link-search=/prefix/lib/darwin",
		"cargo:rerun-if-changed=/repo/jump/../mobile/ios-api",
		"cargo:rustc-link-search=native=/out/link/../swift-rs/Tauri/arm64-apple-macosx/debug",
		"cargo:rustc-link-lib=static=Tauri",
	}
	if !slices.Equal(lines, wantLines) {
		t.Fatalf("lines:\ngot =%v\nwant=%v", lines, wantLines)
	}
	var swiftBuild CmdSpec
	for _, c := range calls {
		if c.Program == "swift" && c.Args[0] == "build" {
			swiftBuild = c
		}
	}
	if !slices.Contains(swiftBuild.Args, "-Xswiftc") || slices.Contains(swiftBuild.Args, "--triple") {
		t.Fatalf("expected legacy -Xswiftc flags, got %v", swiftBuild.Args)
	}
	// Host arch (arm64), NOT target arch (x86_64), must be passed to --arch.
	archIdx := slices.Index(swiftBuild.Args, "--arch")
	if archIdx < 0 || swiftBuild.Args[archIdx+1] != "arm64" {
		t.Fatalf("expected host --arch arm64, got %v", swiftBuild.Args)
	}
	if swiftBuild.Dir != absPkg {
		t.Fatalf("swift build Dir = %q, want %q", swiftBuild.Dir, absPkg)
	}
	if !slices.Contains(swiftBuild.Args, "x86_64-apple-ios13.0-simulator") {
		t.Fatalf("expected target x86_64-apple-ios13.0-simulator, got %v", swiftBuild.Args)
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
		"0000000000000011 t _register_plugin",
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

func TestLinkErrorPathsAndDiagnostics(t *testing.T) {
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
	e := baseEnv()
	_ = e.Unset("DEBUG")
	if _, err := NewSwiftLinker("10.13").WithIOS("13.0").Link(Deps{
		Env: e,
		Run: func(CmdSpec) (CmdResult, error) { return CmdResult{Stdout: baseSwiftInfoJSON()}, nil },
	}); err == nil {
		t.Fatal("expected error for missing DEBUG")
	}

	// Partial lines include clang_rt link-lib before clang search fails.
	lines, err := NewSwiftLinker("10.13").WithIOS("13.0").Link(Deps{
		Env: baseEnv(),
		Run: func(spec CmdSpec) (CmdResult, error) {
			if spec.Program == "swift" {
				return CmdResult{Stdout: baseSwiftInfoJSON()}, nil
			}
			return CmdResult{Stdout: []byte("programs: =/p\n")}, nil
		},
	})
	if err == nil {
		t.Fatal("expected error when clang omits libraries line")
	}
	if !slices.Contains(lines, "cargo:rustc-link-lib=clang_rt.ios") {
		t.Fatalf("expected clang_rt.ios emitted before search error, got %v", lines)
	}

	if _, err := clangLinkSearchPath(Deps{
		Env: baseEnv(),
		Run: func(CmdSpec) (CmdResult, error) { return CmdResult{ExitCode: 1}, nil },
	}, nil); err == nil {
		t.Fatal("expected error when clang fails")
	}

	if _, err := NewSwiftLinker("10.13").WithIOS("13.0").WithPackage("Tauri", "p").Link(Deps{
		Env: baseEnv(),
		Run: func(spec CmdSpec) (CmdResult, error) {
			if spec.Program == "swift" {
				return CmdResult{Stdout: baseSwiftInfoJSON()}, nil
			}
			if spec.Program == "/usr/bin/clang" {
				return CmdResult{Stdout: []byte("libraries: =/c\n")}, nil
			}
			return CmdResult{ExitCode: 1, Stderr: []byte("sdk not found")}, nil
		},
	}); err == nil || !strings.Contains(err.Error(), "sdk not found") {
		t.Fatalf("expected xcrun stderr in error, got %v", err)
	}

	if _, err := NewSwiftLinker("10.13").WithIOS("13.0").WithPackage("Tauri", "p").Link(Deps{
		Env: baseEnv(),
		Run: func(spec CmdSpec) (CmdResult, error) {
			if spec.Program == "swift" && slices.Contains(spec.Args, "-print-target-info") {
				return CmdResult{Stdout: baseSwiftInfoJSON()}, nil
			}
			if spec.Program == "swift" {
				return CmdResult{ExitCode: 1, Stderr: []byte("error: cannot find type Foo")}, nil
			}
			if spec.Program == "/usr/bin/clang" {
				return CmdResult{Stdout: []byte("libraries: =/c\n")}, nil
			}
			return CmdResult{Stdout: []byte("/sdk\n")}, nil
		},
	}); err == nil || !strings.Contains(err.Error(), "cannot find type Foo") {
		t.Fatalf("expected swift stderr in error, got %v", err)
	}

	if _, ok := xcodeMajorVersion(Deps{Run: func(CmdSpec) (CmdResult, error) { return CmdResult{Stdout: []byte("Bad\n")}, nil }}, nil); ok {
		t.Fatal("expected !ok for non-Xcode version line")
	}
	if _, ok := xcodeMajorVersion(Deps{Run: func(CmdSpec) (CmdResult, error) { return CmdResult{ExitCode: 1}, nil }}, nil); ok {
		t.Fatal("expected !ok when xcodebuild fails")
	}

	// Launch error must be preserved in xcrun, swift build, and clang errors.
	launchErr := fmt.Errorf("permission denied boom")
	if _, err := NewSwiftLinker("10.13").WithIOS("13.0").WithPackage("Tauri", "p").Link(Deps{
		Env: baseEnv(),
		Run: func(spec CmdSpec) (CmdResult, error) {
			if spec.Program == "swift" {
				return CmdResult{Stdout: baseSwiftInfoJSON()}, nil
			}
			if spec.Program == "/usr/bin/clang" {
				return CmdResult{Stdout: []byte("libraries: =/c\n")}, nil
			}
			return CmdResult{}, launchErr
		},
	}); err == nil || !strings.Contains(err.Error(), "permission denied boom") {
		t.Fatalf("expected xcrun launch error preserved, got %v", err)
	}
	if _, err := clangLinkSearchPath(Deps{
		Env: baseEnv(),
		Run: func(CmdSpec) (CmdResult, error) { return CmdResult{}, launchErr },
	}, nil); err == nil || !strings.Contains(err.Error(), "permission denied boom") {
		t.Fatalf("expected clang launch error preserved, got %v", err)
	}
}

func TestRelativePathLookupAndRelativePkgDir(t *testing.T) {
	t.Run("exec_relative_path", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX shell script PATH execution is Unix-only; Swift linking runs on macOS")
		}
		// Case 1: PATH=tools resolves executable inside pkgDir without double-applying pkgDir.
		base := t.TempDir()
		pkgDir := JoinPath(base, "pkg")
		toolsDir := JoinPath(pkgDir, "tools")
		fallbackDir := JoinPath(base, "fallback")
		for _, d := range []string{toolsDir, fallbackDir} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		localTool := JoinPath(toolsDir, "mytool")
		fallbackTool := JoinPath(fallbackDir, "mytool")
		for _, f := range []string{localTool, fallbackTool} {
			if err := os.WriteFile(f, []byte("#!/bin/sh\necho "+f+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}

		// Single relative PATH entry finds local tool relative to child dir.
		res, err := execRunner(CmdSpec{
			Program: "mytool",
			Dir:     pkgDir,
			Env:     []string{"PATH=tools"},
		})
		if err != nil {
			t.Fatalf("execRunner with PATH=tools failed: %v", err)
		}
		if got := strings.TrimSpace(string(res.Stdout)); got != localTool {
			t.Fatalf("expected local tool %q, got %q", localTool, got)
		}

		// Relative PATH entry before absolute fallback must prefer the local tool.
		res2, err := execRunner(CmdSpec{
			Program: "mytool",
			Dir:     pkgDir,
			Env:     []string{"PATH=tools" + string(os.PathListSeparator) + fallbackDir},
		})
		if err != nil {
			t.Fatalf("execRunner with relative+fallback PATH failed: %v", err)
		}
		if got := strings.TrimSpace(string(res2.Stdout)); got != localTool {
			t.Fatalf("expected local tool %q before fallback, got %q", localTool, got)
		}
	})

	// Relative package path must pass raw pkg.path as cmd.Dir while emitting joined rerun-if-changed.
	var gotBuildDir string
	env := newFakeEnv(map[string]string{
		"CARGO_CFG_TARGET_ARCH": "aarch64",
		"CARGO_CFG_TARGET_OS":   "ios",
		"TARGET":                "aarch64-apple-ios",
		"DEBUG":                 "true",
		"CARGO_MANIFEST_DIR":    "/repo/jump/..",
		"OUT_DIR":               "/out",
	})
	lines, err := NewSwiftLinker("10.13").WithIOS("13.0").WithPackage("Tauri", "mobile/ios-api").Link(Deps{
		Env:      env,
		HostArch: "aarch64",
		Run: func(spec CmdSpec) (CmdResult, error) {
			switch spec.Program {
			case "swift":
				if slices.Contains(spec.Args, "-print-target-info") {
					return CmdResult{Stdout: baseSwiftInfoJSON()}, nil
				}
				gotBuildDir = spec.Dir
				return CmdResult{}, nil
			case "/usr/bin/clang":
				return CmdResult{Stdout: []byte("libraries: =/c\n")}, nil
			case "xcrun":
				if slices.Contains(spec.Args, "--show-sdk-path") {
					return CmdResult{Stdout: []byte("/sdk/iphoneos\n")}, nil
				}
				return CmdResult{Stdout: []byte("Xcode 16.4\n")}, nil
			}
			return CmdResult{}, nil
		},
		Exists: func(string) bool { return false },
	})
	if err != nil {
		t.Fatalf("Link relative pkg: %v", err)
	}
	if gotBuildDir != "mobile/ios-api" {
		t.Fatalf("swift build Dir = %q, want relative %q", gotBuildDir, "mobile/ios-api")
	}
	if !slices.Contains(lines, "cargo:rerun-if-changed=/repo/jump/../mobile/ios-api") {
		t.Fatalf("expected joined rerun-if-changed, got %v", lines)
	}
}

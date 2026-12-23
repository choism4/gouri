// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"runtime"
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

func TestEmbeddedIOSAPIFilesIncludingDotfiles(t *testing.T) {
	gi, err := fs.ReadFile(IOSAPIFiles, "mobile/ios-api/.gitignore")
	if err != nil {
		t.Fatalf("expected embedded .gitignore: %v", err)
	}
	diskGI, err := os.ReadFile("mobile/ios-api/.gitignore")
	if err != nil {
		t.Fatalf("read disk .gitignore: %v", err)
	}
	if !bytes.Equal(gi, diskGI) {
		t.Fatalf("embedded .gitignore differs from disk")
	}

	var total, srcSwift int
	err = fs.WalkDir(IOSAPIFiles, "mobile/ios-api", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		total++
		if strings.HasPrefix(path, "mobile/ios-api/Sources/") && strings.HasSuffix(path, ".swift") {
			srcSwift++
		}
		emb, err := fs.ReadFile(IOSAPIFiles, path)
		if err != nil {
			return err
		}
		disk, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(emb, disk) {
			t.Fatalf("embedded %s differs from disk", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir: %v", err)
	}
	if total != 12 {
		t.Fatalf("embedded mobile/ios-api file count = %d, want 12", total)
	}
	if srcSwift != 8 {
		t.Fatalf("embedded Sources swift count = %d, want 8", srcSwift)
	}
}

func TestLinkIOSControlFlowAndOrder(t *testing.T) {
	lines, err := LinkIOS("linux", swiftrs.Deps{})
	if err != nil || len(lines) != 0 {
		t.Fatalf("expected no-op on linux, got %v %v", lines, err)
	}

	if _, err := LinkIOS("darwin", swiftrs.Deps{Env: &fakeEnv{m: map[string]string{}}}); err == nil || !strings.Contains(err.Error(), "CARGO_CFG_TARGET_OS") {
		t.Fatalf("expected CARGO_CFG_TARGET_OS error, got %v", err)
	}

	lines, err = LinkIOS("darwin", swiftrs.Deps{Env: &fakeEnv{m: map[string]string{"CARGO_CFG_TARGET_OS": "macos"}}})
	if err != nil || len(lines) != 0 {
		t.Fatalf("expected no-op for macos target, got %v %v", lines, err)
	}

	if _, err := LinkIOS("darwin", swiftrs.Deps{Env: &fakeEnv{m: map[string]string{"CARGO_CFG_TARGET_OS": "ios"}}}); err == nil || !strings.Contains(err.Error(), "CARGO_MANIFEST_DIR is not set") {
		t.Fatalf("expected CARGO_MANIFEST_DIR error, got %v", err)
	}

	// Preserve jump/.. without cleaning and verify exact directive order with ios_library_path LAST.
	env := &fakeEnv{m: map[string]string{
		"CARGO_CFG_TARGET_OS":   "ios",
		"CARGO_CFG_TARGET_ARCH": "aarch64",
		"TARGET":                "aarch64-apple-ios",
		"DEBUG":                 "true",
		"CARGO_MANIFEST_DIR":    "/repo/jump/..",
		"OUT_DIR":               "/out",
	}}
	deps := swiftrs.Deps{
		Env:      env,
		HostArch: "aarch64",
		Exists: func(p string) bool {
			return p == "/repo/jump/../mobile/ios-api/Package.swift"
		},
		Run: func(spec swiftrs.CmdSpec) (swiftrs.CmdResult, error) {
			switch spec.Program {
			case "swift":
				if slices.Contains(spec.Args, "-print-target-info") {
					return swiftrs.CmdResult{Stdout: fullSwiftInfoJSON()}, nil
				}
				return swiftrs.CmdResult{}, nil
			case "/usr/bin/clang":
				return swiftrs.CmdResult{Stdout: []byte("libraries: =/c\n")}, nil
			case "xcrun":
				if slices.Contains(spec.Args, "--show-sdk-path") {
					return swiftrs.CmdResult{Stdout: []byte("/sdk/iphoneos\n")}, nil
				}
				return swiftrs.CmdResult{Stdout: []byte("Xcode 16.4\n")}, nil
			}
			return swiftrs.CmdResult{}, nil
		},
	}
	lines, err = LinkIOS("darwin", deps)
	if err != nil {
		t.Fatalf("LinkIOS: %v", err)
	}
	want := []string{
		"cargo:rustc-link-search=native=/rlib",
		"cargo:rustc-link-lib=clang_rt.ios",
		"cargo:rustc-link-search=/c/lib/darwin",
		"cargo:rerun-if-changed=/repo/jump/../mobile/ios-api",
		"cargo:rustc-link-search=native=/out/swift-rs/Tauri/arm64-apple-macosx/debug",
		"cargo:rustc-link-lib=static=Tauri",
		"cargo:ios_library_path=/repo/jump/../mobile/ios-api",
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("LinkIOS lines:\ngot =%v\nwant=%v", lines, want)
	}
}

// TestIOSDifferentialAgainstRealBuildScript runs on an Apple silicon macOS machine
// when GOURI_REAL_TAURI_BUILD_BIN points to a binary compiled from unmodified
// tauri 2.12.7 build.rs and GOURI_REAL_TAURI_MANIFEST points to the extracted crate.
func TestIOSDifferentialAgainstRealBuildScript(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("iOS linking differential test requires macOS (xcrun)")
	}
	bin := os.Getenv("GOURI_REAL_TAURI_BUILD_BIN")
	manifest := os.Getenv("GOURI_REAL_TAURI_MANIFEST")
	if bin == "" || manifest == "" {
		t.Skip("set GOURI_REAL_TAURI_BUILD_BIN and GOURI_REAL_TAURI_MANIFEST to compare against real tauri 2.12.7 build.rs on macOS")
	}

	// Keep only anchored cargo: lines belonging to this Swift package, preserving exact order.
	filter := func(lines []string, outDir string) []string {
		var out []string
		for _, l := range lines {
			if strings.HasPrefix(l, "cargo:ios_library_path=") ||
				strings.HasPrefix(l, "cargo:rustc-link-lib=") ||
				strings.HasPrefix(l, "cargo:rustc-link-search=") ||
				strings.HasPrefix(l, "cargo:warning=swift-rs:") ||
				(strings.HasPrefix(l, "cargo:rerun-if-changed=") && strings.Contains(l, "mobile/ios-api")) {
				out = append(out, strings.ReplaceAll(l, outDir, "__OUT__"))
			}
		}
		return out
	}

	scenarios := []struct {
		name          string
		env           map[string]string
		wantFail      bool
		wantRustStage string
		wantGoStage   string
	}{
		{
			name: "macos_target_noop",
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":   "macos",
				"CARGO_CFG_TARGET_ARCH": "aarch64",
				"TARGET":                "aarch64-apple-darwin",
				"CARGO_MANIFEST_DIR":    manifest,
			},
		},
		{
			name: "ios_device_arm64_debug",
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":   "ios",
				"CARGO_CFG_TARGET_ARCH": "aarch64",
				"TARGET":                "aarch64-apple-ios",
				"DEBUG":                 "true",
				"CARGO_MANIFEST_DIR":    manifest,
			},
		},
		{
			name: "ios_sim_arm64_debug",
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":   "ios",
				"CARGO_CFG_TARGET_ARCH": "aarch64",
				"TARGET":                "aarch64-apple-ios-sim",
				"DEBUG":                 "true",
				"CARGO_MANIFEST_DIR":    manifest,
			},
		},
		{
			name:          "ios_missing_manifest",
			wantFail:      true,
			wantRustStage: "build.rs:341",
			wantGoStage:   "CARGO_MANIFEST_DIR",
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":   "ios",
				"CARGO_CFG_TARGET_ARCH": "aarch64",
				"TARGET":                "aarch64-apple-ios",
				"DEBUG":                 "true",
			},
		},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			rOut, gOut := t.TempDir(), t.TempDir()
			buildEnv := func(out string) map[string]string {
				m := make(map[string]string, len(sc.env)+5)
				for _, pass := range []string{"PATH", "HOME", "TMPDIR", "DEVELOPER_DIR"} {
					if v, ok := os.LookupEnv(pass); ok {
						m[pass] = v
					}
				}
				for k, v := range sc.env {
					m[k] = v
				}
				m["OUT_DIR"] = out
				return m
			}
			rEnv := buildEnv(rOut)
			cmd := exec.Command(bin)
			cmd.Dir = manifest
			cmd.Env = nil
			for k, v := range rEnv {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
			var rStdout, rStderr bytes.Buffer
			cmd.Stdout = &rStdout
			cmd.Stderr = &rStderr
			rErr := cmd.Run()

			gEnv := buildEnv(gOut)
			gLines, gErr := LinkIOS("darwin", swiftrs.Deps{Env: &fakeEnv{m: gEnv}})

			if sc.wantFail {
				if rErr == nil {
					t.Fatalf("real build.rs unexpectedly succeeded (stdout=%s)", rStdout.String())
				}
				if gErr == nil {
					t.Fatal("Go LinkIOS unexpectedly succeeded")
				}
				if sc.wantRustStage != "" && !strings.Contains(rStderr.String(), sc.wantRustStage) {
					t.Fatalf("real build.rs failed at unexpected stage: want %q, stderr=%q", sc.wantRustStage, rStderr.String())
				}
				if sc.wantGoStage != "" && !strings.Contains(gErr.Error(), sc.wantGoStage) {
					t.Fatalf("Go LinkIOS failed at unexpected stage: want %q, err=%v", sc.wantGoStage, gErr)
				}
				return
			}
			if rErr != nil {
				t.Fatalf("real build.rs failed: %v stderr=%s", rErr, rStderr.String())
			}
			if gErr != nil {
				t.Fatalf("Go LinkIOS failed: %v", gErr)
			}

			rGot := filter(strings.Split(strings.TrimSpace(rStdout.String()), "\n"), rOut)
			gGot := filter(gLines, gOut)
			if !slices.Equal(rGot, gGot) {
				rj, _ := json.Marshal(rGot)
				gj, _ := json.Marshal(gGot)
				t.Fatalf("directives mismatch (order-sensitive):\nrust=%s\ngo  =%s", rj, gj)
			}
		})
	}
}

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

func TestLinkIOSControlFlow(t *testing.T) {
	// Non-macOS host is a no-op.
	lines, err := LinkIOS("linux", swiftrs.Deps{})
	if err != nil || len(lines) != 0 {
		t.Fatalf("expected no-op on linux, got %v %v", lines, err)
	}

	// Unset CARGO_CFG_TARGET_OS errors.
	if _, err := LinkIOS("darwin", swiftrs.Deps{Env: &fakeEnv{m: map[string]string{}}}); err == nil {
		t.Fatal("expected error for unset CARGO_CFG_TARGET_OS")
	}

	// Non-iOS target is a no-op.
	lines, err = LinkIOS("darwin", swiftrs.Deps{Env: &fakeEnv{m: map[string]string{"CARGO_CFG_TARGET_OS": "macos"}}})
	if err != nil || len(lines) != 0 {
		t.Fatalf("expected no-op for macos target, got %v %v", lines, err)
	}

	// Unset CARGO_MANIFEST_DIR errors explicitly.
	if _, err := LinkIOS("darwin", swiftrs.Deps{Env: &fakeEnv{m: map[string]string{"CARGO_CFG_TARGET_OS": "ios"}}}); err == nil || !strings.Contains(err.Error(), "CARGO_MANIFEST_DIR is not set") {
		t.Fatalf("expected CARGO_MANIFEST_DIR error, got %v", err)
	}

	// Full iOS invocation calls LinkAppleLibrary("Tauri", "<manifest>/mobile/ios-api") and emits ios_library_path.
	env := &fakeEnv{m: map[string]string{
		"CARGO_CFG_TARGET_OS":   "ios",
		"CARGO_CFG_TARGET_ARCH": "aarch64",
		"TARGET":                "aarch64-apple-ios",
		"DEBUG":                 "true",
		"CARGO_MANIFEST_DIR":    "/repo",
		"OUT_DIR":               "/out",
	}}
	deps := swiftrs.Deps{
		Env:      env,
		HostArch: "aarch64",
		Exists: func(p string) bool {
			return p == "/repo/mobile/ios-api/Package.swift"
		},
		Run: func(spec swiftrs.CmdSpec) (swiftrs.CmdResult, error) {
			switch spec.Program {
			case "swift":
				if slices.Contains(spec.Args, "-print-target-info") {
					return swiftrs.CmdResult{Stdout: []byte(`{"target":{},"paths":{"runtimeLibraryPaths":["/rlib"]}}`)}, nil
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
	if !slices.Contains(lines, "cargo:rustc-link-lib=static=Tauri") {
		t.Fatalf("missing static Tauri link directive in %v", lines)
	}
	if !slices.Contains(lines, "cargo:ios_library_path=/repo/mobile/ios-api") {
		t.Fatalf("missing ios_library_path directive in %v", lines)
	}
}

// TestIOSDifferentialAgainstRealBuildScript runs on a macOS runner when
// GOURI_REAL_TAURI_BUILD_BIN points to a binary compiled from unmodified
// tauri 2.12.7 build.rs and GOURI_REAL_TAURI_MANIFEST points to the extracted crate.
func TestIOSDifferentialAgainstRealBuildScript(t *testing.T) {
	bin := os.Getenv("GOURI_REAL_TAURI_BUILD_BIN")
	manifest := os.Getenv("GOURI_REAL_TAURI_MANIFEST")
	if bin == "" || manifest == "" {
		t.Skip("set GOURI_REAL_TAURI_BUILD_BIN and GOURI_REAL_TAURI_MANIFEST to compare against real tauri 2.12.7 build.rs on macOS")
	}

	filter := func(lines []string, outDir string) []string {
		var out []string
		for _, l := range lines {
			if strings.HasPrefix(l, "cargo:ios_library_path=") ||
				strings.HasPrefix(l, "cargo:rustc-link-lib=") ||
				strings.HasPrefix(l, "cargo:rustc-link-search=") ||
				strings.HasPrefix(l, "cargo:warning=swift-rs:") ||
				strings.Contains(l, "mobile/ios-api") {
				out = append(out, strings.ReplaceAll(l, outDir, "__OUT__"))
			}
		}
		slices.Sort(out)
		return out
	}

	scenarios := []struct {
		name     string
		env      map[string]string
		wantFail bool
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
			name:     "ios_missing_manifest",
			wantFail: true,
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
				m := make(map[string]string, len(sc.env)+1)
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
			// Preserve PATH/HOME/TMPDIR for swift/xcrun/clang on macOS.
			for _, pass := range []string{"PATH", "HOME", "TMPDIR", "DEVELOPER_DIR"} {
				if v, ok := os.LookupEnv(pass); ok {
					cmd.Env = append(cmd.Env, pass+"="+v)
				}
			}
			for k, v := range rEnv {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
			var rStdout, rStderr bytes.Buffer
			cmd.Stdout = &rStdout
			cmd.Stderr = &rStderr
			rErr := cmd.Run()

			gEnv := buildEnv(gOut)
			for _, pass := range []string{"PATH", "HOME", "TMPDIR", "DEVELOPER_DIR"} {
				if v, ok := os.LookupEnv(pass); ok {
					if _, set := gEnv[pass]; !set {
						gEnv[pass] = v
					}
				}
			}
			gLines, gErr := LinkIOS("darwin", swiftrs.Deps{Env: &fakeEnv{m: gEnv}})

			if sc.wantFail {
				if rErr == nil {
					t.Fatalf("real build.rs unexpectedly succeeded (stdout=%s)", rStdout.String())
				}
				if gErr == nil {
					t.Fatal("Go LinkIOS unexpectedly succeeded")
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
				t.Fatalf("directives mismatch:\nrust=%s\ngo  =%s", rj, gj)
			}
		})
	}
}

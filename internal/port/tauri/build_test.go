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
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func mapEnv(m map[string]string) LookupEnv {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestEmbeddedFilesCompleteIncludingDotfiles(t *testing.T) {
	// Verify mobile/android/.gitignore is embedded via all:
	gi, err := fs.ReadFile(AndroidFiles, "mobile/android/.gitignore")
	if err != nil {
		t.Fatalf("expected embedded .gitignore: %v", err)
	}
	diskGI, err := os.ReadFile("mobile/android/.gitignore")
	if err != nil {
		t.Fatalf("read disk .gitignore: %v", err)
	}
	if !bytes.Equal(gi, diskGI) {
		t.Fatalf("embedded .gitignore mismatch: %q vs %q", gi, diskGI)
	}

	// Count all embedded files in mobile/android (29) and src/main .kt (23).
	var total, mainKT int
	err = fs.WalkDir(AndroidFiles, "mobile/android", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		total++
		if strings.HasPrefix(path, "mobile/android/src/main/") && strings.HasSuffix(path, ".kt") {
			mainKT++
		}
		emb, err := fs.ReadFile(AndroidFiles, path)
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
	if total != 29 {
		t.Fatalf("embedded mobile/android file count = %d, want 29", total)
	}
	if mainKT != 23 {
		t.Fatalf("embedded src/main .kt count = %d, want 23", mainKT)
	}

	// Verify TauriActivity.kt and proguard-tauri.pro.
	ta, err := fs.ReadFile(CodegenFiles, "mobile/android-codegen/TauriActivity.kt")
	if err != nil {
		t.Fatalf("ReadFile TauriActivity.kt: %v", err)
	}
	diskTA, _ := os.ReadFile("mobile/android-codegen/TauriActivity.kt")
	if !bytes.Equal(ta, diskTA) {
		t.Fatalf("embedded TauriActivity.kt mismatch")
	}

	diskPro, _ := os.ReadFile("mobile/proguard-tauri.pro")
	if ProguardTemplate != string(diskPro) {
		t.Fatalf("embedded proguard-tauri.pro mismatch")
	}
}

func TestMainTargetOSHandling(t *testing.T) {
	if _, err := Main(mapEnv(map[string]string{})); err == nil {
		t.Fatalf("expected error when CARGO_CFG_TARGET_OS is unset")
	}
	for _, osName := range []string{"", "linux", "macos", "ios", "windows"} {
		res, err := Main(mapEnv(map[string]string{
			"CARGO_CFG_TARGET_OS":              osName,
			"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "/nonexistent",
		}))
		if err != nil {
			t.Fatalf("target=%q unexpected err: %v", osName, err)
		}
		if len(res.Directives) != 0 || len(res.Written) != 0 {
			t.Fatalf("target=%q expected empty result, got %+v", osName, res)
		}
	}
}

func TestMainAndroidLibraryPathOnly(t *testing.T) {
	manifest := t.TempDir()
	res, err := Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS": "android",
		"CARGO_MANIFEST_DIR":  manifest,
	}))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	want := []string{"cargo:android_library_path=" + filepath.Join(manifest, "mobile/android")}
	if !slices.Equal(res.Directives, want) {
		t.Fatalf("directives = %v, want %v", res.Directives, want)
	}

	if _, err := Main(mapEnv(map[string]string{"CARGO_CFG_TARGET_OS": "android"})); err == nil {
		t.Fatalf("expected error when CARGO_MANIFEST_DIR is unset for android")
	}
}

func TestMainMissingAndEmptyEnv(t *testing.T) {
	outDir := t.TempDir()
	manifest := t.TempDir()
	project := t.TempDir()

	// Missing WRY_ANDROID_PACKAGE with out dir
	_, err := Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": outDir,
		"WRY_ANDROID_LIBRARY":              "app_lib",
		"CARGO_MANIFEST_DIR":               manifest,
	}))
	if err == nil || !strings.Contains(err.Error(), "`WRY_ANDROID_PACKAGE` is not set") {
		t.Fatalf("expected missing WRY_ANDROID_PACKAGE error, got %v", err)
	}

	// Missing WRY_ANDROID_LIBRARY with out dir
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": outDir,
		"WRY_ANDROID_PACKAGE":              "com.example.k12_app2",
		"CARGO_MANIFEST_DIR":               manifest,
	}))
	if err == nil || !strings.Contains(err.Error(), "`WRY_ANDROID_LIBRARY` is not set") {
		t.Fatalf("expected missing WRY_ANDROID_LIBRARY error, got %v", err)
	}

	// Empty out dir fails canonicalize
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "",
		"WRY_ANDROID_PACKAGE":              "com.example.k12_app2",
		"WRY_ANDROID_LIBRARY":              "app_lib",
		"CARGO_MANIFEST_DIR":               manifest,
	}))
	if err == nil || !strings.Contains(err.Error(), "Failed to canonicalize `WRY_ANDROID_KOTLIN_FILES_OUT_DIR` path ") {
		t.Fatalf("expected canonicalize error, got %v", err)
	}

	// Nonexistent out dir fails canonicalize
	missing := filepath.Join(outDir, "missing")
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": missing,
		"WRY_ANDROID_PACKAGE":              "com.example.k12_app2",
		"WRY_ANDROID_LIBRARY":              "app_lib",
		"CARGO_MANIFEST_DIR":               manifest,
	}))
	if err == nil || !strings.Contains(err.Error(), "Failed to canonicalize `WRY_ANDROID_KOTLIN_FILES_OUT_DIR` path "+missing) {
		t.Fatalf("expected canonicalize error, got %v", err)
	}

	// Missing CARGO_MANIFEST_DIR inside out dir branch
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": outDir,
		"WRY_ANDROID_PACKAGE":              "com.example.k12_app2",
		"WRY_ANDROID_LIBRARY":              "app_lib",
	}))
	if err == nil || !strings.Contains(err.Error(), "`CARGO_MANIFEST_DIR` is not set") {
		t.Fatalf("expected missing CARGO_MANIFEST_DIR error, got %v", err)
	}

	// Project path without app/ subdir fails when writing proguard-tauri.pro
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":             "android",
		"CARGO_MANIFEST_DIR":              manifest,
		"TAURI_ANDROID_PROJECT_PATH":      project,
		"TAURI_ANDROID_PACKAGE_UNESCAPED": "com.example.k12_app2",
	}))
	if err == nil || !strings.Contains(err.Error(), "failed to write proguard-tauri.pro") {
		t.Fatalf("expected proguard write error when app/ missing, got %v", err)
	}

	// Project path with TAURI_ANDROID_PACKAGE_UNESCAPED unset and WRY_ANDROID_PACKAGE unset fails
	if err := os.Mkdir(filepath.Join(project, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":        "android",
		"CARGO_MANIFEST_DIR":         manifest,
		"TAURI_ANDROID_PROJECT_PATH": project,
	}))
	if err == nil || !strings.Contains(err.Error(), "`WRY_ANDROID_PACKAGE` is not set") {
		t.Fatalf("expected missing WRY_ANDROID_PACKAGE error for proguard, got %v", err)
	}

	// Empty WRY_ANDROID_PACKAGE and WRY_ANDROID_LIBRARY are accepted when set.
	if err := os.MkdirAll(filepath.Join(manifest, "mobile/android-codegen"), 0o755); err != nil {
		t.Fatal(err)
	}
	resEmpty, err := Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"CARGO_MANIFEST_DIR":               manifest,
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": outDir,
		"WRY_ANDROID_PACKAGE":              "",
		"WRY_ANDROID_LIBRARY":              "",
	}))
	if err != nil {
		t.Fatalf("empty WRY_ANDROID_PACKAGE/LIBRARY should succeed, got %v", err)
	}
	if !slices.Contains(resEmpty.Directives, "cargo:android_library_path="+filepath.Join(manifest, "mobile/android")) {
		t.Fatalf("missing android_library_path directive: %v", resEmpty.Directives)
	}
}

func TestCodegenAndProguardSemantics(t *testing.T) {
	outDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	appDir := filepath.Join(project, "app")
	if err := os.Mkdir(appDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// First render of TauriActivity.kt
	pkg := "com.example.`in`.k12_app2"
	res1, err := RenderAndroidCodegen(outDir, pkg, "k12_app2_lib")
	if err != nil {
		t.Fatalf("RenderAndroidCodegen: %v", err)
	}
	taPath := filepath.Join(outDir, "TauriActivity.kt")
	if len(res1.Written) != 1 || res1.Written[0] != taPath {
		t.Fatalf("first render written=%v, want [%s]", res1.Written, taPath)
	}
	gotTA, _ := os.ReadFile(taPath)
	if !strings.HasPrefix(string(gotTA), "// Copyright 2019-2024") {
		t.Fatalf("TauriActivity.kt should not have an extra prepended header comment")
	}
	if !strings.Contains(string(gotTA), "package "+pkg+"\n") {
		t.Fatalf("TauriActivity.kt missing package substitution")
	}

	// Identical re-render must NOT rewrite (mtime preserved).
	oldTime := time.Date(2020, 2, 3, 4, 5, 6, 0, time.UTC)
	if err := os.Chtimes(taPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	res2, err := RenderAndroidCodegen(outDir, pkg, "k12_app2_lib")
	if err != nil {
		t.Fatalf("second RenderAndroidCodegen: %v", err)
	}
	if len(res2.Written) != 0 || len(res2.Unchanged) != 1 {
		t.Fatalf("second render written=%v unchanged=%v, want 0/1", res2.Written, res2.Unchanged)
	}
	fi, _ := os.Stat(taPath)
	if !fi.ModTime().Equal(oldTime) {
		t.Fatalf("TauriActivity.kt mtime changed: %v vs %v", fi.ModTime(), oldTime)
	}

	// Different content must rewrite.
	res3, err := RenderAndroidCodegen(outDir, "com.example.other_9", "other_9")
	if err != nil {
		t.Fatalf("third RenderAndroidCodegen: %v", err)
	}
	if len(res3.Written) != 1 {
		t.Fatalf("changed render should rewrite, got %+v", res3)
	}

	// Main with TAURI_ANDROID_PROJECT_PATH falls back to WRY_ANDROID_PACKAGE with backticks stripped.
	manifest := t.TempDir()
	codegenDir := filepath.Join(manifest, "mobile/android-codegen")
	if err := os.MkdirAll(codegenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codegenDir, "sample.kt"), []byte("p={{package}} l={{library}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	resM, err := Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"CARGO_MANIFEST_DIR":               manifest,
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": outDir,
		"WRY_ANDROID_PACKAGE":              "{{library}}`x`",
		"WRY_ANDROID_LIBRARY":              "lib_1",
		"TAURI_ANDROID_PROJECT_PATH":       project,
	}))
	if err != nil {
		t.Fatalf("Main: %v", err)
	}
	sampleGot, _ := os.ReadFile(filepath.Join(outDir, "sample.kt"))
	if string(sampleGot) != "p=lib_1`x` l=lib_1" {
		t.Fatalf("sample.kt got %q, want %q", string(sampleGot), "p=lib_1`x` l=lib_1")
	}
	proPath := filepath.Join(appDir, "proguard-tauri.pro")
	proGot, _ := os.ReadFile(proPath)
	if !strings.Contains(string(proGot), "-keep class {{library}}x.TauriActivity") {
		t.Fatalf("proguard fallback mismatch: %s", proGot)
	}
	if !slices.Contains(resM.Directives, "cargo:rerun-if-changed="+codegenDir) {
		t.Fatalf("missing rerun-if-changed for codegen dir in %v", resM.Directives)
	}
	canonOut, _ := canonicalizeOutDir(outDir)
	if !slices.Contains(resM.Directives, "cargo:rerun-if-changed="+filepath.Join(canonOut, "sample.kt")) {
		t.Fatalf("missing rerun-if-changed for sample.kt in %v", resM.Directives)
	}
	if !slices.Contains(resM.Directives, "cargo:android_library_path="+filepath.Join(manifest, "mobile/android")) {
		t.Fatalf("missing android_library_path directive in %v", resM.Directives)
	}

	// TAURI_ANDROID_PACKAGE_UNESCAPED overrides WRY_ANDROID_PACKAGE (even when empty string)
	// and proguard-tauri.pro is written UNCONDITIONALLY (mtime updated).
	if err := os.Chtimes(proPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":             "android",
		"CARGO_MANIFEST_DIR":              manifest,
		"TAURI_ANDROID_PROJECT_PATH":      project,
		"TAURI_ANDROID_PACKAGE_UNESCAPED": "",
	}))
	if err != nil {
		t.Fatalf("Main with empty TAURI_ANDROID_PACKAGE_UNESCAPED: %v", err)
	}
	proEmpty, _ := os.ReadFile(proPath)
	if !strings.Contains(string(proEmpty), "-keep class .TauriActivity") {
		t.Fatalf("expected empty package replacement, got %s", proEmpty)
	}
	// Re-run with same content and older mtime -> MUST rewrite!
	if err := os.Chtimes(proPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if _, err := RenderProguard(project, ""); err != nil {
		t.Fatalf("RenderProguard: %v", err)
	}
	pfi, _ := os.Stat(proPath)
	if !pfi.ModTime().After(oldTime) {
		t.Fatalf("proguard-tauri.pro should be unconditionally rewritten; mtime=%v old=%v", pfi.ModTime(), oldTime)
	}
}

func TestSymlinkCanonicalization(t *testing.T) {
	base := t.TempDir()
	realParent := filepath.Join(base, "real_parent")
	realOut := filepath.Join(realParent, "real")
	siblingOut := filepath.Join(realParent, "sibling")
	siblingApp := filepath.Join(siblingOut, "app")
	for _, d := range []string{realOut, siblingApp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	linkOut := filepath.Join(base, "link")
	if err := os.Symlink(realOut, linkOut); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	res, err := RenderAndroidCodegen(linkOut, "com.example.k12_app2", "k12_app2")
	if err != nil {
		t.Fatalf("RenderAndroidCodegen: %v", err)
	}
	wantCanon, _ := filepath.EvalSymlinks(realOut)
	if len(res.Written) != 1 || filepath.Dir(res.Written[0]) != wantCanon {
		t.Fatalf("expected canonical dir %s, got %v", wantCanon, res.Written)
	}

	// "link/../sibling" must follow the symlink before resolving "..".
	viaParent := linkOut + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "sibling"
	resSib, err := RenderAndroidCodegen(viaParent, "com.example.k12_app2", "k12_app2")
	if err != nil {
		t.Fatalf("RenderAndroidCodegen via symlink parent: %v", err)
	}
	wantSib, _ := filepath.EvalSymlinks(siblingOut)
	if len(resSib.Written) != 1 || filepath.Dir(resSib.Written[0]) != wantSib {
		t.Fatalf("expected sibling dir %s, got %v", wantSib, resSib.Written)
	}

	// "missing/../real_parent" must fail because "missing" does not exist.
	missingViaParent := filepath.Join(base, "missing") + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "real_parent"
	if _, err := RenderAndroidCodegen(missingViaParent, "com.example.k12_app2", "k12_app2"); err == nil {
		t.Fatalf("expected canonicalize error for %s", missingViaParent)
	}

	// RenderProguard must also follow "link/../sibling" without lexically cleaning projectDir.
	if _, err := RenderProguard(viaParent, "com.example.k12_app2"); err != nil {
		t.Fatalf("RenderProguard via symlink parent: %v", err)
	}
	if _, err := os.Stat(filepath.Join(siblingApp, "proguard-tauri.pro")); err != nil {
		t.Fatalf("expected proguard-tauri.pro in symlink-resolved sibling app/: %v", err)
	}
}

// TestDifferentialAgainstRealBuildScript runs when GOURI_REAL_TAURI_BUILD_BIN points
// to a binary compiled directly from the published tauri 2.12.7 build.rs, and
// GOURI_REAL_TAURI_MANIFEST points to the extracted tauri 2.12.7 crate directory.
func TestDifferentialAgainstRealBuildScript(t *testing.T) {
	bin := os.Getenv("GOURI_REAL_TAURI_BUILD_BIN")
	manifest := os.Getenv("GOURI_REAL_TAURI_MANIFEST")
	if bin == "" || manifest == "" {
		t.Skip("set GOURI_REAL_TAURI_BUILD_BIN and GOURI_REAL_TAURI_MANIFEST to compare against real tauri 2.12.7 build.rs")
	}

	type scenario struct {
		name       string
		env        map[string]string
		useProject bool
		createApp  bool
		wantFail   bool
	}

	runPair := func(t *testing.T, sc scenario, rustOut, goOut, rustProj, goProj string) {
		t.Helper()
		makeEnv := func(out, proj string) map[string]string {
			m := make(map[string]string, len(sc.env)+4)
			m["OUT_DIR"] = t.TempDir()
			for k, v := range sc.env {
				switch v {
				case "__OUT__":
					m[k] = out
				case "__PROJ__":
					m[k] = proj
				case "__MANIFEST__":
					m[k] = manifest
				default:
					m[k] = v
				}
			}
			return m
		}

		rEnv := makeEnv(rustOut, rustProj)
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

		gEnv := makeEnv(goOut, goProj)
		gRes, gErr := Main(mapEnv(gEnv))

		if sc.wantFail {
			if rErr == nil {
				t.Fatalf("real build.rs unexpectedly succeeded (stdout=%q)", rStdout.String())
			}
			if gErr == nil {
				t.Fatalf("Go Main unexpectedly succeeded")
			}
			return
		}
		if rErr != nil {
			t.Fatalf("real build.rs failed: %v stderr=%s", rErr, rStderr.String())
		}
		if gErr != nil {
			t.Fatalf("Go Main failed: %v", gErr)
		}

		// Compare codegen outputs.
		rDir, _ := os.ReadDir(rustOut)
		gDir, _ := os.ReadDir(goOut)
		if len(rDir) != len(gDir) {
			t.Fatalf("codegen count mismatch: rust=%d go=%d", len(rDir), len(gDir))
		}
		for i := range rDir {
			rb, _ := os.ReadFile(filepath.Join(rustOut, rDir[i].Name()))
			gb, _ := os.ReadFile(filepath.Join(goOut, gDir[i].Name()))
			if !bytes.Equal(rb, gb) {
				t.Fatalf("codegen content mismatch for %s", rDir[i].Name())
			}
		}

		// Compare proguard-tauri.pro if project path was used.
		if sc.useProject {
			rp, _ := os.ReadFile(filepath.Join(rustProj, "app", "proguard-tauri.pro"))
			gp, _ := os.ReadFile(filepath.Join(goProj, "app", "proguard-tauri.pro"))
			if !bytes.Equal(rp, gp) {
				t.Fatalf("proguard mismatch:\nrust=%q\ngo  =%q", rp, gp)
			}
		}

		// Compare Android-section cargo directives (real build.rs also emits cfg/acl lines).
		canonRust, _ := canonicalizeOutDir(rustOut)
		canonGo, _ := canonicalizeOutDir(goOut)
		filter := func(lines []string, dir string) []string {
			var out []string
			for _, l := range lines {
				if strings.HasPrefix(l, "cargo:android_library_path=") ||
					strings.Contains(l, "android-codegen") ||
					strings.Contains(l, dir) {
					out = append(out, strings.ReplaceAll(l, dir, "__OUT__"))
				}
			}
			slices.Sort(out)
			return out
		}
		rLines := filter(strings.Split(strings.TrimSpace(rStdout.String()), "\n"), canonRust)
		gLines := filter(gRes.Directives, canonGo)
		if !slices.Equal(rLines, gLines) {
			rj, _ := json.Marshal(rLines)
			gj, _ := json.Marshal(gLines)
			t.Fatalf("directives mismatch:\nrust=%s\ngo  =%s", rj, gj)
		}
	}

	scenarios := []scenario{
		{
			name: "non_android",
			env:  map[string]string{"CARGO_CFG_TARGET_OS": "linux", "CARGO_MANIFEST_DIR": "__MANIFEST__"},
		},
		{
			name: "android_lib_path_only",
			env:  map[string]string{"CARGO_CFG_TARGET_OS": "android", "CARGO_MANIFEST_DIR": "__MANIFEST__"},
		},
		{
			name:       "codegen_and_proguard_underscore_digit",
			useProject: true,
			createApp:  true,
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":              "android",
				"CARGO_MANIFEST_DIR":               "__MANIFEST__",
				"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "__OUT__",
				"WRY_ANDROID_PACKAGE":              "com.example.`in`.k12_app2",
				"WRY_ANDROID_LIBRARY":              "k12_app2_lib",
				"TAURI_ANDROID_PROJECT_PATH":       "__PROJ__",
			},
		},
		{
			name:       "proguard_override_no_wry_pkg",
			useProject: true,
			createApp:  true,
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":             "android",
				"CARGO_MANIFEST_DIR":              "__MANIFEST__",
				"TAURI_ANDROID_PROJECT_PATH":      "__PROJ__",
				"TAURI_ANDROID_PACKAGE_UNESCAPED": "com.example.custom_9",
			},
		},
		{
			name:     "missing_package",
			wantFail: true,
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":              "android",
				"CARGO_MANIFEST_DIR":               "__MANIFEST__",
				"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "__OUT__",
				"WRY_ANDROID_LIBRARY":              "lib",
			},
		},
		{
			name:     "missing_library",
			wantFail: true,
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":              "android",
				"CARGO_MANIFEST_DIR":               "__MANIFEST__",
				"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "__OUT__",
				"WRY_ANDROID_PACKAGE":              "com.example.a",
			},
		},
		{
			name:     "empty_out_dir",
			wantFail: true,
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":              "android",
				"CARGO_MANIFEST_DIR":               "__MANIFEST__",
				"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "",
				"WRY_ANDROID_PACKAGE":              "com.example.a",
				"WRY_ANDROID_LIBRARY":              "lib",
			},
		},
		{
			name:       "missing_project_app_dir",
			useProject: true,
			createApp:  false,
			wantFail:   true,
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":             "android",
				"CARGO_MANIFEST_DIR":              "__MANIFEST__",
				"TAURI_ANDROID_PROJECT_PATH":      "__PROJ__",
				"TAURI_ANDROID_PACKAGE_UNESCAPED": "com.example.a",
			},
		},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			rOut, gOut, rProj, gProj := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
			if sc.createApp {
				if err := os.Mkdir(filepath.Join(rProj, "app"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(filepath.Join(gProj, "app"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			runPair(t, sc, rOut, gOut, rProj, gProj)
		})
	}

	// Verify codegen skips identical rewrite while proguard-tauri.pro rewrites unconditionally.
	t.Run("rewrite_behavior", func(t *testing.T) {
		rOut, gOut, rProj, gProj := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
		if err := os.Mkdir(filepath.Join(rProj, "app"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(gProj, "app"), 0o755); err != nil {
			t.Fatal(err)
		}
		sc := scenario{
			useProject: true,
			createApp:  true,
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":              "android",
				"CARGO_MANIFEST_DIR":               "__MANIFEST__",
				"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "__OUT__",
				"WRY_ANDROID_PACKAGE":              "com.example.k12_app2",
				"WRY_ANDROID_LIBRARY":              "k12_app2",
				"TAURI_ANDROID_PROJECT_PATH":       "__PROJ__",
			},
		}
		runPair(t, sc, rOut, gOut, rProj, gProj)
		oldTime := time.Date(2020, 6, 1, 0, 0, 0, 0, time.UTC)
		for _, pair := range [][2]string{{rOut, rProj}, {gOut, gProj}} {
			os.Chtimes(filepath.Join(pair[0], "TauriActivity.kt"), oldTime, oldTime)
			os.Chtimes(filepath.Join(pair[1], "app", "proguard-tauri.pro"), oldTime, oldTime)
		}
		runPair(t, sc, rOut, gOut, rProj, gProj)
		for _, pair := range [][2]string{{rOut, rProj}, {gOut, gProj}} {
			taInfo, _ := os.Stat(filepath.Join(pair[0], "TauriActivity.kt"))
			if !taInfo.ModTime().Equal(oldTime) {
				t.Fatalf("%s/TauriActivity.kt mtime changed: %v", pair[0], taInfo.ModTime())
			}
			proInfo, _ := os.Stat(filepath.Join(pair[1], "app", "proguard-tauri.pro"))
			if !proInfo.ModTime().After(oldTime) {
				t.Fatalf("%s/app/proguard-tauri.pro was not unconditionally rewritten: %v", pair[1], proInfo.ModTime())
			}
		}
	})
}

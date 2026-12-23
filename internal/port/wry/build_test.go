// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package wry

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

func TestEmbeddedFilesComplete(t *testing.T) {
	entries, err := fs.ReadDir(KotlinFiles, "src/android/kotlin")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := []string{
		"Ipc.kt",
		"Logger.kt",
		"PermissionHelper.kt",
		"Rust.kt",
		"RustWebChromeClient.kt",
		"RustWebView.kt",
		"RustWebViewClient.kt",
		"WryActivity.kt",
		"proguard-wry.pro",
	}
	if !slices.Equal(names, want) {
		t.Fatalf("embedded files = %v, want %v", names, want)
	}
	for _, name := range names {
		emb, err := fs.ReadFile(KotlinFiles, "src/android/kotlin/"+name)
		if err != nil {
			t.Fatalf("ReadFile embedded %s: %v", name, err)
		}
		disk, err := os.ReadFile(filepath.Join("src/android/kotlin", name))
		if err != nil {
			t.Fatalf("ReadFile disk %s: %v", name, err)
		}
		if !bytes.Equal(emb, disk) {
			t.Fatalf("embedded %s differs from disk copy", name)
		}
	}
}

func TestSplitFileAtDot(t *testing.T) {
	cases := []struct {
		in, stem, ext string
	}{
		{"Ipc.kt", "Ipc", "kt"},
		{"proguard-wry.pro", "proguard-wry", "pro"},
		{"a.b.kt", "a.b", "kt"},
		{".gitignore", ".gitignore", ""},
		{"noext", "noext", ""},
		{"trailing.", "trailing", ""},
		{"..", "..", ""},
		{"..a", ".", "a"},
	}
	for _, tc := range cases {
		stem, ext := splitFileAtDot(tc.in)
		if stem != tc.stem || ext != tc.ext {
			t.Errorf("splitFileAtDot(%q) = (%q, %q), want (%q, %q)", tc.in, stem, ext, tc.stem, tc.ext)
		}
	}
}

func TestMainNonAndroidNoop(t *testing.T) {
	for _, target := range []string{"", "linux", "macos", "ios", "windows"} {
		res, err := Main(mapEnv(map[string]string{
			"CARGO_CFG_TARGET_OS":              target,
			"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "/nonexistent",
		}))
		if err != nil {
			t.Fatalf("target=%q unexpected err: %v", target, err)
		}
		if len(res.Directives) != 0 || len(res.Written) != 0 {
			t.Fatalf("target=%q expected empty result, got %+v", target, res)
		}
	}
}

func TestMainAndroidWithoutOutDir(t *testing.T) {
	res, err := Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS": "android",
	}))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	want := []string{
		"cargo:rerun-if-env-changed=WRY_ANDROID_PACKAGE",
		"cargo:rerun-if-env-changed=WRY_ANDROID_LIBRARY",
		"cargo:rerun-if-env-changed=WRY_ANDROID_KOTLIN_FILES_OUT_DIR",
	}
	if !slices.Equal(res.Directives, want) {
		t.Fatalf("directives = %v, want %v", res.Directives, want)
	}
}

func TestMainMissingAndEmptyEnv(t *testing.T) {
	outDir := t.TempDir()
	manifest := t.TempDir()

	// Missing WRY_ANDROID_PACKAGE
	_, err := Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": outDir,
		"WRY_ANDROID_LIBRARY":              "app_lib",
		"CARGO_MANIFEST_DIR":               manifest,
	}))
	if err == nil || !strings.Contains(err.Error(), "`WRY_ANDROID_PACKAGE` is not set") {
		t.Fatalf("expected missing WRY_ANDROID_PACKAGE error, got %v", err)
	}

	// Missing WRY_ANDROID_LIBRARY
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": outDir,
		"WRY_ANDROID_PACKAGE":              "com.example.app_1",
		"CARGO_MANIFEST_DIR":               manifest,
	}))
	if err == nil || !strings.Contains(err.Error(), "`WRY_ANDROID_LIBRARY` is not set") {
		t.Fatalf("expected missing WRY_ANDROID_LIBRARY error, got %v", err)
	}

	// Missing CARGO_MANIFEST_DIR
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": outDir,
		"WRY_ANDROID_PACKAGE":              "com.example.app_1",
		"WRY_ANDROID_LIBRARY":              "app_lib",
	}))
	if err == nil || !strings.Contains(err.Error(), "`CARGO_MANIFEST_DIR` is not set") {
		t.Fatalf("expected missing CARGO_MANIFEST_DIR error, got %v", err)
	}

	// Empty WRY_ANDROID_KOTLIN_FILES_OUT_DIR must fail canonicalize.
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "",
		"WRY_ANDROID_PACKAGE":              "com.example.app_1",
		"WRY_ANDROID_LIBRARY":              "app_lib",
		"CARGO_MANIFEST_DIR":               manifest,
	}))
	if err == nil || !strings.Contains(err.Error(), "Failed to canonicalize `WRY_ANDROID_KOTLIN_FILES_OUT_DIR` path ") {
		t.Fatalf("expected canonicalize error for empty path, got %v", err)
	}

	// Nonexistent out dir must fail canonicalize.
	missingDir := filepath.Join(outDir, "does-not-exist")
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": missingDir,
		"WRY_ANDROID_PACKAGE":              "com.example.app_1",
		"WRY_ANDROID_LIBRARY":              "app_lib",
		"CARGO_MANIFEST_DIR":               manifest,
	}))
	if err == nil || !strings.Contains(err.Error(), "Failed to canonicalize `WRY_ANDROID_KOTLIN_FILES_OUT_DIR` path "+missingDir) {
		t.Fatalf("expected canonicalize error for missing dir, got %v", err)
	}

	// Empty WRY_ANDROID_PACKAGE and WRY_ANDROID_LIBRARY are allowed when set.
	res, err := RenderAndroidKotlin(outDir, "", "", nil)
	if err != nil {
		t.Fatalf("empty pkg/lib should succeed, got %v", err)
	}
	if len(res.Written) != 9 {
		t.Fatalf("written = %d, want 9", len(res.Written))
	}
}

func TestRenderSubstitutionAndRewriteSemantics(t *testing.T) {
	outDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pkg := "com.example.`in`.my_app_1"
	lib := "my_app_1_lib"
	env := mapEnv(map[string]string{
		"WRY_IPC_CLASS_EXTENSION":               "// ipc ext",
		"WRY_RUSTWEBVIEW_CLASS_INIT":            "// webview init",
		"WRY_RUSTWEBVIEW_CLASS_EXTENSION":       "// webview ext",
		"WRY_RUSTWEBVIEWCLIENT_CLASS_EXTENSION": "// client ext",
		"WRY_WRYACTIVITY_CLASS_EXTENSION":       "// activity ext",
		"WRY_PROGUARD-WRY_CLASS_EXTENSION":      "// unused hyphen stem",
	})

	res1, err := RenderAndroidKotlin(outDir, pkg, lib, env)
	if err != nil {
		t.Fatalf("first render: %v", err)
	}
	if len(res1.Written) != 9 || len(res1.Unchanged) != 0 {
		t.Fatalf("first render written=%d unchanged=%d, want 9/0", len(res1.Written), len(res1.Unchanged))
	}
	if !slices.Contains(res1.Directives, "cargo:rerun-if-env-changed=WRY_PROGUARD-WRY_CLASS_EXTENSION") {
		t.Fatalf("expected hyphenated env var directive in %v", res1.Directives)
	}
	if !slices.Contains(res1.Directives, "cargo:rerun-if-env-changed=WRY_PROGUARD-WRY_CLASS_INIT") {
		t.Fatalf("expected hyphenated init env var directive in %v", res1.Directives)
	}

	ipc, _ := os.ReadFile(filepath.Join(outDir, "Ipc.kt"))
	if !strings.HasPrefix(string(ipc), "/* THIS FILE IS AUTO-GENERATED. DO NOT MODIFY!! */\n\n") {
		t.Fatalf("Ipc.kt missing kt comment header")
	}
	if !strings.Contains(string(ipc), "package "+pkg+"\n") {
		t.Fatalf("Ipc.kt missing escaped package")
	}
	if !strings.Contains(string(ipc), "// ipc ext") {
		t.Fatalf("Ipc.kt missing class extension")
	}

	rust, _ := os.ReadFile(filepath.Join(outDir, "Rust.kt"))
	if !strings.Contains(string(rust), `System.loadLibrary("my_app_1_lib")`) {
		t.Fatalf("Rust.kt missing library replacement")
	}

	wv, _ := os.ReadFile(filepath.Join(outDir, "RustWebView.kt"))
	if !strings.Contains(string(wv), "// webview init") || !strings.Contains(string(wv), "// webview ext") {
		t.Fatalf("RustWebView.kt missing init/extension replacement")
	}

	pro, _ := os.ReadFile(filepath.Join(outDir, "proguard-wry.pro"))
	if !strings.HasPrefix(string(pro), "# THIS FILE IS AUTO-GENERATED. DO NOT MODIFY!!\n\n") {
		t.Fatalf("proguard-wry.pro missing pro comment header")
	}
	if strings.Contains(string(pro), "`") || !strings.Contains(string(pro), "-keep class com.example.in.my_app_1.*") {
		t.Fatalf("proguard-wry.pro did not unescape backticks: %s", pro)
	}

	// Set an older mtime and re-render identically: must NOT rewrite.
	oldTime := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	ipcPath := filepath.Join(outDir, "Ipc.kt")
	if err := os.Chtimes(ipcPath, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	res2, err := RenderAndroidKotlin(outDir, pkg, lib, env)
	if err != nil {
		t.Fatalf("second render: %v", err)
	}
	if len(res2.Written) != 0 || len(res2.Unchanged) != 9 {
		t.Fatalf("second render written=%d unchanged=%d, want 0/9", len(res2.Written), len(res2.Unchanged))
	}
	fi, _ := os.Stat(ipcPath)
	if !fi.ModTime().Equal(oldTime) {
		t.Fatalf("identical file mtime changed: got %v want %v", fi.ModTime(), oldTime)
	}

	// Invalid UTF-8 in existing file must trigger rewrite (read_to_string fails).
	if err := os.WriteFile(ipcPath, []byte{0xff, 0xfe}, 0o644); err != nil {
		t.Fatalf("write invalid utf8: %v", err)
	}
	res3, err := RenderAndroidKotlin(outDir, pkg, lib, env)
	if err != nil {
		t.Fatalf("third render: %v", err)
	}
	if len(res3.Written) != 1 || res3.Written[0] != ipcPath {
		t.Fatalf("invalid UTF-8 file should be rewritten, got written=%v", res3.Written)
	}

	// Changed env value must rewrite only the affected file.
	wvPath := filepath.Join(outDir, "RustWebView.kt")
	res4, err := RenderAndroidKotlin(outDir, pkg, lib, mapEnv(map[string]string{
		"WRY_IPC_CLASS_EXTENSION":               "// ipc ext",
		"WRY_RUSTWEBVIEW_CLASS_INIT":            "// webview init v2",
		"WRY_RUSTWEBVIEW_CLASS_EXTENSION":       "// webview ext",
		"WRY_RUSTWEBVIEWCLIENT_CLASS_EXTENSION": "// client ext",
		"WRY_WRYACTIVITY_CLASS_EXTENSION":       "// activity ext",
	}))
	if err != nil {
		t.Fatalf("fourth render: %v", err)
	}
	if len(res4.Written) != 1 || res4.Written[0] != wvPath {
		t.Fatalf("changed init should rewrite only RustWebView.kt, got %v", res4.Written)
	}

	// Same-length change must still rewrite (catches length-only comparison bugs).
	res5, err := RenderAndroidKotlin(outDir, pkg, lib, mapEnv(map[string]string{
		"WRY_IPC_CLASS_EXTENSION":               "// ipc ext",
		"WRY_RUSTWEBVIEW_CLASS_INIT":            "// webview init v3",
		"WRY_RUSTWEBVIEW_CLASS_EXTENSION":       "// webview ext",
		"WRY_RUSTWEBVIEWCLIENT_CLASS_EXTENSION": "// client ext",
		"WRY_WRYACTIVITY_CLASS_EXTENSION":       "// activity ext",
	}))
	if err != nil {
		t.Fatalf("fifth render: %v", err)
	}
	if len(res5.Written) != 1 || res5.Written[0] != wvPath {
		t.Fatalf("same-length change should rewrite only RustWebView.kt, got %v", res5.Written)
	}
	wvGot, _ := os.ReadFile(wvPath)
	if !strings.Contains(string(wvGot), "// webview init v3") {
		t.Fatalf("same-length update was not written to RustWebView.kt")
	}
}

func TestUnknownExtensionQuirkAndReplacementOrder(t *testing.T) {
	manifest := t.TempDir()
	srcDir := filepath.Join(manifest, "src/android/kotlin")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Test literal "String::new()" quirk and sequential replacement order:
	// {{package}} replaced with "{{library}}", then {{library}} replaced with "real_lib".
	if err := os.WriteFile(filepath.Join(srcDir, "extra.txt"), []byte("p={{package}} u={{package-unescaped}} l={{library}} e={{class-extension}} i={{class-init}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	res, err := Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"CARGO_MANIFEST_DIR":               manifest,
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": outDir,
		"WRY_ANDROID_PACKAGE":              "{{library}}`x`",
		"WRY_ANDROID_LIBRARY":              "real_lib",
		"WRY_EXTRA_CLASS_EXTENSION":        "EXT",
		"WRY_EXTRA_CLASS_INIT":             "INIT",
	}))
	if err != nil {
		t.Fatalf("Main: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(outDir, "extra.txt"))
	want := "String::new()p=real_lib`x` u=real_libx l=real_lib e=EXT i=INIT"
	if string(got) != want {
		t.Fatalf("got %q, want %q", string(got), want)
	}
	canonOut, _ := canonicalizeOutDir(outDir)
	if !slices.Contains(res.Directives, "cargo:rerun-if-changed="+srcDir) {
		t.Fatalf("missing rerun-if-changed for src dir %s in %v", srcDir, res.Directives)
	}
	if !slices.Contains(res.Directives, "cargo:rerun-if-changed="+filepath.Join(canonOut, "extra.txt")) {
		t.Fatalf("missing rerun-if-changed for output file in %v", res.Directives)
	}

	// Verify {{package}} runs before {{package-unescaped}}:
	if err := os.WriteFile(filepath.Join(srcDir, "order.txt"), []byte("{{package}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"CARGO_MANIFEST_DIR":               manifest,
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": outDir,
		"WRY_ANDROID_PACKAGE":              "{{package-unescaped}}`z`",
		"WRY_ANDROID_LIBRARY":              "lib",
	}))
	if err != nil {
		t.Fatalf("Main order: %v", err)
	}
	gotOrder, _ := os.ReadFile(filepath.Join(outDir, "order.txt"))
	wantOrder := "String::new(){{package-unescaped}}z`z`"
	if string(gotOrder) != wantOrder {
		t.Fatalf("order got %q, want %q", string(gotOrder), wantOrder)
	}

	// Verify {{class-extension}} runs before {{class-init}}:
	if err := os.WriteFile(filepath.Join(srcDir, "extinit.txt"), []byte("{{class-extension}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Main(mapEnv(map[string]string{
		"CARGO_CFG_TARGET_OS":              "android",
		"CARGO_MANIFEST_DIR":               manifest,
		"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": outDir,
		"WRY_ANDROID_PACKAGE":              "com.example.a",
		"WRY_ANDROID_LIBRARY":              "lib",
		"WRY_EXTINIT_CLASS_EXTENSION":      "E={{class-init}}",
		"WRY_EXTINIT_CLASS_INIT":           "INITVAL",
	}))
	if err != nil {
		t.Fatalf("Main extinit: %v", err)
	}
	gotExtInit, _ := os.ReadFile(filepath.Join(outDir, "extinit.txt"))
	wantExtInit := "String::new()E=INITVAL"
	if string(gotExtInit) != wantExtInit {
		t.Fatalf("extinit got %q, want %q", string(gotExtInit), wantExtInit)
	}
}

func TestSymlinkCanonicalization(t *testing.T) {
	base := t.TempDir()
	realParent := filepath.Join(base, "real_parent")
	realOut := filepath.Join(realParent, "real")
	siblingOut := filepath.Join(realParent, "sibling")
	for _, d := range []string{realOut, siblingOut} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	linkOut := filepath.Join(base, "link")
	if err := os.Symlink(realOut, linkOut); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	res, err := RenderAndroidKotlin(linkOut, "com.example.app_1", "app_1", nil)
	if err != nil {
		t.Fatalf("RenderAndroidKotlin: %v", err)
	}
	wantCanon, _ := filepath.EvalSymlinks(realOut)
	for _, p := range res.Written {
		if filepath.Dir(p) != wantCanon {
			t.Fatalf("expected canonical dir %s, got %s", wantCanon, p)
		}
	}

	// "link/../sibling" must follow the symlink before resolving "..".
	viaParent := linkOut + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "sibling"
	resSib, err := RenderAndroidKotlin(viaParent, "com.example.app_1", "app_1", nil)
	if err != nil {
		t.Fatalf("RenderAndroidKotlin via symlink parent: %v", err)
	}
	wantSib, _ := filepath.EvalSymlinks(siblingOut)
	for _, p := range resSib.Written {
		if filepath.Dir(p) != wantSib {
			t.Fatalf("expected sibling dir %s, got %s", wantSib, p)
		}
	}

	// "missing/../real" must fail because "missing" does not exist.
	missingViaParent := filepath.Join(base, "missing") + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "real_parent"
	if _, err := RenderAndroidKotlin(missingViaParent, "com.example.app_1", "app_1", nil); err == nil {
		t.Fatalf("expected canonicalize error for %s", missingViaParent)
	}
}

// TestDifferentialAgainstRealBuildScript runs when GOURI_REAL_WRY_BUILD_BIN points
// to a compiled binary built directly from the published wry 0.57.4 build.rs, and
// GOURI_REAL_WRY_MANIFEST points to the extracted wry 0.57.4 crate directory.
func TestDifferentialAgainstRealBuildScript(t *testing.T) {
	bin := os.Getenv("GOURI_REAL_WRY_BUILD_BIN")
	manifest := os.Getenv("GOURI_REAL_WRY_MANIFEST")
	if bin == "" || manifest == "" {
		t.Skip("set GOURI_REAL_WRY_BUILD_BIN and GOURI_REAL_WRY_MANIFEST to compare against real wry 0.57.4 build.rs")
	}

	type scenario struct {
		name     string
		env      map[string]string
		wantFail bool
	}

	runPair := func(t *testing.T, sc scenario, rustOut, goOut string, seed func(dir string)) {
		t.Helper()
		if seed != nil {
			seed(rustOut)
			seed(goOut)
		}

		makeEnv := func(out string) map[string]string {
			m := make(map[string]string, len(sc.env)+2)
			for k, v := range sc.env {
				if v == "__OUT__" {
					m[k] = out
				} else if v == "__MANIFEST__" {
					m[k] = manifest
				} else {
					m[k] = v
				}
			}
			return m
		}

		rEnvMap := makeEnv(rustOut)
		cmd := exec.Command(bin)
		cmd.Env = nil
		for k, v := range rEnvMap {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
		var rStdout, rStderr bytes.Buffer
		cmd.Stdout = &rStdout
		cmd.Stderr = &rStderr
		rErr := cmd.Run()

		gEnvMap := makeEnv(goOut)
		gRes, gErr := renderManifest(mapEnv(gEnvMap), false)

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

		rDir, _ := os.ReadDir(rustOut)
		gDir, _ := os.ReadDir(goOut)
		if len(rDir) != len(gDir) {
			t.Fatalf("file count mismatch: rust=%d go=%d", len(rDir), len(gDir))
		}
		for i := range rDir {
			if rDir[i].Name() != gDir[i].Name() {
				t.Fatalf("file name mismatch: rust=%q go=%q", rDir[i].Name(), gDir[i].Name())
			}
			rb, _ := os.ReadFile(filepath.Join(rustOut, rDir[i].Name()))
			gb, _ := os.ReadFile(filepath.Join(goOut, gDir[i].Name()))
			if !bytes.Equal(rb, gb) {
				t.Fatalf("content mismatch for %s", rDir[i].Name())
			}
		}

		// Compare sorted cargo directives normalized for out dir path.
		canonRust, _ := canonicalizeOutDir(rustOut)
		canonGo, _ := canonicalizeOutDir(goOut)
		norm := func(lines []string, dir string) []string {
			out := make([]string, 0, len(lines))
			for _, l := range lines {
				if l == "" {
					continue
				}
				out = append(out, strings.ReplaceAll(l, dir, "__OUT__"))
			}
			slices.Sort(out)
			return out
		}
		rLines := norm(strings.Split(strings.TrimSpace(rStdout.String()), "\n"), canonRust)
		gLines := norm(gRes.Directives, canonGo)
		if !slices.Equal(rLines, gLines) {
			rj, _ := json.Marshal(rLines)
			gj, _ := json.Marshal(gLines)
			t.Fatalf("directives mismatch:\nrust=%s\ngo  =%s", rj, gj)
		}
	}

	scenarios := []scenario{
		{
			name: "non_android",
			env:  map[string]string{"CARGO_CFG_TARGET_OS": "linux"},
		},
		{
			name: "android_no_out_dir",
			env:  map[string]string{"CARGO_CFG_TARGET_OS": "android"},
		},
		{
			name: "basic_underscore_digit",
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":              "android",
				"CARGO_MANIFEST_DIR":               "__MANIFEST__",
				"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "__OUT__",
				"WRY_ANDROID_PACKAGE":              "com.example.k1_app2",
				"WRY_ANDROID_LIBRARY":              "k1_app2_lib",
			},
		},
		{
			name: "backticks_and_extensions",
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":                   "android",
				"CARGO_MANIFEST_DIR":                    "__MANIFEST__",
				"WRY_ANDROID_KOTLIN_FILES_OUT_DIR":      "__OUT__",
				"WRY_ANDROID_PACKAGE":                   "com.example.`in`.k1_app2",
				"WRY_ANDROID_LIBRARY":                   "k1_app2",
				"WRY_IPC_CLASS_EXTENSION":               "// ext ipc",
				"WRY_RUSTWEBVIEW_CLASS_INIT":            "// init wv",
				"WRY_RUSTWEBVIEW_CLASS_EXTENSION":       "// ext wv",
				"WRY_RUSTWEBVIEWCLIENT_CLASS_EXTENSION": "// ext client",
				"WRY_WRYACTIVITY_CLASS_EXTENSION":       "// ext act",
			},
		},
		{
			name: "replacement_order_and_empty_lib",
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":              "android",
				"CARGO_MANIFEST_DIR":               "__MANIFEST__",
				"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "__OUT__",
				"WRY_ANDROID_PACKAGE":              "pkg_{{library}}",
				"WRY_ANDROID_LIBRARY":              "",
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
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			runPair(t, sc, t.TempDir(), t.TempDir(), nil)
		})
	}

	// Verify identical-file no-rewrite (mtime preserved) and invalid-UTF-8 rewrite.
	t.Run("mtime_and_invalid_utf8", func(t *testing.T) {
		rOut, gOut := t.TempDir(), t.TempDir()
		sc := scenario{
			env: map[string]string{
				"CARGO_CFG_TARGET_OS":              "android",
				"CARGO_MANIFEST_DIR":               "__MANIFEST__",
				"WRY_ANDROID_KOTLIN_FILES_OUT_DIR": "__OUT__",
				"WRY_ANDROID_PACKAGE":              "com.example.k1_app2",
				"WRY_ANDROID_LIBRARY":              "k1_app2",
			},
		}
		runPair(t, sc, rOut, gOut, nil)
		oldTime := time.Date(2020, 6, 1, 0, 0, 0, 0, time.UTC)
		for _, d := range []string{rOut, gOut} {
			if err := os.Chtimes(filepath.Join(d, "Ipc.kt"), oldTime, oldTime); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(d, "Logger.kt"), []byte{0xff, 0xfe}, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		runPair(t, sc, rOut, gOut, nil)
		for _, d := range []string{rOut, gOut} {
			fi, _ := os.Stat(filepath.Join(d, "Ipc.kt"))
			if !fi.ModTime().Equal(oldTime) {
				t.Fatalf("%s/Ipc.kt mtime changed: %v", d, fi.ModTime())
			}
			lfi, _ := os.Stat(filepath.Join(d, "Logger.kt"))
			if lfi.Size() < 100 {
				t.Fatalf("%s/Logger.kt was not rewritten (size=%d)", d, lfi.Size())
			}
		}
	})
}

func TestCheckedIPCRender(t *testing.T) {
	d := t.TempDir()
	if _, err := RenderAndroidKotlin(d, "org.example", "probe", nil); err != nil {
		t.Fatal(err)
	}
	manifest := t.TempDir()
	if _, err := Main(mapEnv(map[string]string{"CARGO_CFG_TARGET_OS": "android", "CARGO_MANIFEST_DIR": ".", "WRY_ANDROID_KOTLIN_FILES_OUT_DIR": manifest, "WRY_ANDROID_PACKAGE": "org.example", "WRY_ANDROID_LIBRARY": "probe"})); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{d, manifest} {
		src, err := os.ReadFile(filepath.Join(dir, "Ipc.kt"))
		if err != nil {
			t.Fatal(err)
		}
		// Pin the contiguous control flow from provider registration through
		// dispatch. A dead main-frame check or bypassed sender check must fail.
		const listener = `        val allowed = ipcOrigin(key)?.lines()?.toSet().orEmpty()
        val unavailable = when {
            allowed.isEmpty() -> "no IPC handler or allowed origins"
            !WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER) ->
                "provider lacks WEB_MESSAGE_LISTENER"
            else -> null
        }
        if (unavailable != null) {
            if (warned.compareAndSet(false, true)) Log.w("wry", "window.ipc unavailable: $unavailable")
        } else {
            WebViewCompat.addWebMessageListener(webView, "ipc", allowed) { sourceView, message, origin, main, _ ->
                val sender = origin.toString().removeSuffix("/")
                if (sourceView !== webView || !main || origin.host == null || sender !in allowed) {
                    Log.w("wry", "IPC refused for frame or sender")
                    return@addWebMessageListener
                }
                val body = try { message.data } catch (_: IllegalStateException) { null }
                if (body != null) {
                    // The visible URL alone may describe a pending load. Take
                    // the committed history entry on the UI thread, before
                    // handing the immutable snapshot to the worker.
                    val url = webView.copyBackForwardList().currentItem?.url
                    val page = url?.let(Uri::parse)
                    if (url == null || page == null || webView.url != url ||
                        page.scheme != origin.scheme || page.host != origin.host || page.port != origin.port) {
                        Log.w("wry", "IPC refused for uncertain document")
                        return@addWebMessageListener
                    }
                    dispatcher.execute { Rust.ipc(key, url, body, origin.toString(), main) }
                } else Log.w("wry", "IPC refused for non-text message")
            }`
		if !strings.Contains(string(src), listener) || strings.Count(string(src), "Rust.ipc(") != 1 || strings.Contains(string(src), "addJavascriptInterface") || strings.Contains(string(src), "@JavascriptInterface") {
			t.Fatalf("unsafe listener in %s", dir)
		}
		rust, err := os.ReadFile(filepath.Join(dir, "Rust.kt"))
		if err != nil || !strings.Contains(string(rust), "fun ipc(webviewId: String, url: String, message: String, origin: String, main: Boolean)") {
			t.Fatal("missing checked JNI signature", err)
		}
	}
}

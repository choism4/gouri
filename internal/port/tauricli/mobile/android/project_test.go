// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package android

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	taurimobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

func setupGenerateInputs(t *testing.T, root, name, id, binary string, args []string, meta *cmandroid.Metadata, suffix *string) (*cmandroid.Config, *cmandroid.Metadata, *app.App, GenerateOptions) {
	t.Helper()
	a := makeTestApp(t, root, name, id)
	cfg, err := cmandroid.FromRaw(a, &cmandroid.Raw{MinSDKVersion: u32Ptr(24)})
	if err != nil {
		t.Fatal(err)
	}
	if meta == nil {
		m := cmandroid.DefaultMetadata()
		meta = &m
	}
	_ = binary
	_ = args
	_ = suffix
	return cfg, meta, a, GenerateOptions{SkipTargetsInstall: true}
}

func runGenerate(t *testing.T, cfg *cmandroid.Config, meta *cmandroid.Metadata, a *app.App, binary string, args []string, suffix *string, opts GenerateOptions) error {
	t.Helper()
	hbs, data := taurimobile.NewHandlebars(a)
	data.Insert("tauri-binary", binary)
	data.Insert("tauri-binary-args", args)
	data.Insert("tauri-binary-args-str", strings.Join(args, " "))
	data.Insert("android", cfg)
	if suffix != nil {
		data.Insert("android-debug-application-id-suffix", *suffix)
	}
	return Generate(cfg, meta, hbs, data, util.DefaultTextWrapper(), opts)
}

func walkHashes(t *testing.T, root string) map[string]string {
	t.Helper()
	out := make(map[string]string)
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestGenerateProjectAndGoHooks(t *testing.T) {
	root := t.TempDir()
	meta := cmandroid.DefaultMetadata()
	meta.AssetPacks = []cmandroid.AssetPackInfo{{Name: "pack_one", DeliveryType: "install-time"}}
	meta.AppPlugins = []string{"com.example.plugin"}
	meta.ProjectDependencies = []string{"com.example:gradle-plugin:1.0"}
	meta.AppDependencies = []string{"com.example:dep:1.0"}
	meta.AppDependenciesPlatform = []string{"com.example:bom:1.0"}
	srcAsset := filepath.Join(root, "extra.cfg")
	if err := os.WriteFile(srcAsset, []byte("cfg=1"), 0o644); err != nil {
		t.Fatal(err)
	}
	meta.AppSources = []string{"extra.cfg"}

	cfg, metaPtr, a, opts := setupGenerateInputs(t, root, "demo-app", "com.example.in.demo_2", "gouri", []string{"gouri", "android", "android-studio-script"}, &meta, strPtr(".debug"))
	var reportBuf bytes.Buffer
	var lines []string
	opts.ReportOut = &reportBuf
	opts.Println = func(s string) { lines = append(lines, s) }
	if err := runGenerate(t, cfg, metaPtr, a, "gouri", []string{"gouri", "android", "android-studio-script"}, strPtr(".debug"), opts); err != nil {
		t.Fatal(err)
	}

	dest := cfg.ProjectDir()
	if !slices.Equal(lines, []string{"Generating Android Studio project..."}) {
		t.Fatalf("println = %v", lines)
	}
	if !strings.Contains(reportBuf.String(), "APK from app bundle") {
		t.Fatalf("missing asset pack report: %q", reportBuf.String())
	}

	// Verify all 40 template files + 1 copied app_source landed.
	hashes := walkHashes(t, dest)
	if len(hashes) != 41 {
		t.Fatalf("expected 41 files (40 templates + extra.cfg), got %d", len(hashes))
	}
	for _, mustExist := range []string{
		".editorconfig",
		".gitignore",
		"app/.gitignore",
		"app/build.gradle.kts",
		"app/extra.cfg",
		"app/src/main/AndroidManifest.xml",
		"app/src/main/java/com/example/in/demo_2/MainActivity.kt",
		"buildSrc/src/main/java/com/example/in/demo_2/kotlin/RustPlugin.kt",
		"buildSrc/src/main/java/com/example/in/demo_2/kotlin/BuildTask.kt",
		"gradlew",
		"settings.gradle",
	} {
		if _, ok := hashes[mustExist]; !ok {
			t.Errorf("missing expected output file %s", mustExist)
		}
	}

	// Check assets directory created.
	if fi, err := os.Stat(filepath.Join(dest, "app/src/main/assets")); err != nil || !fi.IsDir() {
		t.Fatalf("app/src/main/assets missing: %v", err)
	}

	// Check gradlew executable mode on Unix.
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(dest, "gradlew"))
		if err != nil || fi.Mode().Perm()&0o111 == 0 {
			t.Fatalf("gradlew should be executable, got mode=%v err=%v", fi.Mode(), err)
		}
	}

	// Check MainActivity escapes Kotlin keyword "in".
	mainAct, _ := os.ReadFile(filepath.Join(dest, "app/src/main/java/com/example/in/demo_2/MainActivity.kt"))
	if !strings.Contains(string(mainAct), "package com.example.`in`.demo_2") {
		t.Fatalf("MainActivity package mismatch: %s", mainAct)
	}

	// Check Go RustPlugin.kt keeps task names & limits default ABIs to arm64-v8a + x86_64.
	rustPlugin, _ := os.ReadFile(filepath.Join(dest, "buildSrc/src/main/java/com/example/in/demo_2/kotlin/RustPlugin.kt"))
	for _, needle := range []string{
		`const val TASK_GROUP = "rust"`,
		`listOf("arm64-v8a", "x86_64")`,
		`listOf("arm64", "x86_64")`,
		`listOf("aarch64", "x86_64")`,
		`"rustBuildUniversal$profileCapitalized"`,
		`"rustBuild$targetArchCapitalized$profileCapitalized"`,
	} {
		if !strings.Contains(string(rustPlugin), needle) {
			t.Fatalf("Go RustPlugin.kt missing %q:\n%s", needle, rustPlugin)
		}
	}

	// Check Go BuildTask.kt maps both ABIs, passes only GOURI_ANDROID_* (not GOOS=android),
	// and uses a regular Kotlin string literal for executable and args.
	buildTask, _ := os.ReadFile(filepath.Join(dest, "buildSrc/src/main/java/com/example/in/demo_2/kotlin/BuildTask.kt"))
	for _, needle := range []string{
		`"aarch64", "aarch64-linux-android" -> "arm64-v8a"`,
		`"x86_64", "x86_64-linux-android" -> "x86_64"`,
		`environment("GOURI_ANDROID_TARGET", target)`,
		`environment("GOURI_ANDROID_ABI", abi)`,
		`environment("GOURI_ANDROID_RELEASE", release.toString())`,
		`val executable = "gouri"`,
	} {
		if !strings.Contains(string(buildTask), needle) {
			t.Fatalf("Go BuildTask.kt missing %q:\n%s", needle, buildTask)
		}
	}
	for _, forbidden := range []string{
		`environment("GOOS"`,
		`environment("GOARCH"`,
		`environment("CGO_ENABLED"`,
		`environment("CGO_LDFLAGS"`,
	} {
		if strings.Contains(string(buildTask), forbidden) {
			t.Fatalf("Go BuildTask.kt must not pass %s to CLI:\n%s", forbidden, buildTask)
		}
	}
}

func TestGenerateIdempotencyAndUserEdits(t *testing.T) {
	root := t.TempDir()
	cfg, meta, a, opts := setupGenerateInputs(t, root, "demo", "com.example.demo", "gouri-bin", []string{"gouri-bin", "android", "android-studio-script"}, nil, nil)
	if err := runGenerate(t, cfg, meta, a, "gouri-bin", []string{"gouri-bin", "android", "android-studio-script"}, nil, opts); err != nil {
		t.Fatal(err)
	}
	dest := cfg.ProjectDir()

	// 1. Edited manifest.
	manifestPath := filepath.Join(dest, "app/src/main/AndroidManifest.xml")
	editedManifest := []byte("<!-- USER EDIT MANIFEST -->\n<manifest/>\n")
	if err := os.WriteFile(manifestPath, editedManifest, 0o644); err != nil {
		t.Fatal(err)
	}
	// 2. Extra file.
	extraPath := filepath.Join(dest, "app/src/main/res/raw/user_extra.txt")
	if err := os.MkdirAll(filepath.Dir(extraPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extraPath, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 3. Changed MainActivity.kt.
	mainActPath := filepath.Join(dest, "app/src/main/java/com/example/demo/MainActivity.kt")
	editedMain := []byte("package com.example.demo // USER EDIT\n")
	if err := os.WriteFile(mainActPath, editedMain, 0o644); err != nil {
		t.Fatal(err)
	}
	// 4. Read-only files (gradle.properties, unchanged BuildTask.kt).
	roPath := filepath.Join(dest, "gradle.properties")
	roOrig, _ := os.ReadFile(roPath)
	roContent := append(roOrig, []byte("\n# READ ONLY\n")...)
	if err := os.WriteFile(roPath, roContent, 0o444); err != nil {
		t.Fatal(err)
	}
	buildTaskPath := filepath.Join(dest, "buildSrc/src/main/java/com/example/demo/kotlin/BuildTask.kt")
	if err := os.Chmod(buildTaskPath, 0o444); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Date(2020, 3, 4, 5, 6, 7, 0, time.UTC)
	if err := os.Chtimes(buildTaskPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	rustPluginPath := filepath.Join(dest, "buildSrc/src/main/java/com/example/demo/kotlin/RustPlugin.kt")
	t.Cleanup(func() {
		_ = os.Chmod(roPath, 0o644)
		_ = os.Chmod(buildTaskPath, 0o644)
	})

	// Run a second time with the same inputs.
	if err := runGenerate(t, cfg, meta, a, "gouri-bin", []string{"gouri-bin", "android", "android-studio-script"}, nil, opts); err != nil {
		t.Fatalf("second Generate failed: %v", err)
	}

	if got, _ := os.ReadFile(manifestPath); !bytes.Equal(got, editedManifest) {
		t.Fatalf("manifest overwritten: %q", got)
	}
	if got, _ := os.ReadFile(extraPath); string(got) != "keep me" {
		t.Fatalf("extra file altered: %q", got)
	}
	if got, _ := os.ReadFile(mainActPath); !bytes.Equal(got, editedMain) {
		t.Fatalf("MainActivity overwritten: %q", got)
	}
	if got, _ := os.ReadFile(roPath); !bytes.Equal(got, roContent) {
		t.Fatalf("read-only gradle.properties altered: %q", got)
	}
	if fi, _ := os.Stat(buildTaskPath); !fi.ModTime().Equal(oldTime) {
		t.Fatalf("unchanged read-only BuildTask.kt mtime changed: %v vs %v", fi.ModTime(), oldTime)
	}

	// BuildTask.kt updates when binary path changes (matches upstream project.rs:202).
	_ = os.Chmod(buildTaskPath, 0o644)
	if err := runGenerate(t, cfg, meta, a, "new-gouri-bin", []string{"new-gouri-bin", "android", "android-studio-script"}, nil, opts); err != nil {
		t.Fatalf("third Generate with new binary failed: %v", err)
	}
	btAfterUpdate, _ := os.ReadFile(buildTaskPath)
	if !strings.Contains(string(btAfterUpdate), `val executable = "new-gouri-bin"`) {
		t.Fatalf("BuildTask.kt did not update binary: %s", btAfterUpdate)
	}

	// User-modified RustPlugin.kt is refused with a clear error naming RustPlugin.kt,
	// leaving BOTH RustPlugin.kt and BuildTask.kt untouched.
	editedPlugin := []byte("// USER EDIT RUST PLUGIN\n")
	if err := os.WriteFile(rustPluginPath, editedPlugin, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runGenerate(t, cfg, meta, a, "other-gouri-bin", []string{"other-gouri-bin", "android", "android-studio-script"}, nil, opts); err == nil || !strings.Contains(err.Error(), "RustPlugin.kt") {
		t.Fatalf("expected refusal naming RustPlugin.kt, got %v", err)
	}
	if got, _ := os.ReadFile(rustPluginPath); !bytes.Equal(got, editedPlugin) {
		t.Fatalf("user-modified RustPlugin.kt was overwritten: %q", got)
	}
	if got, _ := os.ReadFile(buildTaskPath); !bytes.Equal(got, btAfterUpdate) {
		t.Fatalf("BuildTask.kt was modified despite refused RustPlugin.kt: %q", got)
	}
}

func TestGenerateMigratesUpstreamTauriProject(t *testing.T) {
	root := t.TempDir()
	cfg, meta, a, upOpts := setupGenerateInputs(t, root, "demo", "com.ex.demo", "cargo", []string{"tauri", "android", "android-studio-script"}, nil, nil)
	upOpts.UseUpstreamGradleHooks = true
	if err := runGenerate(t, cfg, meta, a, "cargo", []string{"tauri", "android", "android-studio-script"}, nil, upOpts); err != nil {
		t.Fatal(err)
	}
	dest := cfg.ProjectDir()
	rp := filepath.Join(dest, "buildSrc/src/main/java/com/ex/demo/kotlin/RustPlugin.kt")
	bt := filepath.Join(dest, "buildSrc/src/main/java/com/ex/demo/kotlin/BuildTask.kt")

	if b, _ := os.ReadFile(rp); !strings.Contains(string(b), `"armv7"`) {
		t.Fatalf("expected upstream RustPlugin.kt to contain armv7")
	}

	// Read-only upstream RustPlugin.kt refuses before BuildTask.kt is touched.
	if os.Geteuid() != 0 {
		origBT, _ := os.ReadFile(bt)
		if err := os.Chmod(rp, 0o444); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(rp, 0o644)
		_, _, _, goOpts := setupGenerateInputs(t, root, "demo", "com.ex.demo", "gouri", []string{"gouri", "android", "android-studio-script"}, nil, nil)
		if err := runGenerate(t, cfg, meta, a, "gouri", []string{"gouri", "android", "android-studio-script"}, nil, goOpts); err == nil {
			t.Fatal("expected refusal for read-only upstream RustPlugin.kt")
		}
		if gotBT, _ := os.ReadFile(bt); !bytes.Equal(gotBT, origBT) {
			t.Fatalf("BuildTask.kt was modified despite read-only RustPlugin.kt")
		}
		_ = os.Chmod(rp, 0o644)
	}

	// Writable exact upstream RustPlugin.kt is replaced together with BuildTask.kt.
	// 1. Injected failure via beforeCreateFile on RustPlugin.kt leaves BOTH files untouched.
	origRP, _ := os.ReadFile(rp)
	origBT, _ := os.ReadFile(bt)
	_, _, _, failHookOpts := setupGenerateInputs(t, root, "demo", "com.ex.demo", "gouri", []string{"gouri", "android", "android-studio-script"}, nil, nil)
	failHookOpts.beforeCreateFile = func(relPath string) error {
		if filepath.Base(relPath) == "RustPlugin.kt" {
			return fmt.Errorf("injected beforeCreateFile failure on %s", relPath)
		}
		return nil
	}
	if err := runGenerate(t, cfg, meta, a, "gouri", []string{"gouri", "android", "android-studio-script"}, nil, failHookOpts); err == nil {
		t.Fatal("expected injected beforeCreateFile error on RustPlugin.kt")
	}
	if gotRP, _ := os.ReadFile(rp); !bytes.Equal(gotRP, origRP) {
		t.Fatalf("RustPlugin.kt changed despite beforeCreateFile failure")
	}
	if gotBT, _ := os.ReadFile(bt); !bytes.Equal(gotBT, origBT) {
		t.Fatalf("BuildTask.kt changed despite beforeCreateFile failure on RustPlugin.kt")
	}

	// 2. Injected failure on the first rename (BuildTask.kt) leaves both files untouched.
	_, _, _, failR1Opts := setupGenerateInputs(t, root, "demo", "com.ex.demo", "gouri", []string{"gouri", "android", "android-studio-script"}, nil, nil)
	failR1Opts.renameFile = func(oldPath, newPath string) error {
		return fmt.Errorf("injected first rename failure for %s", newPath)
	}
	if err := runGenerate(t, cfg, meta, a, "gouri", []string{"gouri", "android", "android-studio-script"}, nil, failR1Opts); err == nil {
		t.Fatal("expected first rename failure")
	}
	if gotRP, _ := os.ReadFile(rp); !bytes.Equal(gotRP, origRP) {
		t.Fatalf("RustPlugin.kt changed after first rename failure")
	}
	if gotBT, _ := os.ReadFile(bt); !bytes.Equal(gotBT, origBT) {
		t.Fatalf("BuildTask.kt changed after first rename failure")
	}

	// 3. Injected failure on the second rename (RustPlugin.kt) restores BuildTask.kt.
	_, _, _, failR2Opts := setupGenerateInputs(t, root, "demo", "com.ex.demo", "gouri", []string{"gouri", "android", "android-studio-script"}, nil, nil)
	calls := 0
	failR2Opts.renameFile = func(oldPath, newPath string) error {
		calls++
		if calls == 2 {
			return fmt.Errorf("injected second rename failure for %s", newPath)
		}
		return os.Rename(oldPath, newPath)
	}
	if err := runGenerate(t, cfg, meta, a, "gouri", []string{"gouri", "android", "android-studio-script"}, nil, failR2Opts); err == nil || !strings.Contains(err.Error(), "restored") {
		t.Fatalf("expected second rename failure with rollback message, got %v", err)
	}
	if gotRP, _ := os.ReadFile(rp); !bytes.Equal(gotRP, origRP) {
		t.Fatalf("RustPlugin.kt changed after second rename failure")
	}
	if gotBT, _ := os.ReadFile(bt); !bytes.Equal(gotBT, origBT) {
		t.Fatalf("BuildTask.kt was not restored after second rename failure")
	}

	// 4. Injected failure on both second rename and rollback names both files and says a second run repairs them.
	_, _, _, failBothOpts := setupGenerateInputs(t, root, "demo", "com.ex.demo", "gouri", []string{"gouri", "android", "android-studio-script"}, nil, nil)
	calls = 0
	failBothOpts.renameFile = func(oldPath, newPath string) error {
		calls++
		if calls >= 2 {
			return fmt.Errorf("injected failure #%d for %s", calls, newPath)
		}
		return os.Rename(oldPath, newPath)
	}
	err := runGenerate(t, cfg, meta, a, "gouri", []string{"gouri", "android", "android-studio-script"}, nil, failBothOpts)
	if err == nil || !strings.Contains(err.Error(), "RustPlugin.kt") || !strings.Contains(err.Error(), "BuildTask.kt") || !strings.Contains(err.Error(), "re-run init") {
		t.Fatalf("expected double-failure error naming both files and repair guidance, got %v", err)
	}

	// 5. A subsequent clean run repairs the pair cleanly.
	_, _, _, goOpts := setupGenerateInputs(t, root, "demo", "com.ex.demo", "gouri", []string{"gouri", "android", "android-studio-script"}, nil, nil)
	if err := runGenerate(t, cfg, meta, a, "gouri", []string{"gouri", "android", "android-studio-script"}, nil, goOpts); err != nil {
		t.Fatalf("migration failed: %v", err)
	}
	gotRP, _ := os.ReadFile(rp)
	gotBT, _ := os.ReadFile(bt)
	if strings.Contains(string(gotRP), `"armv7"`) || !strings.Contains(string(gotRP), `listOf("arm64-v8a", "x86_64")`) {
		t.Fatalf("RustPlugin.kt not migrated:\n%s", gotRP)
	}
	if !strings.Contains(string(gotBT), "runGoBuild") {
		t.Fatalf("BuildTask.kt not migrated:\n%s", gotBT)
	}
}

func TestGenerateDanglingSymlinkAndQuoting(t *testing.T) {
	// Dangling symlink manifest is created through the symlink target.
	root := t.TempDir()
	cfg, meta, a, opts := setupGenerateInputs(t, root, "demo", "com.ex.demo", `/Users/a$b/"""/gouri`, []string{"a b", "$HOME", `q"uote`, `back\slash`, "e\u0301"}, nil, nil)
	dest := cfg.ProjectDir()
	shared := filepath.Join(root, "shared")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(shared, "manifest.xml")
	link := filepath.Join(dest, "app/src/main/AndroidManifest.xml")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := runGenerate(t, cfg, meta, a, `/Users/a$b/"""/gouri`, []string{"a b", "$HOME", `q"uote`, `back\slash`, "e\u0301"}, nil, opts); err != nil {
		t.Fatal(err)
	}
	if li, err := os.Lstat(link); err != nil || li.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("AndroidManifest.xml symlink was broken: err=%v mode=%v", err, li.Mode())
	}
	if b, err := os.ReadFile(target); err != nil || len(b) == 0 {
		t.Fatalf("dangling symlink target was not created: err=%v len=%d", err, len(b))
	}

	bt, _ := os.ReadFile(filepath.Join(dest, "buildSrc/src/main/java/com/ex/demo/kotlin/BuildTask.kt"))
	for _, want := range []string{
		`val executable = "/Users/a\$b/\"\"\"/gouri"`,
		`"a b"`,
		`"\$HOME"`,
		`"q\"uote"`,
		`"back\\slash"`,
		"\"e\u0301\"",
	} {
		if !strings.Contains(string(bt), want) {
			t.Fatalf("BuildTask.kt missing escaped literal %s:\n%s", want, bt)
		}
	}
}

func TestGenerateInterruptedAfterEveryFile(t *testing.T) {
	// Baseline clean generation.
	baseRoot := t.TempDir()
	baseCfg, baseMeta, baseApp, baseOpts := setupGenerateInputs(t, baseRoot, "demo", "com.ex.demo", "gouri", []string{"gouri", "android", "android-studio-script"}, nil, nil)
	if err := runGenerate(t, baseCfg, baseMeta, baseApp, "gouri", []string{"gouri", "android", "android-studio-script"}, nil, baseOpts); err != nil {
		t.Fatal(err)
	}
	wantHashes := walkHashes(t, baseCfg.ProjectDir())
	totalFiles := len(wantHashes)
	if totalFiles == 0 {
		t.Fatal("expected generated files")
	}

	for stopAt := 1; stopAt <= totalFiles; stopAt++ {
		root := t.TempDir()
		cfg, meta, a, opts := setupGenerateInputs(t, root, "demo", "com.ex.demo", "gouri", []string{"gouri", "android", "android-studio-script"}, nil, nil)
		count := 0
		opts.beforeCreateFile = func(relPath string) error {
			count++
			if count == stopAt {
				return fmt.Errorf("simulated stop at file %d (%s)", stopAt, relPath)
			}
			return nil
		}
		err := runGenerate(t, cfg, meta, a, "gouri", []string{"gouri", "android", "android-studio-script"}, nil, opts)
		if err == nil {
			t.Fatalf("stopAt=%d: expected simulated error", stopAt)
		}
		// No temp files left behind and no partial files written.
		if _, statErr := os.Stat(cfg.ProjectDir()); statErr == nil {
			gotPartial := walkHashes(t, cfg.ProjectDir())
			for rel, h := range gotPartial {
				if strings.Contains(filepath.Base(rel), ".gouri-tmp-") {
					t.Fatalf("stopAt=%d: leftover temp file %s", stopAt, rel)
				}
				if wantHashes[rel] != h {
					t.Fatalf("stopAt=%d: partial/corrupt file %s", stopAt, rel)
				}
			}
		}

		// Resume without failure -> exact match with baseline tree.
		opts.beforeCreateFile = nil
		if err := runGenerate(t, cfg, meta, a, "gouri", []string{"gouri", "android", "android-studio-script"}, nil, opts); err != nil {
			t.Fatalf("stopAt=%d: resume failed: %v", stopAt, err)
		}
		gotFull := walkHashes(t, cfg.ProjectDir())
		if !maps.Equal(gotFull, wantHashes) {
			t.Fatalf("stopAt=%d: resumed tree differs from baseline", stopAt)
		}
	}
}

func TestGenerateInterruptedFirstRun(t *testing.T) {
	root := t.TempDir()
	cfg, meta, a, opts := setupGenerateInputs(t, root, "demo", "com.example.demo", "gouri", []string{"gouri", "android", "android-studio-script"}, nil, nil)
	dest := cfg.ProjectDir()

	// Simulate an interrupted first run: only settings.gradle and a partial edited manifest exist.
	partialManifest := filepath.Join(dest, "app/src/main/AndroidManifest.xml")
	if err := os.MkdirAll(filepath.Dir(partialManifest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "settings.gradle"), []byte("// partial\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partialManifest, []byte("<manifest><!-- keep --></manifest>\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := runGenerate(t, cfg, meta, a, "gouri", []string{"gouri", "android", "android-studio-script"}, nil, opts); err != nil {
		t.Fatalf("resume Generate failed: %v", err)
	}

	hashes := walkHashes(t, dest)
	if len(hashes) != 40 {
		t.Fatalf("expected all 40 files after resuming interrupted run, got %d", len(hashes))
	}
	if got, _ := os.ReadFile(filepath.Join(dest, "settings.gradle")); string(got) != "// partial\n" {
		t.Fatalf("existing settings.gradle overwritten: %q", got)
	}
	if got, _ := os.ReadFile(partialManifest); string(got) != "<manifest><!-- keep --></manifest>\n" {
		t.Fatalf("existing manifest overwritten: %q", got)
	}
}

func TestMatchesCommittedRealCLIBasic(t *testing.T) {
	realDir := filepath.Join("..", "..", "testdata", "real_cli", "basic", "android")
	if _, err := os.Stat(realDir); err != nil {
		t.Skipf("real_cli basic fixture not present: %v", err)
	}
	root := t.TempDir()
	a, err := app.FromRaw(root, app.Raw{
		Name:         "my-app",
		StylizedName: strPtr("My App"),
		Identifier:   "com.acme.my-app",
	})
	// Note: Android identifiers cannot contain hyphens; real_cli/basic/android uses com.acme.my_app.
	_ = err
	a, err = app.FromRaw(root, app.Raw{
		Name:         "my-app",
		StylizedName: strPtr("My App"),
		Identifier:   "com.acme.my_app",
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := cmandroid.FromRaw(a, &cmandroid.Raw{MinSDKVersion: u32Ptr(24)})
	if err != nil {
		t.Fatal(err)
	}
	meta := cmandroid.DefaultMetadata()
	if err := runGenerate(t, cfg, &meta, a, "node", []string{"tauri", "android", "android-studio-script"}, nil, GenerateOptions{SkipTargetsInstall: true, UseUpstreamGradleHooks: true}); err != nil {
		t.Fatal(err)
	}
	realHashes := walkHashes(t, realDir)
	goHashes := walkHashes(t, cfg.ProjectDir())
	for rel, wantHash := range realHashes {
		gotHash, ok := goHashes[rel]
		if !ok {
			t.Errorf("missing generated file %s", rel)
		} else if gotHash != wantHash {
			rb, _ := os.ReadFile(filepath.Join(realDir, rel))
			gb, _ := os.ReadFile(filepath.Join(cfg.ProjectDir(), rel))
			t.Errorf("%s differs:\nreal=%q\ngo  =%q", rel, rb, gb)
		}
	}
}

// TestDifferentialAgainstRealTauriCLI compares generated trees file-by-file
// against an unmodified tauri-cli 2.12.6 `android init` output directory.
// Set GOURI_REAL_TAURI_CLI_DIR, GOURI_REAL_APP_NAME, GOURI_REAL_APP_ID,
// GOURI_REAL_BINARY, and GOURI_REAL_ARGS (comma-separated).
// Optional: GOURI_REAL_STYLIZED_NAME, GOURI_REAL_MIN_SDK, GOURI_REAL_DEBUG_SUFFIX.
func TestDifferentialAgainstRealTauriCLI(t *testing.T) {
	realDir := os.Getenv("GOURI_REAL_TAURI_CLI_DIR")
	if realDir == "" {
		t.Skip("set GOURI_REAL_TAURI_CLI_DIR to compare against unmodified tauri-cli 2.12.6")
	}
	appName := os.Getenv("GOURI_REAL_APP_NAME")
	appID := os.Getenv("GOURI_REAL_APP_ID")
	binary := os.Getenv("GOURI_REAL_BINARY")
	argsCSV := os.Getenv("GOURI_REAL_ARGS")
	args := strings.Split(argsCSV, ",")

	var stylized *string
	if s := os.Getenv("GOURI_REAL_STYLIZED_NAME"); s != "" {
		stylized = strPtr(s)
	}
	minSDK := uint32(24)
	if s := os.Getenv("GOURI_REAL_MIN_SDK"); s != "" {
		v, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			t.Fatalf("invalid GOURI_REAL_MIN_SDK %q: %v", s, err)
		}
		minSDK = uint32(v)
	}
	var suffix *string
	if s := os.Getenv("GOURI_REAL_DEBUG_SUFFIX"); s != "" {
		suffix = strPtr(s)
	}

	realHashes := walkHashes(t, realDir)
	makeApp := func(root string) *app.App {
		a, err := app.FromRaw(root, app.Raw{
			Name:         appName,
			StylizedName: stylized,
			Identifier:   appID,
		})
		if err != nil {
			t.Fatalf("app.FromRaw: %v", err)
		}
		return a
	}

	// 1. Upstream hook mode must match EVERY file byte-for-byte.
	goUpRoot := t.TempDir()
	aUp := makeApp(goUpRoot)
	cfgUp, err := cmandroid.FromRaw(aUp, &cmandroid.Raw{MinSDKVersion: u32Ptr(minSDK)})
	if err != nil {
		t.Fatal(err)
	}
	meta := cmandroid.DefaultMetadata()
	if err := runGenerate(t, cfgUp, &meta, aUp, binary, args, suffix, GenerateOptions{SkipTargetsInstall: true, UseUpstreamGradleHooks: true}); err != nil {
		t.Fatal(err)
	}
	goUpHashes := walkHashes(t, cfgUp.ProjectDir())
	var upDiffs []string
	allKeys := make(map[string]struct{})
	for k := range realHashes {
		allKeys[k] = struct{}{}
	}
	for k := range goUpHashes {
		allKeys[k] = struct{}{}
	}
	for k := range allKeys {
		if realHashes[k] != goUpHashes[k] {
			upDiffs = append(upDiffs, k)
		}
	}
	sort.Strings(upDiffs)
	if len(upDiffs) > 0 {
		for _, k := range upDiffs {
			rb, _ := os.ReadFile(filepath.Join(realDir, k))
			gb, _ := os.ReadFile(filepath.Join(cfgUp.ProjectDir(), k))
			t.Errorf("diff %s:\nreal=%q\ngo  =%q", k, rb, gb)
		}
		t.Fatalf("upstream-hook mode tree differs on %v", upDiffs)
	}

	// 2. Default Go hook mode must differ ONLY on RustPlugin.kt and BuildTask.kt.
	goHookRoot := t.TempDir()
	aHook := makeApp(goHookRoot)
	cfgHook, err := cmandroid.FromRaw(aHook, &cmandroid.Raw{MinSDKVersion: u32Ptr(minSDK)})
	if err != nil {
		t.Fatal(err)
	}
	if err := runGenerate(t, cfgHook, &meta, aHook, binary, args, suffix, GenerateOptions{SkipTargetsInstall: true}); err != nil {
		t.Fatal(err)
	}
	goHookHashes := walkHashes(t, cfgHook.ProjectDir())
	var hookDiffs []string
	for k := range allKeys {
		if realHashes[k] != goHookHashes[k] {
			hookDiffs = append(hookDiffs, k)
		}
	}
	sort.Strings(hookDiffs)
	pkgSlash := strings.ReplaceAll(appID, ".", "/")
	wantHookDiffs := []string{
		"buildSrc/src/main/java/" + pkgSlash + "/kotlin/BuildTask.kt",
		"buildSrc/src/main/java/" + pkgSlash + "/kotlin/RustPlugin.kt",
	}
	sort.Strings(wantHookDiffs)
	if !slices.Equal(hookDiffs, wantHookDiffs) {
		t.Fatalf("Go hook mode diffs = %v, want ONLY %v", hookDiffs, wantHookDiffs)
	}
}

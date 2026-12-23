// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package android

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	taurimobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

func strPtr(s string) *string { return &s }
func u32Ptr(v uint32) *uint32 { return &v }

type fakeDirEntry struct {
	name  string
	isDir bool
}

func (f fakeDirEntry) Name() string               { return f.name }
func (f fakeDirEntry) IsDir() bool                { return f.isDir }
func (f fakeDirEntry) Type() fs.FileMode          { if f.isDir { return fs.ModeDir }; return 0 }
func (f fakeDirEntry) Info() (fs.FileInfo, error) { return fakeFileInfo{name: f.name, isDir: f.isDir}, nil }

type fakeFileInfo struct {
	name  string
	isDir bool
}

func (f fakeFileInfo) Name() string { return f.name }
func (f fakeFileInfo) Size() int64  { return 0 }
func (f fakeFileInfo) Mode() fs.FileMode {
	if f.isDir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return f.isDir }
func (f fakeFileInfo) Sys() any           { return nil }

func makeTestApp(t *testing.T, root, name, id string) *app.App {
	t.Helper()
	a, err := app.FromRaw(root, app.Raw{Name: name, Identifier: id})
	if err != nil {
		t.Fatalf("app.FromRaw: %v", err)
	}
	return a
}

func TestGoBuildEnvAndTargets(t *testing.T) {
	targets := SupportedGoTargets()
	if len(targets) != 2 || targets[0].ABI != "arm64-v8a" || targets[1].ABI != "x86_64" {
		t.Fatalf("SupportedGoTargets = %+v", targets)
	}
	for _, tc := range []struct {
		target   string
		existing string
		wantArch string
		wantLD   string
	}{
		{"aarch64", "", "arm64", "-Wl,-z,max-page-size=16384"},
		{"aarch64-linux-android", "-L/foo", "arm64", "-L/foo -Wl,-z,max-page-size=16384"},
		{"x86_64", "-Wl,-z,max-page-size=16384 -lm", "amd64", "-Wl,-z,max-page-size=16384 -lm"},
		{"x86_64-linux-android", "", "amd64", "-Wl,-z,max-page-size=16384"},
	} {
		env, err := GoBuildEnvForTarget(tc.target, tc.existing)
		if err != nil {
			t.Fatalf("GoBuildEnvForTarget(%q): %v", tc.target, err)
		}
		if env["GOOS"] != "android" || env["GOARCH"] != tc.wantArch || env["CGO_ENABLED"] != "1" || env["CGO_LDFLAGS"] != tc.wantLD {
			t.Fatalf("env(%q, %q) = %v", tc.target, tc.existing, env)
		}
	}
	for _, bad := range []string{"armv7", "i686", "riscv64"} {
		if _, err := GoBuildEnvForTarget(bad, ""); err == nil {
			t.Fatalf("expected error for unsupported target %q", bad)
		}
	}
	if !strings.Contains(CmdlineToolsURLForOS("linux"), "linux") ||
		!strings.Contains(CmdlineToolsURLForOS("darwin"), "mac") ||
		!strings.Contains(CmdlineToolsURLForOS("windows"), "win") ||
		CmdlineToolsURLForOS("plan9") != "" {
		t.Fatal("CmdlineToolsURLForOS mismatch")
	}
}

func TestGetConfig(t *testing.T) {
	root := t.TempDir()
	a := makeTestApp(t, root, "demo-app", "com.in.demo_app")
	projDir := filepath.Join(root, "gen/android")
	srcMain := filepath.Join(projDir, "app/src/main/java/com/in/demo_app")

	var mkdirCalled string
	var loggedErr string
	tcfg := &TauriConfig{Bundle: BundleConfig{Android: AndroidBundleConfig{MinSDKVersion: 26}}}
	cliOpts := &taurimobile.CliOptions{
		Features:   []string{"f1"},
		Args:       []string{"--arg"},
		NoiseLevel: cm.NoiseLevelLoudAndProud,
	}

	// Project exists and srcMain exists -> creates generated dir, returns env map.
	res, err := GetConfig(a, tcfg, []string{"f2"}, cliOpts, EnvOpts{
		LookupEnv: func(string) (string, bool) { return "", false },
		Stat: func(p string) (os.FileInfo, error) {
			if p == projDir || p == srcMain {
				return fakeFileInfo{isDir: true}, nil
			}
			return nil, os.ErrNotExist
		},
		Mkdir: func(p string, _ os.FileMode) error {
			mkdirCalled = p
			return nil
		},
		LookPath: func(string) (string, error) { return "", errors.New("none") },
		GOOS:     "linux",
	})
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if mkdirCalled != filepath.Join(srcMain, "generated") {
		t.Fatalf("mkdirCalled = %q", mkdirCalled)
	}
	if res.Env["WRY_ANDROID_PACKAGE"] != "com.`in`.demo_app" ||
		res.Env["TAURI_ANDROID_PACKAGE_UNESCAPED"] != "com.in.demo_app" ||
		res.Env["WRY_ANDROID_LIBRARY"] != "demo_app" ||
		res.Env["TAURI_ANDROID_PROJECT_PATH"] != projDir ||
		res.Env["WRY_ANDROID_KOTLIN_FILES_OUT_DIR"] != filepath.Join(srcMain, "generated") {
		t.Fatalf("unexpected env map: %v", res.Env)
	}
	if !slices.Equal(res.Config.LogcatFilterSpecs(), []string{"RustStdoutStderr", "*:D"}) {
		t.Fatalf("logcat specs = %v", res.Config.LogcatFilterSpecs())
	}
	if res.Config.MinSDKVersion() != 26 || !slices.Equal(res.Metadata.Features, []string{"f1", "f2"}) {
		t.Fatalf("config/meta mismatch: minSDK=%d features=%v", res.Config.MinSDKVersion(), res.Metadata.Features)
	}

	// Project exists but srcMain missing -> exact upstream error message.
	_, err = GetConfig(a, tcfg, nil, &taurimobile.CliOptions{NoiseLevel: cm.NoiseLevelFranklyQuitePedantic}, EnvOpts{
		Stat: func(p string) (os.FileInfo, error) {
			if p == projDir {
				return fakeFileInfo{isDir: true}, nil
			}
			return nil, os.ErrNotExist
		},
		Error: func(m string) { loggedErr = m },
		GOOS:  "linux",
	})
	wantErr := "Project directory " + srcMain + " does not exist. Did you update the package name in `Cargo.toml` or the bundle identifier in `tauri.conf.json > identifier`? Save your changes, delete the `gen/android` folder and run `tauri android init` to recreate the Android project."
	if err == nil || err.Error() != wantErr || loggedErr != wantErr {
		t.Fatalf("err=%v logged=%q want=%q", err, loggedErr, wantErr)
	}

	// Project does not exist yet -> succeeds without mkdir or error.
	res2, err := GetConfig(a, tcfg, nil, nil, EnvOpts{
		LookupEnv: func(string) (string, bool) { return "", false },
		Stat:      func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
		Mkdir:     func(string, os.FileMode) error { t.Fatal("must not mkdir"); return nil },
		LookPath:  func(string) (string, error) { return "", errors.New("none") },
		GOOS:      "linux",
	})
	if err != nil || !slices.Equal(res2.Config.LogcatFilterSpecs(), []string{"RustStdoutStderr", "*:I"}) {
		t.Fatalf("fresh project GetConfig: err=%v specs=%v", err, res2.Config.LogcatFilterSpecs())
	}
}

func TestEnsureEnvAndValidateEnv(t *testing.T) {
	// Missing Java (no JAVA_HOME, no Android Studio jbr, not in PATH).
	_, err := EnsureEnv(true, EnvOpts{
		LookupEnv: func(string) (string, bool) { return "", false },
		Stat:      func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
		LookPath:  func(string) (string, error) { return "", errors.New("not found") },
		GOOS:      "linux",
	})
	wantJava := "Java not found in PATH, default Android Studio Java installation not found at /opt/android-studio/jbr and JAVA_HOME environment variable not set. Please install Java before proceeding"
	if err == nil || err.Error() != wantJava {
		t.Fatalf("java err = %v, want %q", err, wantJava)
	}

	// Missing SDK in non-interactive mode.
	_, err = EnsureEnv(true, EnvOpts{
		LookupEnv: func(k string) (string, bool) {
			if k == "JAVA_HOME" {
				return "/jdk", true
			}
			return "", false
		},
		Stat:    func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
		HomeDir: func() (string, error) { return "/home/u", nil },
		GOOS:    "linux",
	})
	wantSDK := "Android SDK not found. Make sure the SDK and NDK are installed and the ANDROID_HOME and NDK_HOME environment variables are set."
	if err == nil || err.Error() != wantSDK {
		t.Fatalf("sdk err = %v, want %q", err, wantSDK)
	}

	// Invalid NDK_HOME (not a dir).
	_, err = EnsureEnv(true, EnvOpts{
		LookupEnv: func(k string) (string, bool) {
			switch k {
			case "JAVA_HOME":
				return "/jdk", true
			case "ANDROID_HOME":
				return "/sdk", true
			case "NDK_HOME":
				return "/bad-ndk", true
			}
			return "", false
		},
		Stat: func(p string) (os.FileInfo, error) {
			if p == "/sdk" {
				return fakeFileInfo{isDir: true}, nil
			}
			return nil, os.ErrNotExist
		},
		GOOS: "linux",
	})
	wantInvalidNDK := "Android NDK invalid. Make sure the NDK_HOME environment variable has correct value."
	if err == nil || err.Error() != wantInvalidNDK {
		t.Fatalf("invalid ndk err = %v, want %q", err, wantInvalidNDK)
	}

	// Default JBR + default SDK + lexicographically latest NDK + ValidateEnv rejects NDK r18.
	envMap := map[string]string{}
	baseEnv, _ := cm.NewEnvForOS(func(k string) (string, bool) { return "", false }, "darwin")
	opts := EnvOpts{
		LookupEnv: func(k string) (string, bool) { v, ok := envMap[k]; return v, ok },
		Stat: func(p string) (os.FileInfo, error) {
			switch p {
			case "/Applications/Android Studio.app/Contents/jbr/Contents/Home",
				"/Users/u/Library/Android/sdk",
				"/Users/u/Library/Android/sdk/ndk/29.0.13846066":
				return fakeFileInfo{isDir: true}, nil
			}
			return nil, os.ErrNotExist
		},
		ReadDir: func(p string) ([]os.DirEntry, error) {
			if p == "/Users/u/Library/Android/sdk/ndk" {
				return []os.DirEntry{
					fakeDirEntry{name: "27.0.1", isDir: true},
					fakeDirEntry{name: "29.0.13846066", isDir: true},
				}, nil
			}
			return nil, os.ErrNotExist
		},
		HomeDir: func() (string, error) { return "/Users/u", nil },
		ReadVer: func(string) (cmandroid.Revision, error) {
			return cmandroid.Revision{Triple: util.VersionTriple{Major: 18, Minor: 0, Patch: 0}}, nil
		},
		GOOS:   "darwin",
		GOARCH: "arm64",
	}
	_, overrides, err := ValidateEnv(true, baseEnv, opts)
	if overrides["JAVA_HOME"] != "/Applications/Android Studio.app/Contents/jbr/Contents/Home" ||
		overrides["ANDROID_HOME"] != "/Users/u/Library/Android/sdk" ||
		overrides["NDK_HOME"] != "/Users/u/Library/Android/sdk/ndk/29.0.13846066" {
		t.Fatalf("unexpected overrides: %v", overrides)
	}
	if err == nil || !strings.Contains(err.Error(), "At least NDK r19 is required (you currently have NDK r18)") {
		t.Fatalf("expected NDK version refusal, got %v", err)
	}

	// Accept NDK r29.
	opts.ReadVer = func(string) (cmandroid.Revision, error) {
		return cmandroid.Revision{Triple: util.VersionTriple{Major: 29, Minor: 0, Patch: 13846066}}, nil
	}
	aenv, _, err := ValidateEnv(true, baseEnv, opts)
	if err != nil || aenv.NDK.Home() != "/Users/u/Library/Android/sdk/ndk/29.0.13846066" {
		t.Fatalf("ValidateEnv accept failed: err=%v aenv=%+v", err, aenv)
	}

	// Missing NDK in non-interactive mode.
	_, err = EnsureEnv(true, EnvOpts{
		LookupEnv: func(k string) (string, bool) {
			if k == "JAVA_HOME" {
				return "/jdk", true
			}
			if k == "ANDROID_SDK_ROOT" {
				return "/sdk", true
			}
			return "", false
		},
		Stat: func(p string) (os.FileInfo, error) {
			if p == "/sdk" {
				return fakeFileInfo{isDir: true}, nil
			}
			return nil, os.ErrNotExist
		},
		ReadDir: func(string) ([]os.DirEntry, error) { return nil, os.ErrNotExist },
		GOOS:    "linux",
	})
	wantNDK := "Android NDK not found. Make sure the NDK is installed and the NDK_HOME environment variable is set."
	if err == nil || err.Error() != wantNDK {
		t.Fatalf("missing ndk err = %v, want %q", err, wantNDK)
	}

	// Interactive mode (retired installer) refuses cleanly with guidance.
	_, err = EnsureEnv(false, EnvOpts{
		LookupEnv: func(k string) (string, bool) {
			if k == "JAVA_HOME" {
				return "/jdk", true
			}
			return "", false
		},
		Stat:    func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
		HomeDir: func() (string, error) { return "/home/u", nil },
		GOOS:    "linux",
	})
	if err == nil || !strings.Contains(err.Error(), "Automatic sdkmanager installation is not supported") {
		t.Fatalf("interactive SDK err = %v", err)
	}
}

func TestGenerateTauriProperties(t *testing.T) {
	root := t.TempDir()
	a := makeTestApp(t, root, "demo", "com.example.demo")
	cfg, err := cmandroid.FromRaw(a, nil)
	if err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(cfg.ProjectDir(), "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	propPath := filepath.Join(appDir, "tauri.properties")

	// No version -> does not create file.
	if err := GenerateTauriProperties(cfg, &TauriConfig{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(propPath); !os.IsNotExist(err) {
		t.Fatal("tauri.properties should not exist without version")
	}

	// Semver 1.2.3 -> 1002003, no trailing newline.
	if err := GenerateTauriProperties(cfg, &TauriConfig{Version: strPtr("1.2.3")}, false); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(propPath)
	want := "// THIS IS AN AUTOGENERATED FILE. DO NOT EDIT THIS FILE DIRECTLY.\ntauri.android.versionName=1.2.3\ntauri.android.versionCode=1002003"
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Repeated identical run preserves mtime.
	old := time.Date(2020, 2, 3, 4, 5, 6, 0, time.UTC)
	if err := os.Chtimes(propPath, old, old); err != nil {
		t.Fatal(err)
	}
	if err := GenerateTauriProperties(cfg, &TauriConfig{Version: strPtr("1.2.3")}, false); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(propPath)
	if !fi.ModTime().Equal(old) {
		t.Fatalf("unchanged tauri.properties mtime changed: %v vs %v", fi.ModTime(), old)
	}

	// Release 0.0.0 refused with exact message; dev 0.0.0 clamped to 1.
	err = GenerateTauriProperties(cfg, &TauriConfig{Version: strPtr("0.0.0")}, false)
	wantZero := "You must change the `version` in `tauri.conf.json`. The default value `0.0.0` is not allowed for Android package and must be at least `0.0.1`."
	if err == nil || err.Error() != wantZero {
		t.Fatalf("0.0.0 release err = %v, want %q", err, wantZero)
	}
	if err := GenerateTauriProperties(cfg, &TauriConfig{Version: strPtr("0.0.0")}, true); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(propPath)
	if !strings.HasSuffix(string(got), "tauri.android.versionCode=1") {
		t.Fatalf("dev 0.0.0 clamp failed: %q", got)
	}

	// Release > 2100000000 refused with exact message; dev clamped to 2100000000.
	err = GenerateTauriProperties(cfg, &TauriConfig{Version: strPtr("2101.0.0")}, false)
	wantHigh := "Invalid version code 2101000000. Version code must be between 1 and 2100000000. You must change the `version` in `tauri.conf.json`."
	if err == nil || err.Error() != wantHigh {
		t.Fatalf("high versionCode err = %v, want %q", err, wantHigh)
	}
	if err := GenerateTauriProperties(cfg, &TauriConfig{Version: strPtr("2101.0.0")}, true); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(propPath)
	if !strings.HasSuffix(string(got), "tauri.android.versionCode=2100000000") {
		t.Fatalf("dev high clamp failed: %q", got)
	}

	// Auto-increment increments existing versionCode in release, skips in dev.
	if err := os.WriteFile(propPath, []byte("tauri.android.versionCode=7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	auto := &TauriConfig{Version: strPtr("2.0.0"), Bundle: BundleConfig{Android: AndroidBundleConfig{AutoIncrementVersionCode: true}}}
	if err := GenerateTauriProperties(cfg, auto, false); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(propPath)
	if !strings.HasSuffix(string(got), "tauri.android.versionCode=8") {
		t.Fatalf("auto-increment failed: %q", got)
	}
	// Explicit versionCode wins when dev==true even if auto-increment is on.
	auto.Bundle.Android.VersionCode = u32Ptr(42)
	if err := GenerateTauriProperties(cfg, auto, true); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(propPath)
	if !strings.HasSuffix(string(got), "tauri.android.versionCode=42") {
		t.Fatalf("explicit versionCode failed: %q", got)
	}

	// Non-semver version writes versionName only.
	if err := GenerateTauriProperties(cfg, &TauriConfig{Version: strPtr("1.02.3")}, false); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(propPath)
	if strings.Contains(string(got), "versionCode") || !strings.Contains(string(got), "versionName=1.02.3") {
		t.Fatalf("non-semver should omit versionCode: %q", got)
	}
}

func TestSetDebugApplicationIDSuffix(t *testing.T) {
	// Writes suffix into getByName("debug").
	in1 := "android {\n    buildTypes {\n        getByName(\"debug\") {\n            manifestPlaceholders[\"usesCleartextTraffic\"] = \"true\"\n        }\n    }\n}\n"
	out1, ok := SetDebugApplicationIDSuffix(in1, strPtr(".debug"))
	if !ok || !strings.Contains(out1, "        getByName(\"debug\") {\n            applicationIdSuffix = \".debug\"\n            manifestPlaceholders[\"usesCleartextTraffic\"] = \"true\"") {
		t.Fatalf("write failed: ok=%v out=%q", ok, out1)
	}

	// Replaces existing suffix and escapes special Kotlin chars.
	in2 := "buildTypes {\n    getByName(\"debug\") {\n        applicationIdSuffix = \".old\"\n    }\n}\n"
	out2, ok := SetDebugApplicationIDSuffix(in2, strPtr(`.a$b"c\d`))
	if !ok || !strings.Contains(out2, `applicationIdSuffix = ".a\$b\"c\\d"`) || strings.Contains(out2, ".old") {
		t.Fatalf("replace failed: ok=%v out=%q", ok, out2)
	}

	// Removes debug suffix without touching release suffix.
	in3 := "buildTypes {\n    getByName(\"debug\") {\n        applicationIdSuffix = \".debug\"\n    }\n    getByName(\"release\") {\n        applicationIdSuffix = \".release\"\n    }\n}\n"
	out3, ok := SetDebugApplicationIDSuffix(in3, nil)
	if !ok || strings.Contains(out3, `".debug"`) || !strings.Contains(out3, `".release"`) {
		t.Fatalf("remove failed: ok=%v out=%q", ok, out3)
	}

	// Skips signingConfigs debug block before buildTypes.
	in4 := "android {\n    signingConfigs {\n        getByName(\"debug\") {\n            storeFile = file(\"debug.keystore\")\n        }\n    }\n    buildTypes {\n        getByName(\"debug\") {\n            isDebuggable = true\n        }\n    }\n}\n"
	out4, ok := SetDebugApplicationIDSuffix(in4, strPtr(".debug"))
	if !ok || strings.Count(out4, "applicationIdSuffix") != 1 || !strings.Contains(out4, "storeFile = file(\"debug.keystore\")\n        }") {
		t.Fatalf("signingConfigs skip failed: ok=%v out=%q", ok, out4)
	}

	// Single-line block with semicolon inside string literal.
	in5 := "android {\n    buildTypes {\n        getByName(\"debug\") { isDebuggable = true; manifestPlaceholders[\"a\"] = \"b;c\" }\n    }\n}\n"
	out5, ok := SetDebugApplicationIDSuffix(in5, strPtr(".debug"))
	want5 := "android {\n    buildTypes {\n        getByName(\"debug\") {\n            applicationIdSuffix = \".debug\"\n            isDebuggable = true\n            manifestPlaceholders[\"a\"] = \"b;c\"\n        }\n    }\n}\n"
	if !ok || out5 != want5 {
		t.Fatalf("single-line failed:\ngot =%q\nwant=%q", out5, want5)
	}

	// Empty single-line block.
	out6, ok := SetDebugApplicationIDSuffix("    buildTypes {\n        debug {}\n    }\n", strPtr(".debug"))
	want6 := "    buildTypes {\n        debug {\n            applicationIdSuffix = \".debug\"\n        }\n    }\n"
	if !ok || out6 != want6 {
		t.Fatalf("empty single-line failed:\ngot =%q\nwant=%q", out6, want6)
	}

	// Raw triple-quoted string containing braces + comments.
	in7 := "android {\n    buildTypes {\n        debug {\n            // }\n            /* } */\n            val p = \"\"\"\n                -if class ** { public *; }\n            \"\"\"\n            manifestPlaceholders[\"x\"] = \"1\"\n        }\n    }\n}\n"
	open := strings.Index(in7, "debug {") + len("debug ")
	closeIdx, ok := FindMatchingBrace(in7, open)
	if !ok || !strings.Contains(in7[open:closeIdx], `manifestPlaceholders["x"] = "1"`) {
		t.Fatalf("FindMatchingBrace failed: ok=%v", ok)
	}

	// Missing debug block returns false.
	if _, ok := SetDebugApplicationIDSuffix("android { buildTypes { release {} } }", strPtr(".debug")); ok {
		t.Fatal("missing debug block should return ok=false")
	}
}

func TestInjectResourcesAndDeleteCodegenVars(t *testing.T) {
	root := t.TempDir()
	resDir := filepath.Join(root, "res")
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(resDir, "a.txt"), []byte("alpha"), 0o644)
	os.WriteFile(filepath.Join(resDir, "b.txt"), []byte("beta"), 0o644)

	a := makeTestApp(t, root, "demo", "com.example.demo")
	cfg, _ := cmandroid.FromRaw(a, nil)
	tcfg := &TauriConfig{
		Version: strPtr("1.0.0"),
		Bundle: BundleConfig{
			Resources: &BundleResources{
				List: []string{"res/a.txt"},
				Map:  map[string]string{"res/b.txt": "nested/b.txt"},
			},
		},
	}
	if err := InjectResources(cfg, tcfg, []byte(`{"ok":true}`)); err != nil {
		t.Fatal(err)
	}
	assetDir := filepath.Join(cfg.ProjectDir(), "app/src/main/assets")
	for rel, want := range map[string]string{
		"tauri.conf.json": `{"ok":true}`,
		"a.txt":           "alpha",
		"nested/b.txt":    "beta",
	} {
		b, err := os.ReadFile(filepath.Join(assetDir, rel))
		if err != nil || string(b) != want {
			t.Fatalf("%s: err=%v got=%q want=%q", rel, err, b, want)
		}
	}

	filtered := DeleteCodegenVars([]string{
		"KEEP=1",
		"WRY_FOO_CLASS_EXTENSION=x",
		"WRY_BAR_CLASS_INIT=y",
		"WRY_ANDROID_PACKAGE=com.example.demo",
		"NO_EQ",
	})
	if !slices.Equal(filtered, []string{"KEEP=1", "WRY_ANDROID_PACKAGE=com.example.demo", "NO_EQ"}) {
		t.Fatalf("DeleteCodegenVars = %v", filtered)
	}
}

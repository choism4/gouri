// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package android

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	taurimobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

func TestParseBuildArgs(t *testing.T) {
	// CI env var sets CI=true by default.
	opts, err := ParseBuildArgs(nil, func(k string) (string, bool) {
		if k == "CI" {
			return "true", true
		}
		return "", false
	})
	if err != nil || !opts.CI {
		t.Fatalf("CI env default failed: opts=%+v err=%v", opts, err)
	}

	// All flags, repeatable -t/-f/-c, comma-delimited features, and -- passthrough.
	opts, err = ParseBuildArgs([]string{
		"-d",
		"-t", "aarch64", "x86_64",
		"--target=aarch64",
		"-f", "f1,f2",
		"--features=f3",
		"-c", `{"version":"2.0.0"}`,
		"--config=overlay.json",
		"--split-per-abi",
		"--apk",
		"--aab",
		"-o",
		"--ci",
		"--ignore-version-mismatches",
		"--", "-ldflags=-s -w",
	}, nil)
	if err != nil {
		t.Fatalf("ParseBuildArgs failed: %v", err)
	}
	if !opts.Debug || !opts.SplitPerABI || !opts.APK || !opts.AAB || !opts.Open || !opts.CI || !opts.IgnoreVersionMismatches {
		t.Fatalf("boolean flags mismatch: %+v", opts)
	}
	if !slices.Equal(opts.Targets, []string{"aarch64", "x86_64", "aarch64"}) {
		t.Fatalf("Targets = %v", opts.Targets)
	}
	if !slices.Equal(opts.Features, []string{"f1", "f2", "f3"}) {
		t.Fatalf("Features = %v", opts.Features)
	}
	if !slices.Equal(opts.Config, []string{`{"version":"2.0.0"}`, "overlay.json"}) {
		t.Fatalf("Config = %v", opts.Config)
	}
	if !slices.Equal(opts.Args, []string{"-ldflags=-s -w"}) {
		t.Fatalf("Args = %v", opts.Args)
	}

	rootOpts := opts.ToRootBuildOptions()
	if !rootOpts.Debug || !rootOpts.CI || !rootOpts.IgnoreVersionMismatches || !slices.Equal(rootOpts.Features, opts.Features) {
		t.Fatalf("ToRootBuildOptions mismatch: %+v", rootOpts)
	}

	// Invalid target matches upstream text verbatim.
	_, err = ParseBuildArgs([]string{"-t", "mips64"}, nil)
	wantInvalid := "Target mips64 is invalid; the possible targets are " + strings.Join(cmandroid.NameList(), ",")
	if err == nil || err.Error() != wantInvalid {
		t.Fatalf("invalid target err = %v, want %q", err, wantInvalid)
	}

	// Missing -c value and unknown flag fail cleanly.
	if _, err := ParseBuildArgs([]string{"-c"}, nil); err == nil {
		t.Fatal("expected error for missing -c value")
	}
	if _, err := ParseBuildArgs([]string{"--nope"}, nil); err == nil {
		t.Fatal("expected error for unknown flag")
	}

	// ResolveBuildTargets rejects Rust-only armv7 and i686 for Go builds.
	for _, rustOnly := range []string{"armv7", "i686"} {
		if _, err := ResolveBuildTargets([]string{rustOnly}); err == nil || !strings.Contains(err.Error(), "not supported by Go Android builds") {
			t.Fatalf("expected Go unsupported error for %s, got %v", rustOnly, err)
		}
	}
	defaultTargets, err := ResolveBuildTargets(nil)
	if err != nil || len(defaultTargets) != 2 || defaultTargets[0].Key != "aarch64" || defaultTargets[1].Key != "x86_64" {
		t.Fatalf("default targets = %+v err=%v", defaultTargets, err)
	}
}

func TestMergeAndroidConfig(t *testing.T) {
	base := []byte(`{"productName":"demo","identifier":"com.ex.demo","version":"1.0.0","bundle":{"android":{"minSdkVersion":24},"removeMe":"x"}}`)
	files := map[string][]byte{
		"tauri.android.conf.json": []byte(`{"bundle":{"android":{"minSdkVersion":26}}}`),
		"extra.json5":             []byte(`{ /* comment */ }`),
	}
	readFile := func(p string) ([]byte, error) {
		b, ok := files[p]
		if !ok {
			return nil, os.ErrNotExist
		}
		return b, nil
	}

	// JSON5 without parser is refused explicitly.
	if _, err := MergeAndroidConfig(base, []string{"extra.json5"}, readFile, nil); err == nil || !strings.Contains(err.Error(), ".json5 parser") {
		t.Fatalf("expected json5 parser error, got %v", err)
	}

	// Layer order: base -> tauri.android.conf.json -> extra.json5 -> inline JSON.
	merged, err := MergeAndroidConfig(
		base,
		[]string{
			"tauri.android.conf.json",
			"extra.json5",
			`{"version":"1.2.3","bundle":{"removeMe":null}}`,
		},
		readFile,
		func(path string, _ []byte) ([]byte, error) {
			if path == "extra.json5" {
				return []byte(`{"bundle":{"android":{"versionCode":42}}}`), nil
			}
			return nil, errors.New("unexpected")
		},
	)
	if err != nil {
		t.Fatalf("MergeAndroidConfig: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(merged, &m); err != nil {
		t.Fatal(err)
	}
	if m["version"] != "1.2.3" {
		t.Fatalf("version = %v", m["version"])
	}
	bundle := m["bundle"].(map[string]any)
	if _, exists := bundle["removeMe"]; exists {
		t.Fatalf("null patch should remove key removeMe: %v", bundle)
	}
	android := bundle["android"].(map[string]any)
	if android["minSdkVersion"] != float64(26) || android["versionCode"] != float64(42) {
		t.Fatalf("android merge mismatch: %v", android)
	}
}

func nativeAbs(unixAbs string) string {
	if runtime.GOOS == "windows" {
		return `C:` + strings.ReplaceAll(unixAbs, "/", `\`)
	}
	return unixAbs
}

func TestSetupAndroidBuildChecks(t *testing.T) {
	appDir := nativeAbs("/app")
	srcTauriDir := nativeAbs("/app/src-tauri")
	distDir := nativeAbs("/app/dist")
	missingDir := nativeAbs("/missing")
	dirs := BuildDirs{Tauri: srcTauriDir, Frontend: appDir}

	// Default com.tauri.dev identifier refused with exact upstream text.
	err := SetupAndroidBuild(BuildOptions{}, dirs, BuildConfigMeta{Identifier: "com.tauri.dev"}, BuildDeps{})
	wantDefault := "You must change the bundle identifier in `tauri.conf.json identifier`. The default value `com.tauri.dev` is not allowed as it must be unique across applications."
	if err == nil || err.Error() != wantDefault {
		t.Fatalf("default id err = %v, want %q", err, wantDefault)
	}

	// Invalid characters refused with exact upstream text.
	err = SetupAndroidBuild(BuildOptions{}, dirs, BuildConfigMeta{Identifier: "com.ex.bad_id"}, BuildDeps{})
	if err == nil || !strings.Contains(err.Error(), "must contain only alphanumeric characters (A-Z, a-z, and 0-9), hyphens (-), and periods (.)") {
		t.Fatalf("invalid id err = %v", err)
	}

	// Warnings for .app and tauri-app productName + version mismatch handling.
	var warns, errs []string
	var hookCmd util.Command
	runner := util.NewRunnerFunc(func(cmd util.Command) (util.CommandOutput, error) {
		hookCmd = cmd
		return util.CommandOutput{ExitCode: 0}, nil
	})
	mismatchErr := errors.New("tauri package mismatch")
	meta := BuildConfigMeta{
		Identifier:         "com.ex.demo.app",
		ProductName:        "tauri-app",
		BeforeBuildCommand: []string{"npm", "run", "build"},
		FrontendDistDir:    distDir,
	}
	deps := BuildDeps{
		Runner: runner, HostGOOS: "linux", Environ: []string{},
		CheckMismatchedPackages: func(string, string) error { return mismatchErr },
		Stat: func(p string) (os.FileInfo, error) {
			if p == distDir {
				return fakeFileInfo{isDir: true}, nil
			}
			return nil, os.ErrNotExist
		},
		Warn:  func(m string) { warns = append(warns, m) },
		Error: func(m string) { errs = append(errs, m) },
	}
	// Without --ignore-version-mismatches, fails immediately.
	if err := SetupAndroidBuild(BuildOptions{}, dirs, meta, deps); !errors.Is(err, mismatchErr) {
		t.Fatalf("expected mismatch error, got %v", err)
	}
	// With --ignore-version-mismatches, logs error, emits warnings, runs beforeBuildCommand.
	if err := SetupAndroidBuild(BuildOptions{IgnoreVersionMismatches: true, Debug: true}, dirs, meta, deps); err != nil {
		t.Fatalf("SetupAndroidBuild with ignore failed: %v", err)
	}
	if len(errs) != 1 || len(warns) != 2 {
		t.Fatalf("errs=%v warns=%v", errs, warns)
	}
	if hookCmd.Program != "sh" || !slices.Equal(hookCmd.Args, []string{"-c", "npm run build"}) || hookCmd.Dir != appDir || hookCmd.Env["TAURI_ENV_DEBUG"] != "true" || hookCmd.Env["TAURI_ENV_PLATFORM"] != "android" {
		t.Fatalf("unexpected beforeBuildCommand: program=%q args=%v dir=%q env=%+v", hookCmd.Program, hookCmd.Args, hookCmd.Dir, hookCmd.Env)
	}

	// frontendDist checks: missing dir, src-tauri, contains node_modules.
	if err := SetupAndroidBuild(BuildOptions{}, dirs, BuildConfigMeta{Identifier: "com.ex.demo", FrontendDistDir: missingDir}, BuildDeps{
		Stat: func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
	}); err == nil || !strings.Contains(err.Error(), "Unable to find your web assets") {
		t.Fatalf("missing frontendDist err = %v", err)
	}
	if err := SetupAndroidBuild(BuildOptions{}, dirs, BuildConfigMeta{Identifier: "com.ex.demo", FrontendDistDir: srcTauriDir}, BuildDeps{
		Stat: func(string) (os.FileInfo, error) { return fakeFileInfo{isDir: true}, nil },
	}); err == nil || !strings.Contains(err.Error(), "is the `src-tauri` folder") {
		t.Fatalf("src-tauri frontendDist err = %v", err)
	}
	if err := SetupAndroidBuild(BuildOptions{}, dirs, BuildConfigMeta{Identifier: "com.ex.demo", FrontendDistDir: distDir}, BuildDeps{
		Stat: func(p string) (os.FileInfo, error) {
			switch p {
			case distDir, filepath.Join(distDir, "node_modules"):
				return fakeFileInfo{isDir: true}, nil
			}
			return nil, os.ErrNotExist
		},
	}); err == nil || !strings.Contains(err.Error(), "node_modules") {
		t.Fatalf("node_modules frontendDist err = %v", err)
	}
}

func makeRunnableBuildProject(t *testing.T) (root, tauriDir, frontendDir, projDir string) {
	t.Helper()
	root = t.TempDir()
	tauriDir = filepath.Join(root, "src-tauri")
	frontendDir = filepath.Join(root, "dist")
	projDir = filepath.Join(tauriDir, "gen", "android")
	for _, rel := range []string{
		"app/src/main/java/com/ex/demo",
		"app/src/main/assets",
		"gradle/wrapper",
	} {
		if err := os.MkdirAll(filepath.Join(projDir, filepath.FromSlash(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(frontendDir, 0o755); err != nil {
		t.Fatal(err)
	}
	buildGradle := "android {\n    buildTypes {\n        getByName(\"debug\") {\n        }\n    }\n}\n"
	if err := os.WriteFile(filepath.Join(projDir, "app", "build.gradle.kts"), []byte(buildGradle), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "gradlew"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, tauriDir, frontendDir, projDir
}

func TestRunBuildOrderUnixAndWindowsAndSecretHygiene(t *testing.T) {
	secretKeystorePass := "CANARY-KS-PASS-9876"
	secretKeyPass := "CANARY-KEY-PASS-5432"
	secretPrivateKey := "CANARY-PRIVATE-KEY-ABCD"

	for _, tc := range []struct {
		name         string
		hostGOOS     string
		javaHome     string
		androidHome  string
		ndkHome      string
		wantGradlew  string
		wantClangArm string
		wantClangX64 string
	}{
		{
			name:         "unix",
			hostGOOS:     "linux",
			javaHome:     "/opt/jdk",
			androidHome:  "/opt/sdk",
			ndkHome:      "/opt/sdk/ndk/29.0.13846066",
			wantGradlew:  "gradlew",
			wantClangArm: "/opt/sdk/ndk/29.0.13846066/toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android24-clang",
			wantClangX64: "/opt/sdk/ndk/29.0.13846066/toolchains/llvm/prebuilt/linux-x86_64/bin/x86_64-linux-android24-clang",
		},
		{
			name:         "windows",
			hostGOOS:     "windows",
			javaHome:     `C:\jdk`,
			androidHome:  `C:\sdk`,
			ndkHome:      `C:\sdk\ndk\29.0.13846066`,
			wantGradlew:  "gradlew.bat",
			wantClangArm: `C:\sdk\ndk\29.0.13846066\toolchains\llvm\prebuilt\windows-x86_64\bin\aarch64-linux-android24-clang.cmd`,
			wantClangX64: `C:\sdk\ndk\29.0.13846066\toolchains\llvm\prebuilt\windows-x86_64\bin\x86_64-linux-android24-clang.cmd`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, tauriDir, frontendDir, projDir := makeRunnableBuildProject(t)
			var recorded []util.Command
			var events []string
			var logs []string
			var openCalled bool

			signingEnv := map[string]string{
				"ANDROID_KEYSTORE_PASSWORD": secretKeystorePass,
				"ANDROID_KEY_PASSWORD":      secretKeyPass,
				"TAURI_SIGNING_PRIVATE_KEY": secretPrivateKey,
				"GOOS":                      "android", // must be stripped from Gradle env
			}
			baseEnvVars := map[string]string{
				"HOME":         root,
				"PATH":         "/usr/bin",
				"Path":         `C:\Windows\System32`,
				"PATHEXT":      ".COM;.EXE;.BAT;.CMD",
				"ProgramData":  `C:\ProgramData`,
				"SystemRoot":   `C:\Windows`,
				"TEMP":         root,
				"TMP":          root,
				"USERPROFILE":  root,
				"JAVA_HOME":    tc.javaHome,
				"ANDROID_HOME": tc.androidHome,
				"NDK_HOME":     tc.ndkHome,
				"GOOS":         "android", // host leak test: must NOT reach beforeBuildCommand or gradlew
			}

			version := "1.2.3"
			rawConf := []byte(`{"productName":"demo","identifier":"com.ex.demo","version":"1.2.3"}`)
			meta := BuildConfigMeta{
				TauriConfig: TauriConfig{
					Version: &version,
					Bundle:  BundleConfig{Android: AndroidBundleConfig{MinSDKVersion: 24}},
				},
				Identifier:         "com.ex.demo",
				ProductName:        "demo",
				BeforeBuildCommand: []string{"npm", "run", "build"},
				FrontendDistDir:    frontendDir,
				RawConfigJSON:      rawConf,
			}

			deps := BuildDeps{
				Runner: util.NewRunnerFunc(func(cmd util.Command) (util.CommandOutput, error) {
					recorded = append(recorded, cmd)
					prog := strings.ReplaceAll(cmd.Program, `\`, "/")
					events = append(events, "run:"+filepath.Base(prog))
					return util.CommandOutput{ExitCode: 0}, nil
				}),
				EnvOpts: EnvOpts{
					LookupEnv: func(k string) (string, bool) { v, ok := baseEnvVars[k]; return v, ok },
					Stat: func(p string) (os.FileInfo, error) {
						switch filepath.ToSlash(p) {
						case filepath.ToSlash(tc.javaHome), filepath.ToSlash(tc.androidHome), filepath.ToSlash(tc.ndkHome):
							return fakeFileInfo{isDir: true}, nil
						}
						return os.Stat(p)
					},
					ReadVer: func(string) (cmandroid.Revision, error) {
						return cmandroid.Revision{Triple: util.VersionTriple{Major: 29, Minor: 0, Patch: 13846066}}, nil
					},
					GOOS:   tc.hostGOOS,
					GOARCH: "amd64",
				},
				AcquireLock: func(lockPath string) (func(), error) {
					events = append(events, "lock:"+filepath.Base(lockPath))
					return func() { events = append(events, "unlock") }, nil
				},
				WriteOptions: func(target taurimobile.Target, _ string, opts taurimobile.CliOptions) (func(), error) {
					events = append(events, "write_options:"+target.CommandName())
					return func() { events = append(events, "close_options") }, nil
				},
				OpenAndroidStudio: func(*cmandroid.Config, *cmandroid.Env) error {
					openCalled = true
					events = append(events, "open")
					return nil
				},
				LogFinished: func(outputs []string, kind string) {
					events = append(events, "finished:"+kind)
					logs = append(logs, FormatFinished(outputs, kind))
				},
				Exists: func(p string) bool {
					return strings.HasSuffix(p, tc.wantGradlew)
				},
				GoBin:      "go",
				GoSrcDir:   tauriDir,
				HostGOOS:   tc.hostGOOS,
				HostGOARCH: "amd64",
				SigningEnv: signingEnv, Environ: []string{},
				Info:  func(m string) { logs = append(logs, m) },
				Warn:  func(m string) { logs = append(logs, m) },
				Error: func(m string) { logs = append(logs, m) },
			}

			// Default (neither --apk nor --aab) builds BOTH APK and AAB in release mode.
			built, err := RunBuild(BuildOptions{CI: true, Open: true}, cm.NoiseLevelLoudAndProud, BuildDirs{Tauri: tauriDir, Frontend: root}, meta, deps)
			if err != nil {
				t.Fatalf("RunBuild failed: %v", err)
			}
			if !openCalled || built.Profile != cm.ProfileRelease || len(built.APKOutputs) != 1 || len(built.AABOutputs) != 1 {
				t.Fatalf("unexpected built result: open=%v profile=%v apk=%v aab=%v", openCalled, built.Profile, built.APKOutputs, built.AABOutputs)
			}

			// Exact call order: beforeBuild -> go(arm64) -> go(x86_64) -> lock -> write_options -> gradlew(APK) -> gradlew(AAB) -> finished(APK) -> finished(AAB) -> open -> defer close/unlock.
			wantEvents := []string{
				"run:" + map[string]string{"linux": "sh", "windows": "cmd"}[tc.hostGOOS],
				"run:go",
				"run:go",
				"lock:lock.android",
				"write_options:android",
				"run:" + tc.wantGradlew,
				"run:" + tc.wantGradlew,
				"finished:APK",
				"finished:AAB",
				"open",
				"close_options",
				"unlock",
			}
			if !slices.Equal(events, wantEvents) {
				t.Fatalf("event order mismatch:\ngot =%v\nwant=%v", events, wantEvents)
			}

			// Verify exact commands, args, and scoped env isolation.
			if len(recorded) != 5 {
				t.Fatalf("expected 5 commands, got %d: %+v", len(recorded), recorded)
			}
			hook := recorded[0]
			wantShell := []string{"-c", "npm run build"}
			if tc.hostGOOS == "windows" {
				wantShell = []string{"/S", "/C", "npm run build"}
			}
			if !slices.Equal(hook.Args, wantShell) || hook.Dir != root {
				t.Fatalf("hook args %q, cwd %s", hook.Args, hook.Dir)
			}
			goArm, goX64, gradleAPK, gradleAAB := recorded[1], recorded[2], recorded[3], recorded[4]
			if goArm.Env["GOOS"] != "android" || goArm.Env["GOARCH"] != "arm64" || goArm.Env["CGO_ENABLED"] != "1" ||
				!strings.Contains(goArm.Env["CGO_LDFLAGS"], PageSize16KLDFlag) || goArm.Env["CC"] != tc.wantClangArm {
				t.Fatalf("unexpected go arm64 env: %v", goArm.Env)
			}
			if goX64.Env["GOOS"] != "android" || goX64.Env["GOARCH"] != "amd64" || goX64.Env["CC"] != tc.wantClangX64 {
				t.Fatalf("unexpected go x86_64 env: %v", goX64.Env)
			}
			if gradleAPK.Args[0] != "--project-dir" || filepath.ToSlash(gradleAPK.Args[1]) != filepath.ToSlash(projDir) ||
				!slices.Equal(gradleAPK.Args[2:], []string{"assembleUniversalRelease", "-PabiList=arm64-v8a,x86_64", "-ParchList=arm64,x86_64", "-PtargetList=aarch64,x86_64", "--info"}) {
				t.Fatalf("unexpected APK gradle args: %v", gradleAPK.Args)
			}
			if gradleAAB.Args[0] != "--project-dir" || filepath.ToSlash(gradleAAB.Args[1]) != filepath.ToSlash(projDir) ||
				!slices.Equal(gradleAAB.Args[2:], []string{"bundleUniversalRelease", "-PabiList=arm64-v8a,x86_64", "-ParchList=arm64,x86_64", "-PtargetList=aarch64,x86_64", "--info"}) {
				t.Fatalf("unexpected AAB gradle args: %v", gradleAAB.Args)
			}
			for _, hostCmd := range []util.Command{recorded[0], gradleAPK, gradleAAB} {
				if hostCmd.Env["GOOS"] == "android" || hostCmd.Env["CGO_ENABLED"] == "1" {
					t.Fatalf("host/gradle command %s leaked Go cross-compile env: %v", hostCmd.Program, hostCmd.Env)
				}
			}

			// Verify signing secrets NEVER appear in generated files, command lines, or logs.
			secrets := []string{secretKeystorePass, secretKeyPass, secretPrivateKey}
			for _, genFile := range []string{
				filepath.Join(projDir, "app", "tauri.properties"),
				filepath.Join(projDir, "app", "src", "main", "assets", "tauri.conf.json"),
			} {
				b, err := os.ReadFile(genFile)
				if err != nil {
					t.Fatalf("missing generated file %s: %v", genFile, err)
				}
				for _, sec := range secrets {
					if bytes.Contains(b, []byte(sec)) {
						t.Fatalf("signing secret leaked into %s", genFile)
					}
				}
			}
			for _, cmd := range recorded {
				for _, a := range append([]string{cmd.Program}, cmd.Args...) {
					for _, sec := range secrets {
						if strings.Contains(a, sec) {
							t.Fatalf("signing secret leaked into command line of %s: %q", cmd.Program, a)
						}
					}
				}
			}
			for _, line := range logs {
				for _, sec := range secrets {
					if strings.Contains(line, sec) {
						t.Fatalf("signing secret leaked into log: %q", line)
					}
				}
			}
			// Verify secret helpers catch leaks actively.
			if err := ValidateNoSigningSecretsInArgs([]string{"-Ppass=" + secretKeystorePass}, signingEnv); err == nil {
				t.Fatal("expected secret-in-args refusal")
			}
			if err := ValidateNoSigningSecretsInFile("tauri.properties", []byte("pw="+secretKeyPass), signingEnv); err == nil {
				t.Fatal("expected secret-in-file refusal")
			}
			if sanitized := SanitizeEnvForLog(signingEnv); sanitized["ANDROID_KEYSTORE_PASSWORD"] != "<redacted>" {
				t.Fatalf("SanitizeEnvForLog failed: %v", sanitized)
			}
		})
	}
}

func TestRunBuildSplitPerABIAndSkipBundle(t *testing.T) {
	root, tauriDir, frontendDir, projDir := makeRunnableBuildProject(t)
	var gradleArgs [][]string
	baseEnvVars := map[string]string{
		"HOME":         root,
		"PATH":         "/usr/bin",
		"Path":         `C:\Windows\System32`,
		"PATHEXT":      ".COM;.EXE;.BAT;.CMD",
		"ProgramData":  `C:\ProgramData`,
		"SystemRoot":   `C:\Windows`,
		"TEMP":         root,
		"TMP":          root,
		"USERPROFILE":  root,
		"JAVA_HOME":    "/opt/jdk",
		"ANDROID_HOME": "/opt/sdk",
		"NDK_HOME":     "/opt/sdk/ndk/29.0.13846066",
	}
	ver := "1.0.0"
	meta := BuildConfigMeta{
		TauriConfig:     TauriConfig{Version: &ver, Bundle: BundleConfig{Android: AndroidBundleConfig{MinSDKVersion: 24}}},
		Identifier:      "com.ex.demo",
		ProductName:     "demo",
		FrontendDistDir: frontendDir,
		RawConfigJSON:   []byte(`{"identifier":"com.ex.demo"}`),
	}
	deps := BuildDeps{
		Runner: util.NewRunnerFunc(func(cmd util.Command) (util.CommandOutput, error) {
			if strings.Contains(cmd.Program, "gradlew") {
				gradleArgs = append(gradleArgs, cmd.Args)
			}
			return util.CommandOutput{ExitCode: 0}, nil
		}),
		EnvOpts: EnvOpts{
			LookupEnv: func(k string) (string, bool) { v, ok := baseEnvVars[k]; return v, ok },
			Stat: func(p string) (os.FileInfo, error) {
				switch filepath.ToSlash(p) {
				case "/opt/jdk", "/opt/sdk", "/opt/sdk/ndk/29.0.13846066":
					return fakeFileInfo{isDir: true}, nil
				}
				return os.Stat(p)
			},
			ReadVer: func(string) (cmandroid.Revision, error) {
				return cmandroid.Revision{Triple: util.VersionTriple{Major: 29, Minor: 0, Patch: 13846066}}, nil
			},
			GOOS:   "linux",
			GOARCH: "amd64",
		},
		Exists: func(string) bool { return true },
	}

	// Split-per-ABI APK-only debug build.
	built, err := RunBuild(BuildOptions{Debug: true, APK: true, SplitPerABI: true, CI: true}, cm.NoiseLevelPolite, BuildDirs{Tauri: tauriDir, Frontend: root}, meta, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(built.APKOutputs) != 2 || len(built.AABOutputs) != 0 || len(gradleArgs) != 1 {
		t.Fatalf("unexpected split APK result: apk=%v aab=%v gradle=%v", built.APKOutputs, built.AABOutputs, gradleArgs)
	}
	if gradleArgs[0][0] != "--project-dir" || filepath.ToSlash(gradleArgs[0][1]) != filepath.ToSlash(projDir) ||
		!slices.Equal(gradleArgs[0][2:], []string{"assembleArm64Debug", "assembleX86_64Debug", "--warn"}) {
		t.Fatalf("split debug APK args = %v", gradleArgs[0])
	}

	// SkipBundle skips both APK and AAB Gradle calls.
	gradleArgs = nil
	builtSkip, err := RunBuild(BuildOptions{SkipBundle: true, CI: true}, cm.NoiseLevelPolite, BuildDirs{Tauri: tauriDir, Frontend: root}, meta, deps)
	if err != nil || len(builtSkip.APKOutputs) != 0 || len(builtSkip.AABOutputs) != 0 || len(gradleArgs) != 0 {
		t.Fatalf("SkipBundle mismatch: err=%v apk=%v aab=%v gradle=%v", err, builtSkip.APKOutputs, builtSkip.AABOutputs, gradleArgs)
	}

	// FormatFinished singular vs plural.
	if got := FormatFinished([]string{"/a.apk"}, "APK"); got != "Finished 1 APK at:\n        /a.apk\n" {
		t.Fatalf("singular FormatFinished = %q", got)
	}
	if got := FormatFinished([]string{"/a.apk", "/b.apk"}, "APK"); got != "Finished 2 APKs at:\n        /a.apk\n        /b.apk\n" {
		t.Fatalf("plural FormatFinished = %q", got)
	}
	if got := FormatFinished(nil, "APK"); got != "" {
		t.Fatalf("empty FormatFinished = %q", got)
	}
}

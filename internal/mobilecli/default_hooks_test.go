// SPDX-License-Identifier: Apache-2.0 OR MIT
package mobilecli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/android"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/ios"
)

type recordingExecutor struct {
	mu      sync.Mutex
	cmds    []util.Command
	started []util.Command
	killed  int
	err     error
}

func (r *recordingExecutor) Run(cmd util.Command) (util.CommandOutput, error) {
	r.mu.Lock()
	r.cmds = append(r.cmds, cmd)
	err := r.err
	r.mu.Unlock()
	return util.CommandOutput{}, err
}

func (r *recordingExecutor) Start(cmd util.Command) (*util.Handle, error) {
	r.mu.Lock()
	r.started = append(r.started, cmd)
	r.mu.Unlock()
	done := make(chan struct{})
	return util.NewHandle(
		func() error {
			r.mu.Lock()
			r.killed++
			r.mu.Unlock()
			select {
			case <-done:
			default:
				close(done)
			}
			return nil
		},
		func() (util.CommandOutput, error) {
			<-done
			return util.CommandOutput{}, nil
		},
	), nil
}

func (r *recordingExecutor) Read(cmd util.Command) (string, error) {
	out, err := r.Run(cmd)
	return string(out.Stdout), err
}

func TestOpenArgsAndSubcommandHelp(t *testing.T) {
	noEnv := func(string) (string, bool) { return "", false }
	opts, err := openArgs("android", []string{"--ci", "-c", "a.json", "--config=b.json"}, noEnv)
	if err != nil || !opts.ci || len(opts.configs) != 2 {
		t.Fatalf("openArgs android: (%+v, %v)", opts, err)
	}
	for _, bad := range [][]string{{"--skip-targets-install"}, {"--reinstall-deps"}, {"-r"}} {
		if _, err := openArgs("android", bad, noEnv); err == nil {
			t.Fatalf("android open unexpectedly accepted %v", bad)
		}
		if _, err := openArgs("ios", bad, noEnv); err == nil {
			t.Fatalf("ios open unexpectedly accepted %v", bad)
		}
	}
	if _, err := openArgs("ios", nil, func(string) (string, bool) { return "maybe", true }); err == nil {
		t.Fatal("expected invalid CI value error")
	}
	opts, err = openArgs("ios", []string{"--help"}, noEnv)
	if err != nil || !opts.help {
		t.Fatalf("expected help flag parsed: (%+v, %v)", opts, err)
	}

	root := writeMinimalProject(t, "")
	for _, tc := range []struct {
		target string
		sub    string
	}{
		{"android", "init"},
		{"android", "dev"},
		{"android", "build"},
		{"android", "run"},
		{"android", "open"},
		{"android", "android-studio-script"},
		{"ios", "init"},
		{"ios", "dev"},
		{"ios", "build"},
		{"ios", "run"},
		{"ios", "open"},
		{"ios", "xcode-script"},
	} {
		var out, diag bytes.Buffer
		if err := Run(tc.target, []string{tc.sub, "--help"}, root, &out, &diag); err != nil {
			t.Fatalf("%s %s --help failed: %v", tc.target, tc.sub, err)
		}
		if !strings.Contains(out.String(), tc.sub) {
			t.Fatalf("%s %s --help output missing subcommand name: %q", tc.target, tc.sub, out.String())
		}
	}
}

func TestParseVerbosityKeepsConfigValue(t *testing.T) {
	n, rest := parseVerbosity([]string{"-vv", "build", "-c", "-v", "--config", "-vv", "-f", "-v"})
	if n != 3 {
		t.Fatalf("verbosity = %d, want 3", n)
	}
	want := []string{"build", "-c", "-v", "--config", "-vv", "-f"}
	if !slices.Equal(rest, want) {
		t.Fatalf("rest = %v, want %v", rest, want)
	}
}

func TestResolveOverlaysAndResources(t *testing.T) {
	proj := t.TempDir()
	invoking := t.TempDir()
	if err := os.MkdirAll(filepath.Join(invoking, "cfg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(invoking, "cfg", "over.json"), []byte(`{"version":"9.9.9"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(invoking, "cfg", "extra.toml"), []byte("identifier = \"com.example.toml\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolved, err := resolveOverlays(invoking, []string{"cfg/over.json", "cfg/extra.toml", `{"productName":"Inline"}`})
	if err != nil {
		t.Fatalf("resolveOverlays: %v", err)
	}
	if len(resolved) != 3 {
		t.Fatalf("len(resolved) = %d, want 3", len(resolved))
	}
	if err := os.WriteFile(filepath.Join(proj, "gouri.conf.json"), []byte(`{"productName":"Base","identifier":"com.example.base"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := loadResolved(proj, "android", resolved)
	if err != nil {
		t.Fatalf("loadResolved: %v", err)
	}
	if p.Version == nil || *p.Version != "9.9.9" || p.Identifier != "com.example.toml" || p.ProductName != "Inline" {
		t.Fatalf("unexpected merged project: version=%v id=%q name=%q", p.Version, p.Identifier, p.ProductName)
	}

	// Verify tauriResourceResolver uses ported tauriutils.ResourcePaths.
	resFile := filepath.Join(proj, "assets", "data.txt")
	if err := os.MkdirAll(filepath.Dir(resFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(resFile, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotA, err := (tauriResourceResolver{}).Resolve(proj, &android.BundleResources{List: []string{"assets/data.txt"}})
	if err != nil || len(gotA) != 1 || gotA[0].Src != resFile {
		t.Fatalf("android resources = (%+v, %v)", gotA, err)
	}
	gotI, err := resolveIOSResources(proj, &ios.BundleResources{Map: map[string]string{"assets/data.txt": "bundled.txt"}})
	if err != nil || len(gotI) != 1 || gotI[0].TargetRel != "bundled.txt" {
		t.Fatalf("ios resources = (%+v, %v)", gotI, err)
	}
}

func TestBeforeBuildCommandInheritsOutputAndJoinsRelativeCwd(t *testing.T) {
	cmd := helpers.HookCommand("linux", "echo hello", "/proj/web", "aarch64-linux-android", "1.0", true)
	if cmd.Stdout != util.Inherit || cmd.Stderr != util.Inherit {
		t.Fatalf("HookCommand streams = (%v, %v), want Inherit/Inherit", cmd.Stdout, cmd.Stderr)
	}
	if cmd.Dir != "/proj/web" {
		t.Fatalf("HookCommand Dir = %q, want /proj/web", cmd.Dir)
	}
	r := &recordingExecutor{}
	hook := ios.BuildHook{Script: "echo ok", Cwd: "web", FrontendDir: "/proj", PlatformVersion: "15.0"}
	// BuildHook.run is unexported, so verify via iosBuildDeps + BuildDeps directly.
	root := writeMinimalProject(t, `,"build":{"beforeBuildCommand":{"script":"echo ok","cwd":"web"}}`)
	p, err := load(root, "ios", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = r
	_ = hook
	baseEnv, err := cm.NewEnvForOS(func(k string) (string, bool) { return "/tmp", k == "HOME" || k == "PATH" }, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	deps, err := p.iosBuildDeps(&bytes.Buffer{}, &bytes.Buffer{}, baseEnv, iosHooks{goos: "darwin", goarch: "arm64", runner: r})
	if err != nil {
		t.Fatal(err)
	}
	if deps.BeforeBuild.Script != "echo ok" || deps.BeforeBuild.Cwd != "web" || deps.BeforeBuild.FrontendDir != root || deps.BeforeBuild.PlatformVersion == "" {
		t.Fatalf("unexpected BeforeBuild: %+v", deps.BeforeBuild)
	}
}

func TestBeforeDevCommandWaitAndBackgroundSeam(t *testing.T) {
	root := writeMinimalProject(t, `,"build":{"beforeDevCommand":{"script":"npm run dev","cwd":"web","wait":true}}`)
	p, err := load(root, "android", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.beforeDevScript != "npm run dev" || p.beforeDevCWD != "web" || !p.beforeDevWait {
		t.Fatalf("unexpected beforeDevCommand: script=%q cwd=%q wait=%v", p.beforeDevScript, p.beforeDevCWD, p.beforeDevWait)
	}

	// Background hook starts via Executor and stops cleanly via stop().
	exec := &recordingExecutor{}
	stop, err := defaultHookProcess(context.Background(), exec, helpers.HookCommand("linux", "echo bg", root, "aarch64-linux-android", "1.0", true), false, nil, nil)
	if err != nil || stop == nil {
		t.Fatalf("defaultHookProcess bg: stopNil=%v err=%v", stop == nil, err)
	}
	stop()
	if len(exec.started) != 1 || exec.killed != 1 {
		t.Fatalf("expected 1 start and 1 kill, got started=%d killed=%d", len(exec.started), exec.killed)
	}
	// Blocking wait=true hook calls Run and fails on error.
	exec.err = errors.New("exit 1")
	if _, err := defaultHookProcess(context.Background(), exec, helpers.HookCommand("linux", "false", root, "aarch64-linux-android", "1.0", true), true, nil, nil); err == nil {
		t.Fatal("expected blocking hook error")
	}
}

// TestDefaultHookWiring exercises every command using the real default hooks
// (only replacing the outermost process runner).
func TestDefaultHookWiring(t *testing.T) {
	root := writeMinimalProject(t, `,"build":{"beforeBuildCommand":"echo hi","beforeDevCommand":{"script":"echo dev","cwd":"web","wait":false},"frontendDist":"dist"}`)
	if err := os.MkdirAll(filepath.Join(root, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	runner := &recordingExecutor{}
	var out, diag bytes.Buffer
	baseEnv, err := cm.NewEnvForOS(func(k string) (string, bool) { return "/tmp", k == "HOME" || k == "PATH" }, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	envLookup := func(string) (string, bool) { return "", false }

	// 1. ios dev: only NewInterface and Coordinator remain unported (LookupTarget, TargetOps, Resources are wired).
	err = runIOS(context.Background(), "dev", nil, root, cm.NoiseLevelPolite, &out, &diag, iosHooks{
		goos: "darwin", goarch: "arm64", runner: runner, envLookup: envLookup,
		loadEnv: func() (*cm.Env, error) { return baseEnv, nil },
	})
	if err == nil || !strings.Contains(err.Error(), "NewInterface") || !strings.Contains(err.Error(), "Coordinator") || strings.Contains(err.Error(), "LookupTarget") || strings.Contains(err.Error(), "TargetOps") || strings.Contains(err.Error(), "Resources") {
		t.Fatalf("unexpected ios dev default error: %v", err)
	}

	// 2. ios run: LookupTarget, TargetOps, SetupBuild, and EnsureInit are all wired.
	// Seed the initialized Xcode project dir so EnsureInit succeeds without regenerating;
	// reaches the iOS runtime check (runner returns empty output for simctl list runtimes).
	initProj, err := load(root, "ios", nil)
	if err != nil {
		t.Fatal(err)
	}
	genApple := filepath.Join(root, "gen", "apple")
	schemeDir := filepath.Join(genApple, initProj.app.Name()+"_iOS")
	if err := os.MkdirAll(filepath.Join(genApple, initProj.app.Name()+".xcodeproj"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(schemeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(genApple, initProj.app.Name()+".xcodeproj", "project.pbxproj"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(genApple, "project.yml"), []byte("        name: Build Go Code\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(schemeDir, "Info.plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict></dict></plist>`), 0o644); err != nil {
		t.Fatal(err)
	}
	err = runIOS(context.Background(), "run", []string{"--no-watch"}, root, cm.NoiseLevelPolite, &out, &diag, iosHooks{
		goos: "darwin", goarch: "arm64", runner: runner, envLookup: envLookup,
		loadEnv: func() (*cm.Env, error) { return baseEnv, nil },
	})
	if err == nil || strings.Contains(err.Error(), "SetupBuild") || strings.Contains(err.Error(), "LookupTarget") || strings.Contains(err.Error(), "TargetOps") || !strings.Contains(err.Error(), "iOS platform not installed") {
		t.Fatalf("unexpected ios run default error: %v", err)
	}

	// 3. ios build: PlatformVersion, ConfigMetadata, and Resources are populated.
	p, err := load(root, "ios", nil)
	if err != nil {
		t.Fatal(err)
	}
	deps, err := p.iosBuildDeps(&out, &diag, baseEnv, iosHooks{goos: "darwin", goarch: "arm64", runner: runner, envLookup: envLookup})
	if err != nil {
		t.Fatalf("iosBuildDeps: %v", err)
	}
	if deps.BeforeBuild.PlatformVersion == "" || deps.ConfigMetadata.ProductName == nil || *deps.ConfigMetadata.ProductName != "Sample App" {
		t.Fatalf("iosBuildDeps missing PlatformVersion or ProductName: %+v %+v", deps.BeforeBuild, deps.ConfigMetadata)
	}
	if !deps.SetupRunsBeforeBuild || deps.SetupBuild == nil {
		t.Fatalf("iosBuildDeps must wire SetupBuild with SetupRunsBeforeBuild=true")
	}
	beforeCount := len(runner.cmds)
	if err := deps.SetupBuild(&ios.RootBuildOptions{Debug: true}, p.appleConfig(), ios.BuildDirs{Tauri: root}); err != nil {
		t.Fatalf("SetupBuild failed: %v", err)
	}
	if got := len(runner.cmds) - beforeCount; got != 1 {
		t.Fatalf("SetupBuild ran beforeBuildCommand %d times, want 1", got)
	}

	// 4. ios open & android open reject init-only flags.
	if err := runIOS(context.Background(), "open", []string{"--reinstall-deps"}, root, cm.NoiseLevelPolite, &out, &diag, iosHooks{
		goos: "darwin", goarch: "arm64", runner: runner, envLookup: envLookup,
		loadEnv: func() (*cm.Env, error) { return baseEnv, nil },
	}); err == nil {
		t.Fatal("expected ios open to reject --reinstall-deps")
	}
	if err := runAndroid(context.Background(), "open", []string{"--skip-targets-install"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup,
	}); err == nil {
		t.Fatal("expected android open to reject --skip-targets-install")
	}

	// 5. android dev without --no-watch fails explicitly on missing Watch instead of hanging.
	if err := runAndroid(context.Background(), "dev", nil, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup,
	}); err == nil || !strings.Contains(err.Error(), "Watch") {
		t.Fatalf("unexpected android dev error: %v", err)
	}

	// 6. android dev with --open and already-cancelled ctx returns context.Canceled immediately.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := runAndroid(cctx, "dev", []string{"--open"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// 7. android build resolves relative -c overlay into JSON, sets WriteOptions
	// and Resources, and emits a single trailing newline in LogFinished.
	invoking := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	if err := os.MkdirAll(filepath.Join(invoking, "cfg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(invoking, "cfg", "over.json"), []byte(`{"version":"2.3.4"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(invoking); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	var gotBuildOpts android.BuildOptions
	var gotBuildDeps android.BuildDeps
	err = runAndroid(context.Background(), "build", []string{"-c", "cfg/over.json"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup,
		runBuild: func(o android.BuildOptions, _ cm.NoiseLevel, _ android.BuildDirs, _ android.BuildConfigMeta, d android.BuildDeps) (*android.BuiltApplication, error) {
			gotBuildOpts = o
			gotBuildDeps = d
			d.LogFinished([]string{"/a.apk"}, "APK")
			return &android.BuiltApplication{}, nil
		},
	})
	if err != nil {
		t.Fatalf("android build spy failed: %v", err)
	}
	if len(gotBuildOpts.Config) != 1 || !strings.HasPrefix(gotBuildOpts.Config[0], "{") || !strings.Contains(gotBuildOpts.Config[0], `"2.3.4"`) {
		t.Fatalf("opts.Config must contain resolved JSON, got %v", gotBuildOpts.Config)
	}
	if gotBuildDeps.WriteOptions == nil || gotBuildDeps.Resources == nil {
		t.Fatalf("android build must wire WriteOptions and Resources")
	}
	if got := out.String(); !strings.HasSuffix(got, "/a.apk\n") || strings.HasSuffix(got, "\n\n") {
		t.Fatalf("LogFinished emitted wrong trailing newlines: %q", got)
	}
}

func TestPR279ReviewFixes(t *testing.T) {
	root := writeMinimalProject(t, `,"build":{"beforeDevCommand":"echo dev","frontendDist":"dist"}`)
	runner := &recordingExecutor{}
	envLookup := func(k string) (string, bool) { return "/tmp", k == "HOME" || k == "PATH" }
	valErr := errors.New("ANDROID_HOME not set")
	failValidate := func(bool, *cm.Env, android.EnvOpts) (*cmandroid.Env, map[string]string, error) {
		return nil, nil, valErr
	}

	// 1. validateEnv errors fail immediately in dev, run, and android-studio-script
	// without creating gen/android or starting beforeDevCommand.
	var out, diag bytes.Buffer
	var hookStarted int
	hookFn := func(context.Context, util.Runner, util.Command, bool, io.Writer, io.Writer) (func(), error) {
		hookStarted++
		return nil, nil
	}
	if err := runAndroid(context.Background(), "dev", []string{"--no-watch", "--open"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup, validateEnv: failValidate, hookProcess: hookFn,
	}); !errors.Is(err, valErr) {
		t.Fatalf("android dev validateEnv err = %v, want %v", err, valErr)
	}
	if _, err := os.Stat(filepath.Join(root, "gen", "android")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("android dev must not create gen/android when validateEnv fails")
	}
	if hookStarted != 0 {
		t.Fatalf("android dev must not start beforeDevCommand when validateEnv fails")
	}
	if err := runAndroid(context.Background(), "run", []string{"--no-watch"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup, validateEnv: failValidate,
	}); !errors.Is(err, valErr) {
		t.Fatalf("android run validateEnv err = %v, want %v", err, valErr)
	}
	if err := runAndroid(context.Background(), "android-studio-script", nil, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup, validateEnv: failValidate,
	}); !errors.Is(err, valErr) {
		t.Fatalf("android-studio-script validateEnv err = %v, want %v", err, valErr)
	}

	// 2. android run without --no-watch/--open fails explicitly on missing Watch.
	if err := runAndroid(context.Background(), "run", nil, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup, validateEnv: failValidate,
	}); err == nil || !strings.Contains(err.Error(), "Watch") {
		t.Fatalf("android run missing Watch err = %v", err)
	}

	// 3. runAndroid handles nil ctx safely on a non-help path (mutation S05).
	if err := runAndroid(nil, "open", []string{"--bad"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup,
	}); err == nil {
		t.Fatal("expected error for runAndroid(nil, open --bad)")
	} else {
		assertExitCode(t, err, 2)
	}

	// 3b. runAndroidRun LogFinished emits a single trailing newline (mutation N07).
	out.Reset()
	if err := runAndroid(context.Background(), "run", []string{"--no-watch"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup,
		validateEnv: func(bool, *cm.Env, android.EnvOpts) (*cmandroid.Env, map[string]string, error) {
			return &cmandroid.Env{}, nil, nil
		},
		runBuild: func(_ android.BuildOptions, _ cm.NoiseLevel, _ android.BuildDirs, _ android.BuildConfigMeta, d android.BuildDeps) (*android.BuiltApplication, error) {
			d.LogFinished([]string{"/run.apk"}, "APK")
			return &android.BuiltApplication{}, nil
		},
		runApp: func(_ context.Context, _ android.RunCommandOptions, _ cm.NoiseLevel, d android.RunCommandDeps) error {
			_, _, err := d.Build(android.BuildOptions{}, cm.NoiseLevelPolite)
			return err
		},
	}); err != nil {
		t.Fatalf("runAndroidRun LogFinished spy failed: %v", err)
	}
	if got := out.String(); !strings.HasSuffix(got, "/run.apk\n") || strings.HasSuffix(got, "\n\n") {
		t.Fatalf("runAndroidRun LogFinished emitted wrong trailing newlines: %q", got)
	}

	// 3c. Android identifier with hyphen (com.example.my-app) normalizes to com.example.my_app
	// in p.app, Kotlin package path, build.gradle.kts, MainActivity.kt, and proguard-tauri.pro.
	hyphDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hyphDir, "gouri.conf.json"), []byte(`{"productName":"My App","identifier":"com.example.my-app"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	hp, err := load(hyphDir, "android", nil)
	if err != nil {
		t.Fatalf("load hyphenated Android identifier: %v", err)
	}
	if hp.app.Identifier() != "com.example.my_app" {
		t.Fatalf("android app.Identifier() = %q, want %q", hp.app.Identifier(), "com.example.my_app")
	}
	var initOut, initDiag bytes.Buffer
	if err := hp.initAndroid(&initOut, &initDiag); err != nil {
		t.Fatalf("initAndroid with com.example.my-app failed: %v", err)
	}
	genDir := filepath.Join(hyphDir, "gen", "android")
	ktPath := filepath.Join(genDir, "app", "src", "main", "java", "com", "example", "my_app", "MainActivity.kt")
	ktBytes, err := os.ReadFile(ktPath)
	if err != nil || !strings.Contains(string(ktBytes), "package com.example.my_app") {
		t.Fatalf("MainActivity.kt missing normalized package: err=%v body=%q", err, string(ktBytes))
	}
	gradleBytes, err := os.ReadFile(filepath.Join(genDir, "app", "build.gradle.kts"))
	if err != nil || !strings.Contains(string(gradleBytes), `namespace = "com.example.my_app"`) || !strings.Contains(string(gradleBytes), `applicationId = "com.example.my_app"`) {
		t.Fatalf("build.gradle.kts missing normalized identifier: err=%v", err)
	}
	proBytes, err := os.ReadFile(filepath.Join(genDir, "app", "proguard-tauri.pro"))
	if err != nil || !strings.Contains(string(proBytes), "com.example.my_app") || strings.Contains(string(proBytes), "com.example.my-app") {
		t.Fatalf("proguard-tauri.pro must use normalized com.example.my_app: err=%v body=%q", err, string(proBytes))
	}
	// iOS normalizes '_' to '-'.
	iosDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(iosDir, "gouri.conf.json"), []byte(`{"productName":"My App","identifier":"com.example.my_app"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ip, err := load(iosDir, "ios", nil)
	if err != nil || ip.app.Identifier() != "com.example.my-app" {
		t.Fatalf("ios app.Identifier() = %q err=%v, want com.example.my-app", ip.app.Identifier(), err)
	}

	// 4. envAdd overrides HookCommand defaults in runAndroidDev SetupDev.
	var gotEnv map[string]string
	err = runAndroid(context.Background(), "dev", []string{"--no-watch", "--open"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup,
		validateEnv: func(bool, *cm.Env, android.EnvOpts) (*cmandroid.Env, map[string]string, error) {
			return &cmandroid.Env{}, nil, nil
		},
		hookProcess: func(_ context.Context, _ util.Runner, cmd util.Command, _ bool, _, _ io.Writer) (func(), error) {
			gotEnv = cmd.Env
			return nil, nil
		},
		runDev: func(_ context.Context, _ android.DevOptions, _ cm.NoiseLevel, d android.DevDeps) (android.DevRunState, error) {
			return android.DevRunState{}, d.SetupDev(&android.RootDevOptions{}, d.TauriConfig, map[string]string{
				"TAURI_ENV_DEBUG": "false",
				"TAURI_DEV_HOST":  "192.168.1.5",
			})
		},
	})
	if err != nil {
		t.Fatalf("runAndroidDev env override failed: %v", err)
	}
	if gotEnv["TAURI_ENV_DEBUG"] != "false" || gotEnv["TAURI_DEV_HOST"] != "192.168.1.5" {
		t.Fatalf("envAdd must override HookCommand defaults, got %+v", gotEnv)
	}

	// 5. Base .conf.json parses JSON5 comments matching tauri-utils config-json5.
	json5Dir := t.TempDir()
	confWithComments := "{\n// line comment\n\"productName\":\"Demo\",/* block */\"identifier\":\"com.example.demo\",\n}\n"
	if err := os.WriteFile(filepath.Join(json5Dir, "gouri.conf.json"), []byte(confWithComments), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, err := load(json5Dir, "android", nil); err != nil || p.ProductName != "Demo" || p.Identifier != "com.example.demo" {
		t.Fatalf("load JSON5 comments in base .conf.json: p=%+v err=%v", p, err)
	}

	// 6. open and android/ios subcommand arg errors return exit code 2.
	for _, err := range []error{
		func() error { _, e := openArgs("ios", []string{"--bad"}, envLookup); return e }(),
		runAndroid(context.Background(), "build", []string{"--no-such-flag"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{runner: runner, envLookup: envLookup}),
		runAndroid(context.Background(), "dev", []string{"--no-such-flag"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{runner: runner, envLookup: envLookup}),
		runAndroid(context.Background(), "run", []string{"--no-such-flag"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{runner: runner, envLookup: envLookup}),
	} {
		assertExitCode(t, err, 2)
	}
}

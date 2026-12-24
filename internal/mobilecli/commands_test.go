// SPDX-License-Identifier: Apache-2.0 OR MIT
package mobilecli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/android"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/ios"
)

type fakeRunner struct {
	cmds []util.Command
	err  error
}

func (f *fakeRunner) Run(cmd util.Command) (util.CommandOutput, error) {
	f.cmds = append(f.cmds, cmd)
	return util.CommandOutput{}, f.err
}

func writeMinimalProject(t *testing.T, extra string) string {
	t.Helper()
	root := t.TempDir()
	cfg := `{"productName":"Sample App","identifier":"com.example.sample","version":"1.2.3"` + extra + `}`
	if err := os.WriteFile(filepath.Join(root, "gouri.conf.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestParseVerbosity(t *testing.T) {
	n, rest := parseVerbosity([]string{"-vv", "build", "--verbose", "-d", "--", "-v"})
	if n != 3 {
		t.Fatalf("verbosity = %d, want 3", n)
	}
	want := []string{"build", "-d", "--", "-v"}
	if !slices.Equal(rest, want) {
		t.Fatalf("rest = %v, want %v", rest, want)
	}
}

func TestResolveScriptRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	if got := resolveScriptRoot(filepath.Join(root, "gen", "android"), "gen/android"); got != root {
		t.Fatalf("android script root = %q, want %q", got, root)
	}
	if got := resolveScriptRoot(filepath.Join(root, "gen", "apple"), "gen/apple"); got != root {
		t.Fatalf("ios script root = %q, want %q", got, root)
	}
	if got := resolveScriptRoot(root, "gen/apple"); got != root {
		t.Fatalf("root unchanged = %q, want %q", got, root)
	}
}

func TestOpenIDEAcrossHostOSes(t *testing.T) {
	env, err := cm.NewEnvForOS(func(k string) (string, bool) {
		switch k {
		case "HOME":
			return "/home/dev", true
		case "PATH":
			return "/usr/bin", true
		default:
			return "", false
		}
	}, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	r := &fakeRunner{}
	if err := openIDE(r, "Xcode", "/proj/gen/apple", env, openDeps{goos: "darwin", xcodeDevDir: "/Xcode/Dev"}); err != nil {
		t.Fatalf("darwin openIDE: %v", err)
	}
	if len(r.cmds) != 1 || r.cmds[0].Program != "open" {
		t.Fatalf("darwin cmds = %+v", r.cmds)
	}

	r = &fakeRunner{}
	if err := openIDE(r, "Android Studio", "/proj/gen/android", env, openDeps{
		goos:      "linux",
		home:      "/home/dev",
		envLookup: func(k string) (string, bool) { return "/tmp", k == "HOME" || k == "PATH" },
	}); err != nil {
		t.Fatalf("linux openIDE: %v", err)
	}
	if len(r.cmds) != 1 {
		t.Fatalf("linux cmds = %+v", r.cmds)
	}

	r = &fakeRunner{}
	if err := openIDE(r, "Android Studio", `C:\proj\gen\android`, env, openDeps{
		goos: "windows",
		lookPath: func(name string) (string, bool) {
			return `C:\Android\bin\studio.cmd`, name == "studio.cmd"
		},
	}); err != nil {
		t.Fatalf("windows openIDE: %v", err)
	}
	if len(r.cmds) != 1 {
		t.Fatalf("windows cmds = %+v", r.cmds)
	}

	if err := openIDE(r, "Xcode", "/proj", env, openDeps{goos: "plan9"}); err == nil {
		t.Fatal("expected unsupported OS error")
	}
}

func TestAndroidCommandDispatch(t *testing.T) {
	root := writeMinimalProject(t, `,"build":{"beforeBuildCommand":{"script":"echo build","cwd":"web"},"devUrl":"http://127.0.0.1:1420"}`)
	var out, diag bytes.Buffer
	var (
		buildCalled, devCalled, runCalled, scriptCalled, openCalled bool
		gotBeforeCmd, gotBeforeCWD, gotScriptRoot                   string
	)
	hooks := androidHooks{
		envLookup: func(k string) (string, bool) { return "/tmp", k == "HOME" || k == "PATH" },
		validateEnv: func(bool, *cm.Env, android.EnvOpts) (*cmandroid.Env, map[string]string, error) {
			base, _ := cm.NewEnvForOS(func(k string) (string, bool) { return "/tmp", k == "HOME" || k == "PATH" }, "darwin")
			return &cmandroid.Env{Base: base}, nil, nil
		},
		runBuild: func(opts android.BuildOptions, noise cm.NoiseLevel, dirs android.BuildDirs, meta android.BuildConfigMeta, deps android.BuildDeps) (*android.BuiltApplication, error) {
			buildCalled = true
			if noise != cm.NoiseLevelLoudAndProud || !opts.Debug || dirs.Tauri != root {
				t.Fatalf("build args mismatch: opts=%+v noise=%v dirs=%+v", opts, noise, dirs)
			}
			if len(meta.BeforeBuildCommand) == 1 {
				gotBeforeCmd = meta.BeforeBuildCommand[0]
			}
			gotBeforeCWD = meta.BeforeBuildCWD
			return &android.BuiltApplication{}, nil
		},
		runDev: func(_ context.Context, opts android.DevOptions, _ cm.NoiseLevel, deps android.DevDeps) (android.DevRunState, error) {
			devCalled = true
			if deps.DevURL == nil || deps.DevURL.String() != "http://127.0.0.1:1420" {
				t.Fatalf("dev url = %v", deps.DevURL)
			}
			return android.DevRunState{}, nil
		},
		runApp: func(_ context.Context, opts android.RunCommandOptions, _ cm.NoiseLevel, deps android.RunCommandDeps) error {
			runCalled = true
			if opts.Device == nil || *opts.Device != "emu-1" {
				t.Fatalf("run device = %v", opts.Device)
			}
			return nil
		},
		runScript: func(opts android.AndroidStudioScriptOptions, deps android.AndroidStudioScriptDeps) error {
			scriptCalled = true
			gotScriptRoot = deps.TauriDir
			if deps.EnsureInit == nil {
				t.Fatal("android-studio-script must wire EnsureInit")
			}
			// Calling EnsureInit on a missing projectDir must fail (not regenerate the project).
			missingDir := filepath.Join(t.TempDir(), "does-not-exist")
			if err := deps.EnsureInit(deps.Identifier, deps.App, missingDir); err == nil {
				t.Fatal("expected EnsureInit to fail when projectDir does not exist")
			}
			if _, statErr := os.Stat(missingDir); !os.IsNotExist(statErr) {
				t.Fatalf("EnsureInit must not create/regenerate missing projectDir %s", missingDir)
			}
			if deps.TargetLibPath == nil {
				t.Fatal("android-studio-script must wire TargetLibPath")
			}
			x86, _ := cmandroid.ForName("x86_64")
			gotLib := deps.TargetLibPath(x86, cm.ProfileDebug)
			if !strings.HasSuffix(filepath.ToSlash(gotLib), "gen/android/app/src/main/jniLibs/x86_64/"+deps.Config.SoName()) {
				t.Fatalf("TargetLibPath = %q, want jniLibs/x86_64/%s", gotLib, deps.Config.SoName())
			}
			return nil
		},
		openStudio: func(cfg *cmandroid.Config, _ *cmandroid.Env) error {
			openCalled = true
			if !strings.HasSuffix(filepath.ToSlash(cfg.ProjectDir()), "gen/android") {
				t.Fatalf("open projectDir = %q", cfg.ProjectDir())
			}
			return nil
		},
		watch:    func(context.Context, android.DevWatchRequest, func(android.DevWatchBatch) error) error { return nil },
		watchRun: func(context.Context, []string, func(*android.TauriConfig) error) error { return nil },
	}
	if err := runAndroid(context.Background(), "build", []string{"-d"}, root, cm.NoiseLevelLoudAndProud, &out, &diag, hooks); err != nil {
		t.Fatalf("android build: %v", err)
	}
	if gotBeforeCmd != "echo build" || gotBeforeCWD != "web" {
		t.Fatalf("beforeBuild = (%q, %q)", gotBeforeCmd, gotBeforeCWD)
	}
	if err := runAndroid(context.Background(), "dev", nil, root, cm.NoiseLevelPolite, &out, &diag, hooks); err != nil {
		t.Fatalf("android dev: %v", err)
	}
	if err := runAndroid(context.Background(), "run", []string{"emu-1"}, root, cm.NoiseLevelPolite, &out, &diag, hooks); err != nil {
		t.Fatalf("android run: %v", err)
	}
	if err := runAndroid(context.Background(), "android-studio-script", []string{"--target", "aarch64"}, filepath.Join(root, "gen", "android"), cm.NoiseLevelPolite, &out, &diag, hooks); err != nil {
		t.Fatalf("android-studio-script: %v", err)
	}
	if err := runAndroid(context.Background(), "open", nil, root, cm.NoiseLevelPolite, &out, &diag, hooks); err != nil {
		t.Fatalf("android open: %v", err)
	}
	if !buildCalled || !devCalled || !runCalled || !scriptCalled || !openCalled {
		t.Fatalf("expected all android handlers called: build=%v dev=%v run=%v script=%v open=%v", buildCalled, devCalled, runCalled, scriptCalled, openCalled)
	}
	if gotScriptRoot != root {
		t.Fatalf("script root = %q, want %q", gotScriptRoot, root)
	}
}

func TestIOSCommandDispatch(t *testing.T) {
	root := writeMinimalProject(t, `,"build":{"beforeBuildCommand":"echo ios-build","devUrl":"http://127.0.0.1:1420"}`)
	var out, diag bytes.Buffer
	var (
		buildCalled, devCalled, runCalled, scriptCalled, openCalled bool
		gotScriptRoot                                               string
	)
	baseEnv, err := cm.NewEnvForOS(func(k string) (string, bool) { return "/tmp", k == "HOME" || k == "PATH" }, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	hooks := iosHooks{
		goos:      "darwin",
		goarch:    "arm64",
		runner:    &fakeRunner{},
		envLookup: func(k string) (string, bool) { return "/tmp", k == "HOME" || k == "PATH" },
		loadEnv:   func() (*cm.Env, error) { return baseEnv, nil },
		runBuild: func(_ context.Context, opts ios.BuildOptions, noise cm.NoiseLevel, dirs ios.BuildDirs, deps ios.BuildDeps) (*ios.BuiltApplication, error) {
			buildCalled = true
			if noise != cm.NoiseLevelFranklyQuitePedantic || !opts.Debug || dirs.Tauri != root || deps.BeforeBuild.Script != "echo ios-build" {
				t.Fatalf("ios build mismatch: opts=%+v noise=%v dirs=%+v before=%+v", opts, noise, dirs, deps.BeforeBuild)
			}
			if deps.EnsureInit == nil {
				t.Fatal("ios build must wire EnsureInit")
			}
			missingDir := filepath.Join(t.TempDir(), "does-not-exist")
			if err := deps.EnsureInit(deps.TauriConfig, deps.App, missingDir, true); err == nil {
				t.Fatal("expected ios build EnsureInit to fail when projectDir does not exist")
			}
			if _, statErr := os.Stat(missingDir); !os.IsNotExist(statErr) {
				t.Fatalf("ios build EnsureInit must not create missing projectDir %s", missingDir)
			}
			return &ios.BuiltApplication{}, nil
		},
		runDev: func(_ context.Context, _ ios.DevOptions, _ cm.NoiseLevel, deps ios.DevDeps) error {
			devCalled = true
			cfg, err := deps.LoadTauriConfig(nil, root)
			if err != nil || cfg.DevURL == nil || cfg.DevURL.String() != "http://127.0.0.1:1420" {
				t.Fatalf("ios dev config: (%+v, %v)", cfg, err)
			}
			if deps.EnsureInit == nil {
				t.Fatal("ios dev must wire EnsureInit")
			}
			missingDir := filepath.Join(t.TempDir(), "does-not-exist")
			if err := deps.EnsureInit(cfg.TauriConfig, "", missingDir, mobile.TargetIos, false); err == nil {
				t.Fatal("expected ios dev EnsureInit to fail when projectDir does not exist")
			}
			if _, statErr := os.Stat(missingDir); !os.IsNotExist(statErr) {
				t.Fatalf("ios dev EnsureInit must not create missing projectDir %s", missingDir)
			}
			return nil
		},
		runApp: func(_ context.Context, opts ios.RunOptions, _ cm.NoiseLevel, _ ios.RunDeps) error {
			runCalled = true
			if !opts.NoWatch {
				t.Fatalf("expected --no-watch parsed")
			}
			return nil
		},
		runScript: func(_ ios.XcodeScriptOptions, deps ios.XcodeScriptDeps) error {
			scriptCalled = true
			gotScriptRoot = deps.TauriDir
			if deps.EnsureInit == nil {
				t.Fatal("ios xcode-script must wire EnsureInit")
			}
			appleCfg, _, err := deps.GetConfig(mobile.CliOptions{})
			if err != nil {
				t.Fatalf("ios xcode-script GetConfig: %v", err)
			}
			if err := deps.EnsureInit(appleCfg); err == nil {
				t.Fatal("expected ios xcode-script EnsureInit to fail when projectDir does not exist")
			}
			if _, statErr := os.Stat(appleCfg.ProjectDir()); !os.IsNotExist(statErr) {
				t.Fatalf("ios xcode-script EnsureInit must not create missing projectDir %s", appleCfg.ProjectDir())
			}
			return nil
		},
		openXcode: func(dir string, _ *cm.Env) error {
			openCalled = true
			if !strings.HasSuffix(filepath.ToSlash(dir), "gen/apple") {
				t.Fatalf("ios open dir = %q", dir)
			}
			return nil
		},
	}
	if err := runIOS(context.Background(), "build", []string{"-d"}, root, cm.NoiseLevelFranklyQuitePedantic, &out, &diag, hooks); err != nil {
		t.Fatalf("ios build: %v", err)
	}
	if err := runIOS(context.Background(), "dev", nil, root, cm.NoiseLevelPolite, &out, &diag, hooks); err != nil {
		t.Fatalf("ios dev: %v", err)
	}
	if err := runIOS(context.Background(), "run", []string{"--no-watch"}, root, cm.NoiseLevelPolite, &out, &diag, hooks); err != nil {
		t.Fatalf("ios run: %v", err)
	}
	if err := runIOS(context.Background(), "xcode-script", []string{
		"--platform", "iOS Simulator",
		"--sdk-root", "/sdk",
		"--framework-search-paths", "/fw",
		"--header-search-paths", "/hdr",
		"--gcc-preprocessor-definitions", "",
		"--configuration", "debug",
		"arm64",
	}, filepath.Join(root, "gen", "apple"), cm.NoiseLevelPolite, &out, &diag, hooks); err != nil {
		t.Fatalf("ios xcode-script: %v", err)
	}
	if err := runIOS(context.Background(), "open", nil, root, cm.NoiseLevelPolite, &out, &diag, hooks); err != nil {
		t.Fatalf("ios open: %v", err)
	}
	if !buildCalled || !devCalled || !runCalled || !scriptCalled || !openCalled {
		t.Fatalf("expected all ios handlers called: build=%v dev=%v run=%v script=%v open=%v", buildCalled, devCalled, runCalled, scriptCalled, openCalled)
	}
	if gotScriptRoot != root {
		t.Fatalf("ios script root = %q, want %q", gotScriptRoot, root)
	}

	// Non-macOS host rejects all iOS commands cleanly.
	hooks.goos = "linux"
	if err := runIOS(context.Background(), "build", nil, root, cm.NoiseLevelPolite, &out, &diag, hooks); err == nil || !strings.Contains(err.Error(), "macOS") {
		t.Fatalf("expected macOS error, got %v", err)
	}
	// Error propagation.
	hooks.goos = "darwin"
	hooks.runBuild = func(context.Context, ios.BuildOptions, cm.NoiseLevel, ios.BuildDirs, ios.BuildDeps) (*ios.BuiltApplication, error) {
		return nil, errors.New("boom")
	}
	if err := runIOS(context.Background(), "build", nil, root, cm.NoiseLevelPolite, &out, &diag, hooks); err == nil || err.Error() != "boom" {
		t.Fatalf("expected boom error, got %v", err)
	}
}

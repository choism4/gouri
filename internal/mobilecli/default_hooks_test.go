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
	"sync"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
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

	// 2. ios run: LookupTarget, TargetOps, and SetupBuild are all wired;
	// reaches PrepareGoBuild (which fails only because writeMinimalProject has no go.mod).
	err = runIOS(context.Background(), "run", []string{"--no-watch"}, root, cm.NoiseLevelPolite, &out, &diag, iosHooks{
		goos: "darwin", goarch: "arm64", runner: runner, envLookup: envLookup,
		loadEnv: func() (*cm.Env, error) { return baseEnv, nil },
	})
	if err == nil || strings.Contains(err.Error(), "SetupBuild") || strings.Contains(err.Error(), "LookupTarget") || strings.Contains(err.Error(), "TargetOps") || !strings.Contains(err.Error(), "go list") {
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

	// 7. android build with relative -c overlay from a different cwd resolves once.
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
	err = runAndroid(context.Background(), "build", []string{"-c", "cfg/over.json"}, root, cm.NoiseLevelPolite, &out, &diag, androidHooks{
		runner: runner, envLookup: envLookup,
	})
	if err == nil || strings.Contains(err.Error(), "no such file or directory") {
		t.Fatalf("expected overlay to resolve against invoking cwd (not fail with ENOENT): %v", err)
	}
}

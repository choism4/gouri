// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ios

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmapple "github.com/choism4/gouri/internal/port/cargomobile2/apple"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	u "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

const (
	simulatorList  = `{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-18-0":[{"name":"iPhone 16","udid":"SIM-1"}]}}`
	simulatorsList = `{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-18-0":[{"name":"iPhone 15","udid":"SIM-15"},{"name":"iPhone 16","udid":"SIM-1"}]}}`
	noPhones       = `{"result":{"devices":[]}}`
	onePhone       = `{"result":{"devices":[{"identifier":"DEV-1","connectionProperties":{"tunnelState":"connected","pairingState":"paired"},"deviceProperties":{"name":"Phone"},"hardwareProperties":{"udid":"UDID-1","cpuType":{"name":"arm64"},"productType":"iPhone 15 Pro","platform":"iOS"}}]}}`
)

// tools answers like xcrun, simctl and devicectl. It implements RunContext, so
// a command can block until it is cancelled.
type tools struct {
	mu                         sync.Mutex
	calls                      []u.Command
	simulators, phones, images string
	block                      string // a command line that contains this blocks
	blocked                    func()
}

func (f *tools) Run(c u.Command) (u.CommandOutput, error) {
	return f.RunContext(context.Background(), c)
}

func (f *tools) RunContext(ctx context.Context, c u.Command) (u.CommandOutput, error) {
	line := strings.Join(c.Argv(), " ")
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	if f.block != "" && strings.Contains(line, f.block) {
		f.blocked()
		<-ctx.Done()
		return u.CommandOutput{}, ctx.Err()
	}
	switch {
	case strings.Contains(line, "devicectl list"):
		return u.CommandOutput{}, os.WriteFile(c.Args[slices.Index(c.Args, "--json-output")+1], []byte(f.phones), 0o600)
	case strings.Contains(line, "list runtimes"):
		return u.CommandOutput{Stdout: []byte(f.images)}, nil
	case strings.Contains(line, "simctl list"):
		return u.CommandOutput{Stdout: []byte(f.simulators)}, nil
	}
	return u.CommandOutput{}, nil
}

func (f *tools) ran(part string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.Contains(strings.Join(c.Argv(), " "), part) {
			n++
		}
	}
	return n
}

type fakeTargetOps struct {
	build    func(u.Runner, *cmapplecfg.Config) error
	profiles []cm.Profile
}

func (f *fakeTargetOps) Build(r u.Runner, _ *device.Device, cfg *cmapplecfg.Config, _ *cm.Env, _ cm.NoiseLevel, p cm.Profile, _ bool) error {
	f.profiles = append(f.profiles, p)
	if f.build != nil {
		return f.build(r, cfg)
	}
	return nil
}
func (f *fakeTargetOps) Archive(_ u.Runner, _ *cmapplecfg.Config, _ *cm.Env, _ cm.NoiseLevel, p cm.Profile, _ *string, _ bool) error {
	f.profiles = append(f.profiles, p)
	return nil
}
func (f *fakeTargetOps) Export(u.Runner, *cmapplecfg.Config, *cm.Env, cm.NoiseLevel, bool) error {
	return nil
}

type fakeDevInterface struct {
	dir string
	err error
}

func (fakeDevInterface) AppSettings() mobile.AppSettings { return fakeAppSettings{} }
func (f fakeDevInterface) OutDir(bool, string, string) (string, error) {
	return f.dir, f.err
}

// fakeCoordinator serves one app, or as many as watch asks for.
type fakeCoordinator struct {
	setup  func(context.Context, *RootDevOptions) error
	watch  func(ctx context.Context, restart func() (mobile.DevProcess, error)) error
	opts   RootDevOptions
	mobile MobileOptions
	env    map[string]string
	kills  int
	// kills at the moment run returned its error to MobileDev
	killsInside int
}

func (f *fakeCoordinator) Setup(ctx context.Context, o *RootDevOptions, _ *DevTauriConfig, _ Dirs, env map[string]string) error {
	f.opts, f.env = *o, env
	if f.setup != nil {
		return f.setup(ctx, o)
	}
	return nil
}
func (f *fakeCoordinator) KillBeforeDevProcess() { f.kills++ }
func (f *fakeCoordinator) MobileDev(ctx context.Context, cfg *DevTauriConfig, opts MobileOptions, _ Dirs, run func(MobileOptions, *DevTauriConfig) (mobile.DevProcess, error)) error {
	f.mobile = opts
	restart := func() (mobile.DevProcess, error) { return run(opts, cfg) }
	if f.watch != nil {
		return f.watch(ctx, restart)
	}
	_, err := restart()
	f.killsInside = f.kills
	return err
}

type world struct {
	root      string
	tools     *tools
	ops       *fakeTargetOps
	coord     *fakeCoordinator
	devURL    string
	loaded    [][]string
	opened    int
	workdir   string
	inits     int
	setupOpts RootBuildOptions
	dev       DevDeps
	run       RunDeps
}

func newWorld(t *testing.T) *world {
	t.Helper()
	root := t.TempDir()
	cfg, _ := makeTestIOSConfig(t, root)
	env, _ := makeFakeIOSEnv(t, root)
	if err := os.WriteFile(filepath.Join(root, "gen", "apple", "Demo.xcodeproj", "project.pbxproj"), []byte(samplePbxproj), 0o644); err != nil {
		t.Fatal(err)
	}
	w := &world{root: root, ops: &fakeTargetOps{}, coord: &fakeCoordinator{},
		tools: &tools{simulators: simulatorList, phones: noPhones, images: `{"runtimes":[{"name":"iOS 18.0"}]}`}}
	load := func(config []string, _ string) (DevTauriConfig, error) {
		w.loaded = append(w.loaded, slices.Clone(config))
		out := DevTauriConfig{Raw: mobile.TauriConfig{Identifier: "com.example.demo"}}
		if w.devURL != "" {
			out.DevURL, _ = url.Parse(w.devURL)
		}
		return out, nil
	}
	loadEnv := func() (*cm.Env, error) { return env, nil }
	open := func(string, *cm.Env) error { w.opened++; return nil }
	environ := []string{"PATH=" + os.Getenv("PATH"), "APPLE_DEVELOPMENT_TEAM=TEAM123456", "TAURI_SAMPLE=public", "TAURI_SAMPLE_TOKEN=hidden", "IOS_CERTIFICATE_PASSWORD=PRIVATE_MARKER"}
	w.dev = DevDeps{
		Runner: w.tools, GOOS: "darwin", GOARCH: "arm64", Dirs: Dirs{Tauri: root},
		LookupTarget: testLookupTarget, TargetOps: w.ops, LoadEnv: loadEnv, LoadTauriConfig: load,
		NewInterface: func(DevTauriConfig, string, string) (DevInterface, error) {
			return fakeDevInterface{dir: filepath.Join(root, "out")}, nil
		},
		SetWorkingDir: func(dir string) error { w.workdir = dir; return nil },
		EnsureInit:    func(TauriConfig, string, string, mobile.Target, bool) error { w.inits++; return nil },
		Resources:     func(DevTauriConfig) ([]ResourceEntry, error) { return nil, nil },
		LocalIP: mobile.LocalIPDeps{
			DetectLocalIP: func() (net.IP, error) { return net.ParseIP("10.0.0.9"), nil },
			ListNetIfas:   func() ([]net.IP, error) { return []net.IP{net.ParseIP("10.0.0.1"), net.ParseIP("10.0.0.2")}, nil },
			Log:           func(string) {},
		},
		Coordinator: w.coord, OpenXcode: open, Environ: environ,
	}
	w.run = RunDeps{
		BuildDeps: BuildDeps{Runner: w.tools, Environ: environ, HostGOARCH: "arm64", Config: cfg, OutDir: filepath.Join(root, "out"), OpenXcode: open,
			EnsureInit:  func(TauriConfig, *app.App, string, bool) error { w.inits++; return nil },
			SetupBuild:  func(o *RootBuildOptions, _ TauriConfig, _ BuildDirs) error { w.setupOpts = *o; return nil },
			SigningDeps: SigningDeps{HomeDir: func() (string, error) { return root, nil }}},
		GOOS: "darwin", Dirs: Dirs{Tauri: root}, LookupTarget: testLookupTarget, TargetOps: w.ops, LoadEnv: loadEnv, LoadTauriConfig: load,
		Watch: func(_ context.Context, cfg *DevTauriConfig, _ WatcherOptions, run func(*DevTauriConfig) (mobile.DevProcess, error), _ Dirs) error {
			_, err := run(cfg)
			return err
		},
	}
	return w
}

func (w *world) served() bool {
	_, err := os.Stat(mobile.OptionsServerFile(mobile.TargetIos, w.root))
	return err == nil
}

// released checks everything a command owns apart from its processes.
func (w *world) released(t *testing.T) {
	t.Helper()
	if _, err := mobile.FetchOptions(mobile.TargetIos, w.root); err == nil || w.served() {
		t.Error("the options are still served")
	}
	for _, dir := range []string{filepath.Dir(mobile.OptionsServerFile(mobile.TargetIos, w.root)), filepath.Join(w.root, "out")} {
		if _, err := os.Stat(dir); err != nil {
			continue // the command did not come so far
		}
		l, err := lockDir(dir)
		if err != nil {
			t.Errorf("lock in %s: %v", filepath.Base(dir), err)
			continue
		}
		if err = unlockBuild(l); err != nil {
			t.Error(err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(w.root, "tauri-export-options-*")); len(left) != 0 {
		t.Errorf("export options left: %v", left)
	}
}

func sameGoroutines(t *testing.T, before int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > before; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<16)
			t.Fatalf("%d goroutines, %d before:\n%s", runtime.NumGoroutine(), before, buf[:runtime.Stack(buf, true)])
		}
	}
}

func finished(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the command does not return")
		return nil
	}
}

func TestMissingPartsAreNamed(t *testing.T) {
	check := func(name string, w *world, err error) {
		t.Helper()
		if err == nil || !strings.HasSuffix(err.Error(), ": "+name) {
			t.Errorf("without %s: %v", name, err)
		}
		if len(w.tools.calls) != 0 || len(w.ops.profiles) != 0 || w.opened != 0 || len(w.loaded) != 0 {
			t.Errorf("without %s the command still started", name)
		}
	}
	for name, remove := range map[string]func(*DevDeps){
		"Runner":          func(d *DevDeps) { d.Runner = nil },
		"Dirs.Tauri":      func(d *DevDeps) { d.Dirs.Tauri = "" },
		"LookupTarget":    func(d *DevDeps) { d.LookupTarget = nil },
		"TargetOps":       func(d *DevDeps) { d.TargetOps = nil },
		"LoadEnv":         func(d *DevDeps) { d.LoadEnv = nil },
		"LoadTauriConfig": func(d *DevDeps) { d.LoadTauriConfig = nil },
		"NewInterface":    func(d *DevDeps) { d.NewInterface = nil },
		"SetWorkingDir":   func(d *DevDeps) { d.SetWorkingDir = nil },
		"EnsureInit":      func(d *DevDeps) { d.EnsureInit = nil },
		"Resources":       func(d *DevDeps) { d.Resources = nil },
		"Coordinator":     func(d *DevDeps) { d.Coordinator = nil },
	} {
		w := newWorld(t)
		remove(&w.dev)
		check(name, w, DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev))
	}
	for name, remove := range map[string]func(*RunDeps, *RunOptions){
		"Runner":              func(d *RunDeps, _ *RunOptions) { d.Runner = nil },
		"Dirs.Tauri":          func(d *RunDeps, _ *RunOptions) { d.Dirs.Tauri = "" },
		"LookupTarget":        func(d *RunDeps, _ *RunOptions) { d.LookupTarget = nil },
		"TargetOps":           func(d *RunDeps, _ *RunOptions) { d.TargetOps = nil },
		"LoadEnv":             func(d *RunDeps, _ *RunOptions) { d.LoadEnv = nil },
		"LoadTauriConfig":     func(d *RunDeps, _ *RunOptions) { d.LoadTauriConfig = nil },
		"Config or GetConfig": func(d *RunDeps, _ *RunOptions) { d.Config = nil },
		"EnsureInit":          func(d *RunDeps, _ *RunOptions) { d.EnsureInit = nil },
		"SetupBuild":          func(d *RunDeps, _ *RunOptions) { d.SetupBuild = nil },
		"OpenXcode":           func(d *RunDeps, o *RunOptions) { d.OpenXcode = nil; o.Open = true },
		"Watch":               func(d *RunDeps, _ *RunOptions) { d.Watch = nil },
	} {
		w := newWorld(t)
		var o RunOptions
		remove(&w.run, &o)
		check(name, w, RunCommand(context.Background(), o, cm.NoiseLevelPolite, w.run))
	}
	// A part that the options do not need is not asked for.
	w := newWorld(t)
	w.run.Watch, w.run.OpenXcode = nil, nil
	if err := RunCommand(context.Background(), RunOptions{NoWatch: true}, cm.NoiseLevelPolite, w.run); err != nil {
		t.Error(err)
	}
}

// Everything dev.rs hands to the dev server, the tools and the Xcode script.
func TestDevValuesArrive(t *testing.T) {
	stop := errors.New("stop here")
	for _, tc := range []struct{ name, devURL string }{{"built-in server", ""}, {"localhost", "http://localhost:1420/app?x=1"}} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.devURL, w.tools.phones = tc.devURL, onePhone
			cert := filepath.Join(w.root, "root.pem")
			if err := os.WriteFile(cert, []byte("CERTIFICATE"), 0o600); err != nil {
				t.Fatal(err)
			}
			w.coord.setup = func(_ context.Context, o *RootDevOptions) error {
				o.Config = append(o.Config, `{"from":"setup"}`)
				return nil
			}
			var options mobile.CliOptions
			w.ops.build = func(r u.Runner, _ *cmapplecfg.Config) error {
				var err error
				if options, err = mobile.FetchOptions(mobile.TargetIos, w.root); err != nil {
					t.Error(err)
				}
				if _, err = r.Run(u.Cmd(u.AddEnv(nil), "xcodebuild", "sample")); err != nil {
					t.Error(err)
				}
				return stop
			}
			err := DevCommand(context.Background(), DevOptions{RootCertificatePath: &cert, Config: []string{`{"a":1}`}, Features: []string{"f"}, Args: []string{"x"}, ExitOnPanic: true}, cm.NoiseLevelLoudAndProud, w.dev)
			if !errors.Is(err, stop) {
				t.Fatal(err)
			}
			vars := map[string]string{
				"TAURI_DEV_HOST": "10.0.0.9", "TRUNK_SERVE_ADDRESS": "10.0.0.9", "TAURI_DEV_ROOT_CERTIFICATE": "CERTIFICATE",
				"TAURI_IOS_PROJECT_PATH": w.run.Config.ProjectDir(), "TAURI_IOS_APP_NAME": "Demo",
			}
			if !reflect.DeepEqual(w.coord.env, vars) {
				t.Errorf("Setup got %v", w.coord.env)
			}
			tool := w.tools.calls[slices.IndexFunc(w.tools.calls, func(c u.Command) bool { return c.Program == "xcodebuild" })]
			for k, v := range vars {
				if tool.Env[k] != v {
					t.Errorf("tool: %s=%q", k, tool.Env[k])
				}
				if strings.HasPrefix(k, "TAURI") && options.Vars[k] != v {
					t.Errorf("options: %s=%q", k, options.Vars[k])
				}
			}
			if options.Vars["TAURI_SAMPLE"] != "public" || options.Vars["TAURI_SAMPLE_TOKEN"] != "" || tool.Env["IOS_CERTIFICATE_PASSWORD"] != "" {
				t.Errorf("published %v", options.Vars)
			}
			var config []string
			for _, c := range options.Config {
				config = append(config, string(c))
			}
			overlay := `{"build":{"devUrl":"http://10.0.0.9:1420/app?x=1"}}`
			want := []string{`{"a":1}`, overlay, `{"from":"setup"}`}
			if tc.devURL == "" {
				want = slices.Delete(want, 1, 2)
				if !w.coord.opts.Host.Equal(net.ParseIP("10.0.0.9")) {
					t.Errorf("the built-in server got host %v", w.coord.opts.Host)
				}
			} else if last := w.loaded[len(w.loaded)-1]; !slices.Equal(last, want[:2]) {
				t.Errorf("reloaded with %q", last)
			}
			if !slices.Equal(config, want) || !slices.Equal(w.coord.mobile.Config, want) {
				t.Errorf("configuration %q, MobileDev %q", config, w.coord.mobile.Config)
			}
			if !options.Dev || options.NoiseLevel != cm.NoiseLevelLoudAndProud || !slices.Equal(options.Args, []string{"x"}) || !slices.Equal(options.Features, []string{"f"}) {
				t.Errorf("options %+v", options)
			}
			if *w.coord.opts.Target != "aarch64-apple-ios" || !slices.Equal(w.coord.opts.Args, []string{"x", "--lib"}) || !w.coord.opts.ExitOnPanic {
				t.Errorf("setup options %+v", w.coord.opts)
			}
			if w.workdir != w.root || w.inits != 1 || w.tools.ran("list runtimes") != 1 {
				t.Error("directory, project check or runtime check left out")
			}
			pbx, err := os.ReadFile(filepath.Join(w.root, "gen", "apple", "Demo.xcodeproj", "project.pbxproj"))
			if err != nil || !bytes.Contains(pbx, []byte("TEAM123456")) {
				t.Errorf("APPLE_DEVELOPMENT_TEAM is not in the project, error %v", err)
			}
			w.released(t)
		})
	}
}

func TestDeviceTripleAndProfiles(t *testing.T) {
	for _, release := range []bool{false, true} {
		want := cm.ProfileDebug
		if release {
			want = cm.ProfileRelease
		}
		w := newWorld(t)
		if err := DevCommand(context.Background(), DevOptions{ReleaseMode: release}, cm.NoiseLevelPolite, w.dev); err != nil {
			t.Fatal(err)
		}
		if *w.coord.opts.Target != "aarch64-apple-ios-sim" && *w.coord.opts.Target != "x86_64-apple-ios" {
			t.Errorf("simulator with triple %s", *w.coord.opts.Target)
		}
		if w.coord.mobile.Debug == release || w.tools.ran("simctl launch SIM-1") != 1 || w.tools.ran("log stream") != 1 {
			t.Error("dev did not start the app in the right mode")
		}
		if err := RunCommand(context.Background(), RunOptions{Release: release}, cm.NoiseLevelPolite, w.run); err != nil {
			t.Fatal(err)
		}
		if w.setupOpts.Debug == release || w.tools.ran("simctl launch SIM-1") != 2 {
			t.Error("run did not start the app in the right mode")
		}
		if !slices.Equal(w.ops.profiles, []cm.Profile{want, want, want, want}) {
			t.Errorf("profiles %v", w.ops.profiles)
		}
		w.released(t)
	}
}

func TestDevProjectErrors(t *testing.T) {
	path := func(w *world) string {
		return filepath.Join(w.root, "gen", "apple", "Demo.xcodeproj", "project.pbxproj")
	}
	w := newWorld(t)
	if err := os.Remove(path(w)); err != nil {
		t.Fatal(err)
	}
	if err := DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev); !errors.Is(err, os.ErrNotExist) || w.coord.kills != 1 || w.coord.opts.Target != nil {
		t.Errorf("missing project file: %v, %d kills", err, w.coord.kills)
	}
	w = newWorld(t)
	if err := os.Chmod(path(w), 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path(w), 0o644) })
	if f, err := os.OpenFile(path(w), os.O_WRONLY, 0); err == nil {
		f.Close()
		t.Skip("this user can write a read-only file")
	}
	if err := DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev); err == nil || !strings.Contains(err.Error(), "failed to save pbxproj file") {
		t.Errorf("project file that cannot be saved: %v", err)
	}
}

func TestDevResourcesAndPlist(t *testing.T) {
	w := newWorld(t)
	source := filepath.Join(w.root, "data.txt")
	extra := filepath.Join(w.root, "extra.plist")
	for name, data := range map[string]string{source: "hello", extra: `<plist version="1.0"><dict><key>Extra</key><string>yes</string></dict></plist>`} {
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w.dev.Resources = func(DevTauriConfig) ([]ResourceEntry, error) {
		return []ResourceEntry{{SourcePath: source, TargetRel: "sub/data.txt"}}, nil
	}
	load := w.dev.LoadTauriConfig
	w.dev.LoadTauriConfig = func(c []string, dir string) (DevTauriConfig, error) {
		cfg, err := load(c, dir)
		cfg.InfoPlistPath, cfg.FileAssociationsPlist = &extra, map[string]any{"CFBundleDocumentTypes": []any{"sample"}}
		return cfg, err
	}
	if err := DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev); err != nil {
		t.Fatal(err)
	}
	apple := filepath.Join(w.root, "gen", "apple")
	if data, err := os.ReadFile(filepath.Join(apple, app.DefaultAssetDir, "sub", "data.txt")); err != nil || string(data) != "hello" {
		t.Errorf("resource %q, %v", data, err)
	}
	plist, err := os.ReadFile(filepath.Join(apple, "Demo_iOS", "Info.plist"))
	for _, want := range []string{"CFBundleName", "Extra", "CFBundleDocumentTypes"} {
		if err != nil || !bytes.Contains(plist, []byte(want)) {
			t.Errorf("%s is not in Info.plist, %v", want, err)
		}
	}
}

func TestBeforeDevProcessIsKilledOnErrors(t *testing.T) {
	// The error of a launch: before MobileDev gets it, since a watcher may go on.
	w := newWorld(t)
	w.ops.build = func(u.Runner, *cmapplecfg.Config) error { return errors.New("no space: PRIVATE_MARKER") }
	err := DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev)
	if err == nil || !strings.Contains(err.Error(), "failed to run iOS app: ") || strings.Contains(err.Error(), "PRIVATE_MARKER") {
		t.Errorf("error %v", err)
	}
	if w.coord.killsInside != 1 || w.coord.kills != 2 || w.opened != 0 {
		t.Errorf("%d kills in MobileDev, %d in all, Xcode opened %d times", w.coord.killsInside, w.coord.kills, w.opened)
	}
	w.released(t)

	// An error after Setup and before MobileDev.
	w = newWorld(t)
	w.dev.NewInterface = func(DevTauriConfig, string, string) (DevInterface, error) {
		return fakeDevInterface{err: errors.New("no directory")}, nil
	}
	if err = DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev); err == nil || w.coord.kills != 1 {
		t.Errorf("error %v, %d kills", err, w.coord.kills)
	}

	// Without an error the app goes on loading from the dev server.
	w = newWorld(t)
	if err = DevCommand(context.Background(), DevOptions{NoWatch: true}, cm.NoiseLevelPolite, w.dev); err != nil || w.coord.kills != 0 || !w.coord.mobile.NoWatch {
		t.Errorf("error %v, %d kills", err, w.coord.kills)
	}
	w.released(t)
}

func TestLockIsShared(t *testing.T) {
	w := newWorld(t)
	w.coord.watch = func(_ context.Context, start func() (mobile.DevProcess, error)) error {
		if _, err := start(); err != nil {
			return err
		}
		for _, dir := range []string{filepath.Join(w.root, "out"), filepath.Dir(mobile.OptionsServerFile(mobile.TargetIos, w.root))} {
			if l, err := lockDir(dir); err == nil {
				_ = unlockBuild(l)
				t.Errorf("dev holds no lock in %s", dir)
			}
		}
		if err := RunCommand(context.Background(), RunOptions{NoWatch: true}, cm.NoiseLevelPolite, w.run); err == nil {
			t.Error("run started next to dev")
		}
		return nil
	}
	if err := DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev); err != nil {
		t.Fatal(err)
	}
	w.released(t)
}

// Each place where a command waits for somebody else, reached and cancelled.
func TestCancelWhereverItWaits(t *testing.T) {
	dev := func(o DevOptions) func(context.Context, *world) error {
		return func(ctx context.Context, w *world) error {
			return DevCommand(ctx, o, cm.NoiseLevelPolite, w.dev)
		}
	}
	run := func(o RunOptions) func(context.Context, *world) error {
		return func(ctx context.Context, w *world) error {
			return RunCommand(ctx, o, cm.NoiseLevelPolite, w.run)
		}
	}
	tool := func(line string) func(*world, func()) func() {
		return func(w *world, reached func()) func() {
			w.tools.block, w.tools.blocked = line, sync.OnceFunc(reached)
			return nil
		}
	}
	// A prompt reads from a terminal and cannot be interrupted. The returned
	// function is the key that the user presses in the end.
	prompt := func(w *world, reached func()) func() {
		w.tools.simulators = simulatorsList
		in, out := io.Pipe()
		p := u.NewPrompter(in, writerFunc(func(b []byte) (int, error) { reached(); return len(b), nil }))
		w.dev.Prompter, w.run.Prompter = p, p
		return func() { out.Close() }
	}
	confirm := func(w *world, reached func()) func() {
		w.tools.simulators = `{"devices":{}}`
		answer := make(chan bool)
		c := func(string, bool) bool { reached(); return <-answer }
		w.dev.Confirm, w.run.Confirm = c, c
		return func() { close(answer) }
	}
	inBuild := func(w *world, reached func()) func() {
		w.ops.build = func(r u.Runner, _ *cmapplecfg.Config) error {
			if !w.served() {
				t.Error("no options for the build")
			}
			_, err := r.Run(u.Cmd(u.AddEnv(nil), "xcodebuild", "build"))
			return err
		}
		return tool("xcodebuild build")(w, reached)
	}
	untilCancelled := func(w *world, reached func()) func() {
		w.coord.watch = func(ctx context.Context, start func() (mobile.DevProcess, error)) error {
			_, err := start()
			reached()
			<-ctx.Done()
			return err // a watcher that does not know about the cancellation
		}
		w.run.Watch = func(ctx context.Context, cfg *DevTauriConfig, _ WatcherOptions, start func(*DevTauriConfig) (mobile.DevProcess, error), _ Dirs) error {
			_, err := start(cfg)
			reached()
			<-ctx.Done()
			return err
		}
		return nil
	}
	xcode := func(w *world, reached func()) func() {
		open := func(string, *cm.Env) error { w.opened++; reached(); return errors.New("Xcode does not start") }
		w.dev.OpenXcode = open
		w.run.OpenXcode = func(d string, e *cm.Env) error { _ = open(d, e); return nil }
		return nil
	}
	beforeConfig := []string{"phone list", "simulator list", "prompt", "install question", "runtime check"}
	for _, tc := range []struct {
		name    string
		prepare func(*world, func()) func()
		command func(context.Context, *world) error
		opened  int
	}{
		{"dev phone list", tool("devicectl list"), dev(DevOptions{}), 0},
		{"dev simulator list", tool("simctl list"), dev(DevOptions{}), 0},
		{"dev prompt", prompt, dev(DevOptions{}), 0},
		{"dev install question", confirm, dev(DevOptions{}), 0},
		{"dev runtime check", tool("list runtimes"), dev(DevOptions{}), 0},
		{"dev address question", func(w *world, reached func()) func() {
			answer := make(chan int)
			w.dev.LocalIP.SelectIP = func(string, []net.IP) (int, error) { reached(); return <-answer, nil }
			return func() { close(answer) }
		}, dev(DevOptions{ForceIPPrompt: true, Host: mobile.DevHost{HasOuter: true}}), 0},
		{"dev server setup", func(w *world, reached func()) func() {
			w.coord.setup = func(ctx context.Context, _ *RootDevOptions) error { reached(); <-ctx.Done(); return nil }
			return nil
		}, dev(DevOptions{}), 0},
		{"dev build", inBuild, dev(DevOptions{}), 0},
		{"dev launch", tool("simctl launch"), dev(DevOptions{}), 0},
		{"dev log", tool("log stream"), dev(DevOptions{}), 0},
		{"dev watch", untilCancelled, dev(DevOptions{}), 0},
		{"dev open", xcode, dev(DevOptions{Open: true}), 1},
		{"dev SDK missing", func(w *world, reached func()) func() {
			w.ops.build = func(u.Runner, *cmapplecfg.Config) error {
				return &cmapple.SdkError{Kind: cmapple.SdkErrNotInstalled, Version: "18.0"}
			}
			return xcode(w, reached)
		}, dev(DevOptions{}), 1},
		{"dev no device", func(w *world, reached func()) func() {
			w.tools.simulators = `{"devices":{}}`
			return xcode(w, reached)
		}, dev(DevOptions{}), 1},
		{"run prompt", prompt, run(RunOptions{}), 0},
		{"run install question", confirm, run(RunOptions{}), 0},
		{"run configuration build", func(w *world, reached func()) func() {
			w.run.BeforeBuild = BuildHook{Script: "sample-hook", Cwd: w.root, PlatformVersion: "1"}
			return tool("sample-hook")(w, reached)
		}, run(RunOptions{}), 0},
		{"run build", inBuild, run(RunOptions{NoWatch: true}), 0},
		{"run log", tool("log stream"), run(RunOptions{NoWatch: true}), 0},
		{"run watch", untilCancelled, run(RunOptions{}), 0},
		{"run open", xcode, run(RunOptions{Open: true}), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			before := runtime.NumGoroutine()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			reached := make(chan struct{})
			release := tc.prepare(w, sync.OnceFunc(func() { close(reached) }))
			done := make(chan error, 1)
			go func() { done <- tc.command(ctx, w) }()
			select {
			case <-reached:
			case err := <-done:
				t.Fatalf("returned before it waited: %v", err)
			case <-time.After(10 * time.Second):
				t.Fatal("does not come to this place")
			}
			cancel()
			if err := finished(t, done); !errors.Is(err, context.Canceled) {
				t.Errorf("returned %v", err)
			}
			if w.opened != tc.opened {
				t.Errorf("Xcode opened %d times", w.opened)
			}
			if strings.HasPrefix(tc.name, "dev") && slices.Contains(beforeConfig, tc.name[4:]) && len(w.loaded) != 0 {
				t.Error("went on after the cancellation")
			}
			if strings.HasPrefix(tc.name, "dev") && w.coord.kills == 0 {
				t.Error("beforeDevCommand goes on")
			}
			w.released(t)
			if release != nil {
				release()
			}
			sameGoroutines(t, before)
		})
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// A build that does not notice the cancellation must not keep the server alive.
func TestOptionsEndBeforeASlowBuild(t *testing.T) {
	for _, command := range []string{"dev", "run"} {
		w := newWorld(t)
		ctx, cancel := context.WithCancel(context.Background())
		w.ops.build = func(u.Runner, *cmapplecfg.Config) error {
			cancel()
			for deadline := time.Now().Add(5 * time.Second); w.served(); time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Errorf("%s: still served", command)
					break
				}
			}
			return nil
		}
		var err error
		if command == "dev" {
			err = DevCommand(ctx, DevOptions{}, cm.NoiseLevelPolite, w.dev)
		} else {
			err = RunCommand(ctx, RunOptions{NoWatch: true}, cm.NoiseLevelPolite, w.run)
		}
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v", command, err)
		}
	}
}

// A secret name is left out, it does not stop the command.
func TestDevVariablesWithSecretNames(t *testing.T) {
	policy := newSigningPolicy(BuildDeps{})
	policy.observe("KEYCHAIN_PASSWORD", "PRIVATE_MARKER")
	env, err := policy.publishedEnv(map[string]string{
		"KEYCHAIN_PASSWORD": "PRIVATE_MARKER", "TAURI_SIGNING_PRIVATE_KEY": "PRIVATE_MARKER", "TAURI_DEV_HOST": "192.0.2.1",
	})
	if err != nil || !slices.Contains(env, "TAURI_DEV_HOST=192.0.2.1") || strings.Contains(strings.Join(env, "\n"), "PRIVATE_MARKER") {
		t.Errorf("%v %v", env, err)
	}
	if _, err := policy.publishedEnv(map[string]string{"TAURI_NOTE": "PRIVATE_MARKER"}); err == nil {
		t.Error("private value published")
	}
}

func TestErrorsOfPartsAreCleaned(t *testing.T) {
	w := newWorld(t)
	leak := errors.New("cannot use PRIVATE_MARKER")
	w.coord.setup = func(context.Context, *RootDevOptions) error { return leak }
	w.run.SetupBuild = func(*RootBuildOptions, TauriConfig, BuildDirs) error { return leak }
	load := w.run.LoadTauriConfig
	for name, err := range map[string]error{
		"dev":   DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev),
		"build": RunCommand(context.Background(), RunOptions{}, cm.NoiseLevelPolite, w.run),
		"run": func() error {
			w := newWorld(t)
			w.run.LoadTauriConfig = func(c []string, d string) (DevTauriConfig, error) { cfg, _ := load(c, d); return cfg, leak }
			return RunCommand(context.Background(), RunOptions{}, cm.NoiseLevelPolite, w.run)
		}(),
	} {
		if err == nil || !strings.Contains(err.Error(), "cannot use") || strings.Contains(err.Error(), "PRIVATE_MARKER") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := newWorld(t)
	for name, err := range map[string]error{
		"dev": DevCommand(ctx, DevOptions{Open: true}, cm.NoiseLevelPolite, w.dev),
		"run": RunCommand(ctx, RunOptions{NoWatch: true}, cm.NoiseLevelPolite, w.run),
	} {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(w.tools.calls) != 0 || w.opened != 0 {
		t.Error("something was started")
	}
}

// A runner with live children: each generation ends before the next begins.
func TestWatchReplacesTheApp(t *testing.T) {
	for _, command := range []string{"dev", "run"} {
		t.Run(command, func(t *testing.T) {
			w := newWorld(t)
			never := make(chan struct{})
			rec := &u.Recorder{Respond: func(i u.Invocation) u.Response {
				if strings.Contains(strings.Join(i.Command.Args, " "), "log stream") {
					return u.Response{Until: never}
				}
				out, err := w.tools.Run(i.Command)
				return u.Response{Output: out, StartErr: err}
			}}
			w.dev.Runner, w.run.Runner = rec, rec
			watch := func(start func() (mobile.DevProcess, error)) error {
				first, err := start()
				if err != nil {
					return err
				}
				second, err := start()
				if err != nil {
					return err
				}
				if !first.ManuallyKilledProcess() || second.ManuallyKilledProcess() {
					t.Error("the first app has to be gone and the second one to run")
				}
				if code, err := first.Wait(); code == 0 || err != nil {
					t.Errorf("first app: %d, %v", code, err)
				}
				return nil
			}
			var err error
			if command == "dev" {
				w.coord.watch = func(_ context.Context, start func() (mobile.DevProcess, error)) error { return watch(start) }
				err = DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev)
			} else {
				w.run.Watch = func(_ context.Context, cfg *DevTauriConfig, o WatcherOptions, start func(*DevTauriConfig) (mobile.DevProcess, error), _ Dirs) error {
					if !slices.Equal(o.Config, []string{`{"a":1}`}) || !slices.Equal(o.AdditionalWatchFolders, []string{"more"}) {
						t.Errorf("watch options %+v", o)
					}
					return watch(func() (mobile.DevProcess, error) { return start(cfg) })
				}
				err = RunCommand(context.Background(), RunOptions{Config: []string{`{"a":1}`}, AdditionalWatchFolders: []string{"more"}}, cm.NoiseLevelPolite, w.run)
			}
			if err != nil {
				t.Fatal(err)
			}
			kills := 0
			for _, e := range rec.Events() {
				if e.Operation == "kill" {
					kills++
				}
			}
			if kills != 2 {
				t.Errorf("%d of 2 log readers killed", kills)
			}
			w.released(t)
		})
	}
}

// run.rs keeps the result of the build while the app is built for the device.
func TestRunKeepsTheBuildOpen(t *testing.T) {
	w := newWorld(t)
	if err := os.WriteFile(filepath.Join(w.root, "gen", "apple", "ExportOptions.plist"), []byte(`<plist version="1.0"><dict><key>method</key><string>debugging</string></dict></plist>`), 0o600); err != nil {
		t.Fatal(err)
	}
	built := 0
	w.ops.build = func(r u.Runner, cfg *cmapplecfg.Config) error {
		built++
		o, err := mobile.FetchOptions(mobile.TargetIos, w.root)
		if err != nil || o.Dev || o.TargetDevice == nil || o.TargetDevice.ID != "SIM-1" || !slices.Equal(o.Args, []string{"x"}) {
			t.Errorf("options %+v, %v", o, err)
		}
		env, _ := w.run.LoadEnv()
		if err := cmapple.DefaultTarget().Export(r, cfg, env, cm.NoiseLevelPolite, cmapple.NewExportConfig()); err != nil {
			t.Error(err)
		}
		export := w.tools.calls[len(w.tools.calls)-1].Argv()
		if i := slices.Index(export, "-exportOptionsPlist"); i < 0 || !fileExists(export[i+1]) || filepath.Dir(export[i+1]) != w.root {
			t.Errorf("export options in %q", export)
		}
		_, err = r.Run(u.Cmd(u.AddEnv(nil), "xcodebuild", "sample"))
		return err
	}
	if err := RunCommand(context.Background(), RunOptions{Args: []string{"x"}, NoWatch: true}, cm.NoiseLevelPolite, w.run); err != nil {
		t.Fatal(err)
	}
	if built != 1 || w.tools.ran("xcodebuild sample") != 1 || w.tools.ran("xcodebuild") != 2 || w.inits != 1 {
		t.Errorf("%d device builds, %d xcodebuild calls", built, w.tools.ran("xcodebuild"))
	}
	if c := w.tools.calls[slices.IndexFunc(w.tools.calls, func(c u.Command) bool { return slices.Contains(c.Args, "sample") })]; c.Env["TAURI_IOS_APP_NAME"] != "Demo" || c.Env["TAURI_IOS_PROJECT_PATH"] == "" {
		t.Error("the tools do not get the project variables")
	}
	w.released(t)
}

func TestPhysicalDeviceWarning(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(old)
	for _, host := range []bool{false, true} {
		log.Reset()
		w := newWorld(t)
		ctx, cancel := context.WithCancel(context.Background())
		w.dev.OpenXcode = func(string, *cm.Env) error { cancel(); return nil }
		_ = DevCommand(ctx, DevOptions{Open: true, Host: mobile.DevHost{HasOuter: host}}, cm.NoiseLevelPolite, w.dev)
		if strings.Contains(log.String(), "you need the `--host` option") == host {
			t.Errorf("host %v: %s", host, log.String())
		}
	}
}

func TestSetupConfigMustBeJSON(t *testing.T) {
	w := newWorld(t)
	w.coord.setup = func(_ context.Context, o *RootDevOptions) error { o.Config = append(o.Config, "file.json"); return nil }
	if err := DevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, w.dev); err == nil || !strings.Contains(err.Error(), "not JSON") {
		t.Error(err)
	}
	if json.Valid([]byte("file.json")) {
		t.Fatal("bad sample")
	}
}

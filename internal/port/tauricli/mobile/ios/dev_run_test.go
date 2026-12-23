// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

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
	"strings"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	appletarget "github.com/choism4/gouri/internal/port/cargomobile2/apple"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	cmapp "github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

func testLookupTarget(arch string) (device.TargetInfo, bool) {
	switch arch {
	case "arm64", "aarch64":
		return device.TargetInfo{Key: "aarch64", Triple: "aarch64-apple-ios", Arch: "arm64", SDK: "iphoneos"}, true
	case "arm64-sim":
		return device.TargetInfo{Key: "aarch64-sim", Triple: "aarch64-apple-ios-sim", Arch: "arm64-sim", SDK: "iphonesimulator"}, true
	case "x86_64":
		return device.TargetInfo{Key: "x86_64", Triple: "x86_64-apple-ios", Arch: "x86_64", SDK: "iphonesimulator"}, true
	default:
		return device.TargetInfo{}, false
	}
}

func testAppleConfig(t *testing.T, root string) *cmapplecfg.Config {
	t.Helper()
	appCfg, err := cmapp.FromRaw(root, cmapp.Raw{
		Name:       "testapp",
		Identifier: "com.example.testapp",
	})
	if err != nil {
		t.Fatal(err)
	}
	team := "TESTTEAM01"
	cfg, err := cmapplecfg.FromRaw(appCfg, &cmapplecfg.Raw{DevelopmentTeam: &team})
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

type fakeAppSettings struct{}

func (fakeAppSettings) AppName() (string, bool) { return "testapp", true }
func (fakeAppSettings) LibName() (string, bool) { return "testapp", true }
func (fakeAppSettings) OutDir(bool, string, string) (string, error) {
	return "", nil
}

type recordingRunner struct {
	cmds []cmutil.Command
	fn   func(cmutil.Command) (cmutil.CommandOutput, error)
}

func (r *recordingRunner) Run(cmd cmutil.Command) (cmutil.CommandOutput, error) {
	r.cmds = append(r.cmds, cmd)
	if r.fn != nil {
		return r.fn(cmd)
	}
	return cmutil.CommandOutput{}, nil
}

func (r *recordingRunner) hasProgram(prog string, containsArgs ...string) bool {
	for _, c := range r.cmds {
		if c.Program != prog {
			continue
		}
		joined := strings.Join(c.Args, " ")
		ok := true
		for _, want := range containsArgs {
			if !strings.Contains(joined, want) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func TestC5OracleSublimeFuzzy(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "c5_oracle", "recordings.json"))
	if err != nil {
		t.Fatalf("missing recordings.json: %v", err)
	}
	var doc struct {
		FuzzyCases []struct {
			Query   string `json:"query"`
			Target  string `json:"target"`
			Matched bool   `json:"matched"`
			Score   int    `json:"score"`
		} `json:"fuzzy_cases"`
		TieCases []struct {
			Query     string   `json:"query"`
			Targets   []string `json:"targets"`
			BestIdx   int      `json:"best_idx"`
			BestName  string   `json:"best_name"`
			BestScore int      `json:"best_score"`
			Accepted  bool     `json:"accepted"`
		} `json:"tie_cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.FuzzyCases) < 500 {
		t.Fatalf("unexpected fuzzy case count: %d", len(doc.FuzzyCases))
	}
	for _, tc := range doc.FuzzyCases {
		score, ok := BestMatchScore(tc.Query, tc.Target)
		if ok != tc.Matched || score != tc.Score {
			t.Errorf("BestMatchScore(%q, %q) = (%d, %v), want (%d, %v)", tc.Query, tc.Target, score, ok, tc.Score, tc.Matched)
		}
	}
	for _, tc := range doc.TieCases {
		name, ok := selectDeviceByTarget(tc.Targets, func(s string) string { return s }, tc.Query)
		if ok != tc.Accepted || (ok && name != tc.BestName) {
			t.Errorf("selectDeviceByTarget(%q) = (%q, %v), want (%q, %v)", tc.Query, name, ok, tc.BestName, tc.Accepted)
		}
	}
}

func TestDeviceSelectionScenarios(t *testing.T) {
	env, err := cm.NewEnvForOS(func(k string) (string, bool) {
		switch k {
		case "HOME":
			return "/home/test", true
		case "PATH":
			return "/usr/bin:/bin", true
		}
		return "", false
	}, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	oneSimJSON := []byte(`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-18-0":[{"name":"iPhone 16","udid":"SIM-1"}]}}`)
	twoSimsJSON := []byte(`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-18-0":[{"name":"iPhone 15","udid":"SIM-15"},{"name":"iPhone 16 Pro","udid":"SIM-16"}]}}`)
	emptySimsJSON := []byte(`{"devices":{}}`)
	oneDevJSON := []byte(`{"result":{"devices":[{"identifier":"DEV-1","connectionProperties":{"tunnelState":"connected","pairingState":"paired"},"deviceProperties":{"name":"Alice iPhone"},"hardwareProperties":{"udid":"UDID-1","cpuType":{"name":"arm64"},"productType":"iPhone 15 Pro","platform":"iOS"}}]}}`)
	twoDevsJSON := []byte(`{"result":{"devices":[{"identifier":"DEV-1","connectionProperties":{"tunnelState":"connected","pairingState":"paired"},"deviceProperties":{"name":"Alpha Phone"},"hardwareProperties":{"udid":"UDID-1","cpuType":{"name":"arm64"},"productType":"iPhone 14","platform":"iOS"}},{"identifier":"DEV-2","connectionProperties":{"tunnelState":"connected","pairingState":"paired"},"deviceProperties":{"name":"Beta Phone"},"hardwareProperties":{"udid":"UDID-2","cpuType":{"name":"arm64"},"productType":"iPhone 15","platform":"iOS"}}]}}`)
	emptyDevsJSON := []byte(`{"result":{"devices":[]}}`)

	makeRunner := func(devJSON []byte, simJSON []byte) *recordingRunner {
		return &recordingRunner{fn: func(cmd cmutil.Command) (cmutil.CommandOutput, error) {
			if cmd.Program == "xcrun" && len(cmd.Args) >= 2 && cmd.Args[0] == "devicectl" {
				for i, a := range cmd.Args {
					if a == "--json-output" && i+1 < len(cmd.Args) {
						if err := os.WriteFile(cmd.Args[i+1], devJSON, 0o600); err != nil {
							return cmutil.CommandOutput{}, err
						}
					}
				}
				return cmutil.CommandOutput{}, nil
			}
			if cmd.Program == "xcrun" && len(cmd.Args) >= 2 && cmd.Args[0] == "simctl" && cmd.Args[1] == "list" {
				return cmutil.CommandOutput{Stdout: simJSON}, nil
			}
			return cmutil.CommandOutput{}, nil
		}}
	}

	// 1. One connected device -> no prompt, exact message printed.
	var out bytes.Buffer
	r := makeRunner(oneDevJSON, emptySimsJSON)
	dev, err := ConnectedDevicePrompt(r, "darwin", env, nil, testLookupTarget, nil, &out)
	if err != nil || dev.ID() != "UDID-1" {
		t.Fatalf("one device failed: dev=%+v err=%v", dev, err)
	}
	wantLine := `Detected connected device: Alice iPhone (iPhone 15 Pro) with target "aarch64-apple-ios"`
	if !strings.Contains(out.String(), wantLine) {
		t.Fatalf("stdout=%q, want containing %q", out.String(), wantLine)
	}

	// 2. Multiple connected devices, prompt selects second device (0-indexed).
	var promptOut bytes.Buffer
	r = makeRunner(twoDevsJSON, emptySimsJSON)
	dev, err = ConnectedDevicePrompt(r, "darwin", env, cmutil.NewPrompter(strings.NewReader("1\n"), &promptOut), testLookupTarget, nil, &bytes.Buffer{})
	if err != nil || dev.Name() != "Beta Phone" {
		t.Fatalf("prompt device failed: dev=%+v err=%v", dev, err)
	}
	if !strings.Contains(promptOut.String(), "Detected iOS devices") {
		t.Fatalf("expected 'Detected iOS devices' prompt header, got %q", promptOut.String())
	}

	// 3. No connected devices -> falls back to simulator and starts it detached.
	r = makeRunner(emptyDevsJSON, oneSimJSON)
	dev, err = DevicePrompt(r, "darwin", env, "arm64", nil, nil, testLookupTarget, nil, &bytes.Buffer{})
	if err != nil || dev.Kind() != device.DeviceKindSimulator || dev.ID() != "SIM-1" {
		t.Fatalf("simulator fallback failed: dev=%+v err=%v", dev, err)
	}
	if !r.hasProgram("open", "-a Simulator", "-CurrentDeviceUDID SIM-1") {
		t.Fatalf("expected Simulator.app launch command in %+v", r.cmds)
	}

	// 4. Multiple simulators with target fuzzy match.
	target := "16 pro"
	r = makeRunner(emptyDevsJSON, twoSimsJSON)
	sim, err := SimulatorPrompt(r, env, nil, nil, &target)
	if err != nil || sim.UDID != "SIM-16" {
		t.Fatalf("fuzzy simulator match failed: sim=%+v err=%v", sim, err)
	}

	// 5. Multiple simulators without match -> exact error text.
	badTarget := "nonexistent_zzz"
	if _, err := SimulatorPrompt(r, env, nil, nil, &badTarget); err == nil || !strings.Contains(err.Error(), "Could not find an iOS Simulator matching nonexistent_zzz") {
		t.Fatalf("unexpected non-match error: %v", err)
	}

	// 6. Zero simulators, confirm=false -> exact error.
	r = makeRunner(emptyDevsJSON, emptySimsJSON)
	if _, err := SimulatorPrompt(r, env, nil, func(msg string, def bool) bool {
		if msg != "Would you like to install the latest iOS runtime?" || def {
			t.Errorf("unexpected confirm prompt: %q default=%v", msg, def)
		}
		return false
	}, nil); err == nil || err.Error() != "No available iOS Simulator detected" {
		t.Fatalf("expected 'No available iOS Simulator detected', got %v", err)
	}

	// 7. Zero simulators, confirm=true -> downloads platform and retries.
	simCalls := 0
	r = &recordingRunner{fn: func(cmd cmutil.Command) (cmutil.CommandOutput, error) {
		if cmd.Program == "xcrun" && len(cmd.Args) >= 2 && cmd.Args[0] == "simctl" && cmd.Args[1] == "list" {
			simCalls++
			if simCalls == 1 {
				return cmutil.CommandOutput{Stdout: emptySimsJSON}, nil
			}
			return cmutil.CommandOutput{Stdout: oneSimJSON}, nil
		}
		return cmutil.CommandOutput{}, nil
	}}
	sim, err = SimulatorPrompt(r, env, nil, func(string, bool) bool { return true }, nil)
	if err != nil || sim.UDID != "SIM-1" || !r.hasProgram("xcodebuild", "-downloadPlatform iOS") {
		t.Fatalf("runtime install retry failed: sim=%+v err=%v cmds=%+v", sim, err, r.cmds)
	}

	// 8. DetectTargetOK + OpenAndWait.
	r = makeRunner(oneDevJSON, emptySimsJSON)
	ti, ok := DetectTargetOK(r, "darwin", env, "arm64", nil, nil, testLookupTarget, &bytes.Buffer{})
	if !ok || ti.Triple != "aarch64-apple-ios" {
		t.Fatalf("DetectTargetOK = (%+v, %v)", ti, ok)
	}
	waited := false
	cfg := testAppleConfig(t, t.TempDir())
	if err := OpenAndWait(r, cfg, env, "/Applications/Xcode.app/Contents/Developer", func() error {
		waited = true
		return nil
	}); err != nil || !waited || !r.hasProgram("open", "-a /Applications/Xcode.app") {
		t.Fatalf("OpenAndWait failed: waited=%v err=%v cmds=%+v", waited, err, r.cmds)
	}
}

func TestParseDevAndRunArgs(t *testing.T) {
	env := map[string]string{
		"TAURI_CLI_PORT":                  "1444",
		"TAURI_CLI_NO_DEV_SERVER_WAIT":    "1",
		"TAURI_DEV_ROOT_CERTIFICATE_PATH": "/tmp/root.pem",
	}
	opts, err := ParseDevArgs([]string{
		"--open",
		"--host", "192.168.1.42",
		"--force-ip-prompt",
		"--exit-on-panic",
		"--release",
		"-f", "feat1,feat2",
		"--config", "override.json",
		"My iPhone",
		"--", "--extra-flag", "val",
	}, func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if !opts.Open || !opts.ForceIPPrompt || !opts.ExitOnPanic || !opts.ReleaseMode || !opts.NoDevServerWait {
		t.Fatalf("unexpected flags: %+v", opts)
	}
	if opts.Port == nil || *opts.Port != 1444 {
		t.Fatalf("unexpected port: %v", opts.Port)
	}
	if opts.RootCertificatePath == nil || *opts.RootCertificatePath != "/tmp/root.pem" {
		t.Fatalf("unexpected root cert: %v", opts.RootCertificatePath)
	}
	if !opts.Host.HasOuter || opts.Host.IP.String() != "192.168.1.42" {
		t.Fatalf("unexpected host: %+v", opts.Host)
	}
	if opts.Device == nil || *opts.Device != "My iPhone" {
		t.Fatalf("unexpected device: %v", opts.Device)
	}
	if !reflect.DeepEqual(opts.Features, []string{"feat1", "feat2"}) || !reflect.DeepEqual(opts.Args, []string{"--extra-flag", "val"}) {
		t.Fatalf("unexpected features/args: %+v %+v", opts.Features, opts.Args)
	}
	root := opts.ToRootDevOptions()
	if root.Host.String() != "192.168.1.42" || !root.ReleaseMode || !root.ExitOnPanic {
		t.Fatalf("ToRootDevOptions mismatch: %+v", root)
	}

	// Empty --host sets HasOuter=true, IP=nil (prompt public network IP).
	hostEmpty, err := ParseDevArgs([]string{"--host", "--open"}, nil)
	if err != nil || !hostEmpty.Host.HasOuter || hostEmpty.Host.IP != nil || !hostEmpty.Open {
		t.Fatalf("empty --host parse failed: %+v err=%v", hostEmpty, err)
	}

	runOpts, err := ParseRunArgs([]string{"-r", "-f", "a,b", "--no-watch", "--open", "--ignore-version-mismatches", "Sim", "--", "--x"})
	if err != nil || !runOpts.Release || !runOpts.NoWatch || !runOpts.Open || !runOpts.IgnoreVersionMismatches || *runOpts.Device != "Sim" || !reflect.DeepEqual(runOpts.Args, []string{"--x"}) {
		t.Fatalf("ParseRunArgs mismatch: %+v err=%v", runOpts, err)
	}
}

func TestShouldUseNetworkAddressAndRestartRules(t *testing.T) {
	phys := device.NewDevice("ID", "Phone", "iPhone", device.TargetInfo{}, device.DeviceKindDeviceCtlDevice)
	sim := device.NewDevice("ID", "Sim", "", device.TargetInfo{}, device.DeviceKindSimulator)
	uZero, _ := url.Parse("http://0.0.0.0:1430")
	uLocal, _ := url.Parse("http://localhost:1430")

	if ShouldUseNetworkAddress(DevOptions{}, &sim, uLocal) {
		t.Fatal("simulator + localhost must not require network IP")
	}
	if !ShouldUseNetworkAddress(DevOptions{}, &phys, uLocal) {
		t.Fatal("physical phone (cable tunnel) must use network IP")
	}
	if !ShouldUseNetworkAddress(DevOptions{Host: mobile.DevHost{HasOuter: true}}, &sim, uLocal) {
		t.Fatal("--host must use network IP")
	}
	if !ShouldUseNetworkAddress(DevOptions{}, &sim, uZero) {
		t.Fatal("0.0.0.0 dev URL must use network IP")
	}

	tauriDir := filepath.Join("app", "src-tauri")
	for _, wantTrue := range []string{
		filepath.Join("app", "main.go"),
		filepath.Join("app", "go.mod"),
		filepath.Join(tauriDir, "tauri.conf.json"),
		filepath.Join(tauriDir, "tauri.ios.conf.json"),
		filepath.Join(tauriDir, "custom.conf.json"),
		filepath.Join(tauriDir, "Info.plist"),
		filepath.Join(tauriDir, "Info.ios.plist"),
		filepath.Join("extra", "watch", "data.bin"),
	} {
		if !ShouldRestartForChange(wantTrue, tauriDir, []string{filepath.Join(tauriDir, "custom.conf.json")}, []string{filepath.Join("extra", "watch")}) {
			t.Errorf("expected restart for %q", wantTrue)
		}
	}
	for _, wantFalse := range []string{
		filepath.Join(tauriDir, "gen", "apple", "App", "Info.plist"),
		filepath.Join(tauriDir, "gen", "apple", "foo.go"),
		filepath.Join("app", "README.md"),
	} {
		if ShouldRestartForChange(wantFalse, tauriDir, nil, nil) {
			t.Errorf("expected NO restart for %q", wantFalse)
		}
	}
}

type fakeTargetOps struct {
	buildErr error
	calls    []string
}

func (f *fakeTargetOps) Build(_ cmutil.Runner, _ *device.Device, _ *cmapplecfg.Config, _ *cm.Env, _ cm.NoiseLevel, _ cm.Profile, _ bool) error {
	f.calls = append(f.calls, "build")
	return f.buildErr
}
func (f *fakeTargetOps) Archive(_ cmutil.Runner, _ *cmapplecfg.Config, _ *cm.Env, _ cm.NoiseLevel, _ cm.Profile, _ *string, _ bool) error {
	f.calls = append(f.calls, "archive")
	return nil
}
func (f *fakeTargetOps) Export(_ cmutil.Runner, _ *cmapplecfg.Config, _ *cm.Env, _ cm.NoiseLevel, _ bool) error {
	f.calls = append(f.calls, "export")
	return nil
}

type fakeDevInterface struct{ outDir string }

func (fakeDevInterface) AppSettings() mobile.AppSettings { return fakeAppSettings{} }
func (f fakeDevInterface) OutDir(bool, string, string) (string, error) {
	return f.outDir, nil
}

type fakeCoordinator struct {
	setupEnv  map[string]string
	setupArgs []string
	locked    string
	killed    int
}

func (f *fakeCoordinator) Setup(devOpts *RootDevOptions, _ *DevTauriConfig, _ Dirs, scopedEnv map[string]string) error {
	f.setupEnv = scopedEnv
	f.setupArgs = append([]string(nil), devOpts.Args...)
	return nil
}
func (f *fakeCoordinator) KillBeforeDevProcess() { f.killed++ }
func (f *fakeCoordinator) AcquireLock(lockPath, _ string) (io.Closer, error) {
	f.locked = lockPath
	return io.NopCloser(nil), nil
}
func (f *fakeCoordinator) MobileDev(ctx context.Context, cfg *DevTauriConfig, opts MobileOptions, _ Dirs, run func(MobileOptions, *DevTauriConfig) (DevProcess, error)) error {
	_, err := run(opts, cfg)
	return err
}

type fakeOptionsServer struct{ called int }

func (f *fakeOptionsServer) WriteOptions(target mobile.Target, _ string, _ mobile.CliOptions) (io.Closer, error) {
	if target != mobile.TargetIos {
		return nil, errors.New("wrong target")
	}
	f.called++
	return io.NopCloser(nil), nil
}

type fakeNetwork struct {
	called  bool
	overlay string
}

func (f *fakeNetwork) UseNetworkAddressForDevURL(u *url.URL, _ *mobile.DevHost, _ bool, _ string) (*url.URL, string, error) {
	f.called = true
	return u, "192.168.1.42", nil
}
func (f *fakeNetwork) DevURLOverlay(u *url.URL) string {
	f.overlay = `{"build":{"devUrl":"` + u.String() + `"}}`
	return f.overlay
}

type fakeDevSession struct {
	replaces      int
	closedHandles int
	lastErr       error
}

func (s *fakeDevSession) Replace(_ context.Context, launch func() (DevProcess, io.Closer, error)) error {
	s.replaces++
	_, h, err := launch()
	if h != nil {
		_ = h.Close()
		s.closedHandles++
	}
	s.lastErr = err
	return err
}
func (s *fakeDevSession) Close() error { return nil }

type fakeBuilder struct {
	gotOpts BuildOptions
	cfg     *cmapplecfg.Config
	watcher AppWatcher
}

func (f *fakeBuilder) Build(opts BuildOptions, _ cm.NoiseLevel, _ Dirs) (BuiltApplication, error) {
	f.gotOpts = opts
	return BuiltApplication{Config: f.cfg, Watcher: f.watcher}, nil
}

func TestDevCommandOpenWarningAndSdkFallbackAndRunCommand(t *testing.T) {
	tmp := t.TempDir()
	runtimesOK := []byte(`{"runtimes":[{"name":"iOS 18.0"}]}`)
	oneSimJSON := []byte(`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-18-0":[{"name":"iPhone 16","udid":"SIM-1"}]}}`)
	emptyDevsJSON := []byte(`{"result":{"devices":[]}}`)

	makeRunner := func() *recordingRunner {
		return &recordingRunner{fn: func(cmd cmutil.Command) (cmutil.CommandOutput, error) {
			if cmd.Program == "xcrun" && len(cmd.Args) >= 3 && cmd.Args[0] == "simctl" && cmd.Args[2] == "runtimes" {
				return cmutil.CommandOutput{Stdout: runtimesOK}, nil
			}
			if cmd.Program == "xcrun" && len(cmd.Args) >= 2 && cmd.Args[0] == "simctl" && cmd.Args[1] == "list" {
				return cmutil.CommandOutput{Stdout: oneSimJSON}, nil
			}
			if cmd.Program == "xcrun" && len(cmd.Args) >= 2 && cmd.Args[0] == "devicectl" {
				for i, a := range cmd.Args {
					if a == "--json-output" && i+1 < len(cmd.Args) {
						_ = os.WriteFile(cmd.Args[i+1], emptyDevsJSON, 0o600)
					}
				}
			}
			return cmutil.CommandOutput{}, nil
		}}
	}

	var logBuf bytes.Buffer
	oldLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	defer slog.SetDefault(oldLogger)

	certPath := filepath.Join(tmp, "root.pem")
	coord := &fakeCoordinator{}
	optSrv := &fakeOptionsServer{}
	openedXcode := false
	err := DevCommand(context.Background(), DevOptions{
		Open:                true,
		RootCertificatePath: &certPath,
	}, cm.NoiseLevelPolite, DevDeps{
		Runner:       makeRunner(),
		GOOS:         "darwin",
		GOARCH:       "arm64",
		Dirs:         Dirs{Tauri: tmp},
		LookupTarget: testLookupTarget,
		TargetOps:    &fakeTargetOps{},
		LoadEnv: func() (*cm.Env, error) {
			return cm.NewEnvForOS(func(k string) (string, bool) {
				switch k {
				case "HOME":
					return "/home/test", true
				case "PATH":
					return "/usr/bin:/bin", true
				}
				return "", false
			}, "darwin")
		},
		LoadTauriConfig: func([]string, string) (DevTauriConfig, error) {
			return DevTauriConfig{Raw: mobile.TauriConfig{Identifier: "com.example.testapp"}}, nil
		},
		NewInterface: func(DevTauriConfig, string, string) (DevInterface, error) {
			return fakeDevInterface{outDir: tmp}, nil
		},
		OptionsServer: optSrv,
		Coordinator:   coord,
		OpenAndWait: func(*cmapplecfg.Config, *cm.Env) error {
			openedXcode = true
			return nil
		},
		ReadFile:   func(string) ([]byte, error) { return []byte("CERTDATA"), nil },
		FileExists: func(string) bool { return false },
	})
	if err != nil || !openedXcode || optSrv.called != 1 {
		t.Fatalf("DevCommand --open failed: err=%v opened=%v optSrv=%d", err, openedXcode, optSrv.called)
	}
	if coord.setupEnv["TAURI_DEV_ROOT_CERTIFICATE"] != "CERTDATA" {
		t.Fatalf("missing TAURI_DEV_ROOT_CERTIFICATE: %+v", coord.setupEnv)
	}
	if !strings.Contains(logBuf.String(), "To develop on physical phones you need the `--host` option") {
		t.Fatalf("expected PHYSICAL_IPHONE_DEV_WARNING in logs, got %q", logBuf.String())
	}
	if !strings.HasSuffix(coord.locked, "lock.ios") || !reflect.DeepEqual(coord.setupArgs, []string{"--lib"}) {
		t.Fatalf("unexpected lock=%q args=%v", coord.locked, coord.setupArgs)
	}

	// SDK build failure falls back to opening Xcode instead of killing dev server.
	coord2 := &fakeCoordinator{}
	openedXcode = false
	err = DevCommand(context.Background(), DevOptions{Host: mobile.DevHost{HasOuter: true, IP: net.ParseIP("10.0.0.2")}}, cm.NoiseLevelPolite, DevDeps{
		Runner:       makeRunner(),
		GOOS:         "darwin",
		GOARCH:       "arm64",
		Dirs:         Dirs{Tauri: tmp},
		LookupTarget: testLookupTarget,
		TargetOps:    &fakeTargetOps{buildErr: &appletarget.SdkError{Kind: appletarget.SdkErrNotInstalled, Version: "18.0"}},
		LoadEnv: func() (*cm.Env, error) {
			return cm.NewEnvForOS(func(k string) (string, bool) {
				switch k {
				case "HOME":
					return "/home/test", true
				case "PATH":
					return "/usr/bin:/bin", true
				}
				return "", false
			}, "darwin")
		},
		LoadTauriConfig: func([]string, string) (DevTauriConfig, error) {
			return DevTauriConfig{Raw: mobile.TauriConfig{Identifier: "com.example.testapp"}}, nil
		},
		NewInterface:  func(DevTauriConfig, string, string) (DevInterface, error) { return fakeDevInterface{outDir: tmp}, nil },
		OptionsServer: &fakeOptionsServer{},
		Network:       &fakeNetwork{},
		Coordinator:   coord2,
		OpenAndWait:   func(*cmapplecfg.Config, *cm.Env) error { openedXcode = true; return nil },
		FileExists:    func(string) bool { return false },
	})
	if err != nil || !openedXcode || coord2.killed != 0 {
		t.Fatalf("SDK fallback failed: err=%v opened=%v killed=%d", err, openedXcode, coord2.killed)
	}

	// Non-SDK run error kills beforeDevCommand process and passes optHandle to DevSession.Replace for cleanup.
	coord3 := &fakeCoordinator{}
	sess3 := &fakeDevSession{}
	net3 := &fakeNetwork{}
	devURL3, _ := url.Parse("http://192.168.1.42:1430")
	err = DevCommand(context.Background(), DevOptions{Host: mobile.DevHost{HasOuter: true, IP: net.ParseIP("192.168.1.42")}}, cm.NoiseLevelPolite, DevDeps{
		Runner:       makeRunner(),
		GOOS:         "darwin",
		GOARCH:       "arm64",
		Dirs:         Dirs{Tauri: tmp},
		LookupTarget: testLookupTarget,
		TargetOps:    &fakeTargetOps{buildErr: errors.New("device disconnected")},
		LoadEnv: func() (*cm.Env, error) {
			return cm.NewEnvForOS(func(k string) (string, bool) {
				switch k {
				case "HOME":
					return "/home/test", true
				case "PATH":
					return "/usr/bin:/bin", true
				}
				return "", false
			}, "darwin")
		},
		LoadTauriConfig: func([]string, string) (DevTauriConfig, error) {
			return DevTauriConfig{DevURL: devURL3, Raw: mobile.TauriConfig{Identifier: "com.example.testapp"}}, nil
		},
		NewInterface:  func(DevTauriConfig, string, string) (DevInterface, error) { return fakeDevInterface{outDir: tmp}, nil },
		OptionsServer: &fakeOptionsServer{},
		Network:       net3,
		Session:       sess3,
		Coordinator:   coord3,
		FileExists:    func(string) bool { return false },
	})
	if err == nil || coord3.killed == 0 || !strings.Contains(err.Error(), "failed to run iOS app:") {
		t.Fatalf("non-SDK error handling mismatch: err=%v killed=%d", err, coord3.killed)
	}
	if sess3.replaces != 1 || sess3.closedHandles != 1 || !strings.Contains(net3.overlay, "192.168.1.42:1430") {
		t.Fatalf("DevSession/DevURLOverlay mismatch: sess=%+v overlay=%q", sess3, net3.overlay)
	}

	// RunCommand passes empty non-nil Targets slice to skip IPA build.
	tops := &fakeTargetOps{}
	builder := &fakeBuilder{cfg: testAppleConfig(t, tmp)}
	err = RunCommand(context.Background(), RunOptions{NoWatch: true, Args: []string{"--x"}}, cm.NoiseLevelPolite, RunDeps{
		Runner:       makeRunner(),
		GOOS:         "darwin",
		GOARCH:       "arm64",
		Dirs:         Dirs{Tauri: tmp},
		LookupTarget: testLookupTarget,
		TargetOps:    tops,
		LoadEnv: func() (*cm.Env, error) {
			return cm.NewEnvForOS(func(k string) (string, bool) {
				switch k {
				case "HOME":
					return "/home/test", true
				case "PATH":
					return "/usr/bin:/bin", true
				}
				return "", false
			}, "darwin")
		},
		Builder: builder,
		LoadTauriConfig: func([]string, string) (DevTauriConfig, error) {
			return DevTauriConfig{Raw: mobile.TauriConfig{Identifier: "com.example.testapp"}}, nil
		},
	})
	if err != nil {
		t.Fatalf("RunCommand failed: %v", err)
	}
	if builder.gotOpts.Targets == nil || len(builder.gotOpts.Targets) != 0 {
		t.Fatalf("expected non-nil empty Targets slice, got %#v", builder.gotOpts.Targets)
	}
	if builder.gotOpts.TargetDevice == nil || builder.gotOpts.TargetDevice.ID != "SIM-1" {
		t.Fatalf("expected TargetDevice SIM-1, got %+v", builder.gotOpts.TargetDevice)
	}
	if len(tops.calls) < 2 || tops.calls[0] != "build" || tops.calls[1] != "archive" {
		t.Fatalf("unexpected TargetOps calls: %v", tops.calls)
	}
}

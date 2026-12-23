// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package ios

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/sublimefuzzy"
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

type fakeAppSettings struct{}

func (fakeAppSettings) AppName() (string, bool) { return "Demo", true }
func (fakeAppSettings) LibName() (string, bool) { return "Demo", true }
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
		score, ok := sublimefuzzy.BestMatchScore(tc.Query, tc.Target)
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

	// 8. The simulator that is chosen cannot be started.
	r = makeRunner(emptyDevsJSON, oneSimJSON)
	listing := r.fn
	r.fn = func(cmd cmutil.Command) (cmutil.CommandOutput, error) {
		if cmd.Detach {
			return cmutil.CommandOutput{}, errors.New("no display")
		}
		return listing(cmd)
	}
	if _, err = DevicePrompt(r, "darwin", env, "arm64", nil, nil, testLookupTarget, nil, nil); err == nil || !strings.Contains(err.Error(), "failed to start simulator") {
		t.Fatalf("start error: %v", err)
	}

	// 9. DetectTargetOK through the same prompts.
	r = makeRunner(oneDevJSON, emptySimsJSON)
	ti, ok := DetectTargetOK(env, DefaultDeviceHooks(r, "darwin", "arm64", nil, nil, testLookupTarget, nil))
	if !ok || ti.Triple != "aarch64-apple-ios" {
		t.Fatalf("DetectTargetOK = (%+v, %v)", ti, ok)
	}
}

func TestParseDevAndRunArgs(t *testing.T) {
	env := map[string]string{
		"TAURI_CLI_PORT":                  "1444",
		"TAURI_CLI_NO_DEV_SERVER_WAIT":    "true",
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
	}, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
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

func TestArgumentsAsClapReadsThem(t *testing.T) {
	env := func(pairs ...string) func(string) (string, bool) {
		return func(k string) (string, bool) {
			for i := 0; i < len(pairs); i += 2 {
				if pairs[i] == k {
					return pairs[i+1], true
				}
			}
			return "", false
		}
	}
	port := func(o DevOptions) uint16 {
		if o.Port == nil {
			return 0
		}
		return *o.Port
	}
	for _, tc := range []struct {
		args []string
		env  func(string) (string, bool)
		want func(DevOptions) bool // nil: refused
	}{
		{args: []string{"-oe"}, want: func(o DevOptions) bool { return o.Open && o.ExitOnPanic }},
		{args: []string{"-ofa,b"}, want: func(o DevOptions) bool { return o.Open && reflect.DeepEqual(o.Features, []string{"a", "b"}) }},
		{args: []string{"-f", "a", "b,c", "-f", "d", "--", "x"}, want: func(o DevOptions) bool {
			return reflect.DeepEqual(o.Features, []string{"a", "b", "c", "d"}) && o.Device == nil && reflect.DeepEqual(o.Args, []string{"x"})
		}},
		{args: []string{"-c={}", "-c{}", "--config={}", "-c", "{}"}, want: func(o DevOptions) bool { return reflect.DeepEqual(o.Config, []string{"{}", "{}", "{}", "{}"}) }},
		{args: []string{"--host", "10.0.0.2", "phone"}, want: func(o DevOptions) bool { return o.Host.String() == "10.0.0.2" && *o.Device == "phone" }},
		{args: []string{"--host="}, want: func(o DevOptions) bool { return o.Host.HasOuter && o.Host.IP == nil }},
		{args: []string{"--port=1"}, env: env("TAURI_CLI_PORT", "bad"), want: func(o DevOptions) bool { return port(o) == 1 }},
		{env: env("TAURI_CLI_PORT", "7"), want: func(o DevOptions) bool { return port(o) == 7 }},
		{env: env("TAURI_CLI_NO_DEV_SERVER_WAIT", "false"), want: func(o DevOptions) bool { return !o.NoDevServerWait }},
		{args: []string{"--no-dev-server-wait"}, env: env("TAURI_CLI_NO_DEV_SERVER_WAIT", "false"), want: func(o DevOptions) bool { return o.NoDevServerWait }},
		{env: env("TAURI_CLI_NO_DEV_SERVER_WAIT", "off")},
		{env: env("TAURI_CLI_PORT", "bad")},
		{args: []string{"-c", "--open"}},
		{args: []string{"-c"}},
		{args: []string{"--port=1", "--port=2"}},
		{args: []string{"--port", "70000"}},
		{args: []string{"--host", "a.b"}},
		{args: []string{"--open", "--open"}},
		{args: []string{"-oo"}},
		{args: []string{"--open=true"}},
		{args: []string{"--unknown"}},
		{args: []string{"-ox"}},
		{args: []string{"one", "two"}},
	} {
		o, err := ParseDevArgs(tc.args, tc.env)
		if tc.want == nil && err == nil || tc.want != nil && (err != nil || !tc.want(o)) {
			t.Errorf("%q: %+v, error %v", tc.args, o, err)
		}
	}
	o, err := ParseRunArgs([]string{"-rofa,b", "-c{}", "phone"})
	if err != nil || !o.Release || !o.Open || len(o.Features) != 2 || len(o.Config) != 1 || *o.Device != "phone" {
		t.Errorf("run arguments: %+v, error %v", o, err)
	}
	if _, err = ParseRunArgs([]string{"-r", "--release"}); err == nil {
		t.Error("accepted a repeated flag")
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

package simctl

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

type fakeRunner struct {
	calls []util.Command
	fn    func(util.Command) (util.CommandOutput, error)
}

func (f *fakeRunner) Run(cmd util.Command) (util.CommandOutput, error) {
	f.calls = append(f.calls, cmd)
	out, err := f.fn(cmd)
	return util.CheckExitCode(cmd, out, err)
}

func testEnv(t *testing.T) *cm.Env {
	t.Helper()
	env, err := cm.NewEnvForOS(func(k string) (string, bool) {
		switch k {
		case "HOME":
			return "/home/example", true
		case "PATH":
			return "/usr/bin", true
		default:
			return "", false
		}
	}, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	stylized := "Demo App"
	a, err := app.FromRaw(t.TempDir(), app.Raw{
		Name:         "demo_app",
		StylizedName: &stylized,
		Identifier:   "com.example.demo",
	})
	if err != nil {
		t.Fatal(err)
	}
	team := "TESTTEAM01"
	cfg, err := config.FromRaw(a, &config.Raw{DevelopmentTeam: &team})
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestDeviceListParsingAndQuirks(t *testing.T) {
	payload := `{
		"devices": {
			"com.apple.CoreSimulator.SimRuntime.iOS-17-4": [
				{"name": "Sim B", "udid": "00000000-0000-0000-0000-000000000002"},
				{"name": "Sim A", "udid": "00000000-0000-0000-0000-000000000001"}
			],
			"com.apple.CoreSimulator.SimRuntime.xrOS-1-1": [
				{"name": "Vision Sim", "udid": "00000000-0000-0000-0000-000000000003"}
			],
			"com.apple.CoreSimulator.SimRuntime.watchOS-10-0": [
				{"name": "Watch Ignored", "udid": "00000000-0000-0000-0000-000000000004"}
			]
		}
	}`
	r := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte(payload)}, nil
	}}
	devices, err := DeviceList(r, testEnv(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 3 {
		t.Fatalf("got %d devices: %+v", len(devices), devices)
	}
	if devices[0].String() != "Sim A (iOS 17.4)" || devices[1].String() != "Sim B (iOS 17.4)" || devices[2].String() != "Vision Sim (xrOS 1.1)" {
		t.Fatalf("unexpected devices order/format: %+v", devices)
	}

	// Empty stdout and stderr => empty list, no error.
	rEmpty := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, nil
	}}
	empty, err := DeviceList(rEmpty, testEnv(t))
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty = (%+v, %v)", empty, err)
	}

	// Invalid JSON
	if _, err := ParseDeviceList([]byte("{bad")); err == nil || !strings.Contains(err.Error(), "`simctl list` returned an invalid JSON") {
		t.Fatalf("bad json err = %v", err)
	}
	// Strict validation applies to ALL runtime keys (including watchOS).
	for _, bad := range []string{
		`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-15-5":[{"Name":"P","Udid":"123"}]}}`,
		`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-15-5":[null]}}`,
		`{"devices":{"com.apple.CoreSimulator.SimRuntime.watchOS-9":[{}]}}`,
		`{"devices":{"com.apple.CoreSimulator.SimRuntime.watchOS-9":[{"name":null,"udid":"A"}]}}`,
		`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-17-0":[{"name":"i","udid":"1","name":"i2"}]}}`,
		`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-17-0":[{"name":"\uDFFF","udid":"1"}]}}`,
	} {
		if _, err := ParseDeviceList([]byte(bad)); err == nil {
			t.Fatalf("expected strict parse error for %s", bad)
		}
	}
	// Duplicate unknown fields and overflowing floats in ignored fields are accepted (serde IgnoredAny).
	for _, okJSON := range []string{
		`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-17-0":[{"name":"i","udid":"1","other":false,"other":"z"}]}}`,
		`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-17-0":[{"name":"i","udid":"1","other":2e999}]}}`,
	} {
		got, err := ParseDeviceList([]byte(okJSON))
		if err != nil || len(got) != 1 || got[0].UDID != "1" {
			t.Fatalf("expected serde IgnoredAny acceptance for %s, got (%+v, %v)", okJSON, got, err)
		}
	}
}

func TestStartAndDeviceHubFallback(t *testing.T) {
	d := Device{Name: "Sim A", UDID: "00000000-0000-0000-0000-000000000001", Platform: PlatformIOS, OSVersion: "17.4"}
	env := testEnv(t)

	// Simulator.app present
	r1 := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{ExitCode: 0}, nil
	}}
	if err := d.StartDetached(r1, env); err != nil {
		t.Fatal(err)
	}
	if len(r1.calls) != 2 || !r1.calls[1].Detach || r1.calls[1].Stdout != util.Duplicate || r1.calls[1].Args[1] != "Simulator" {
		t.Fatalf("unexpected Simulator.app StartDetached calls: %+v", r1.calls)
	}
	if r1.calls[0].Stdout != util.Discard || r1.calls[0].Stderr != util.Discard || !r1.calls[0].Unchecked {
		t.Fatalf("expected open -Ra to discard both streams and be unchecked, got %+v", r1.calls[0])
	}
	r1.calls = nil
	if err := d.Start(r1, env); err != nil {
		t.Fatal(err)
	}
	if len(r1.calls) != 2 || r1.calls[1].Detach || r1.calls[1].Stdout != util.Duplicate || r1.calls[1].Args[1] != "Simulator" {
		t.Fatalf("unexpected Simulator.app Start calls: %+v", r1.calls)
	}

	// Simulator.app absent -> Device Hub fallback
	r2 := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "open" && len(cmd.Args) == 2 && cmd.Args[0] == "-Ra" {
			return util.CommandOutput{ExitCode: 1}, nil
		}
		return util.CommandOutput{ExitCode: 0}, nil
	}}
	if err := d.Start(r2, env); err != nil {
		t.Fatal(err)
	}
	if len(r2.calls) != 3 || r2.calls[1].Program != "xcrun" || r2.calls[1].Args[1] != "bootstatus" || r2.calls[2].Stdout != util.Duplicate || r2.calls[2].Args[0] != "devices://device/open?id=00000000-0000-0000-0000-000000000001" {
		t.Fatalf("unexpected Device Hub calls: %+v", r2.calls)
	}
	r2.calls = nil
	if err := d.StartDetached(r2, env); err != nil {
		t.Fatal(err)
	}
	if len(r2.calls) != 3 || !r2.calls[2].Detach || r2.calls[2].Stdout != util.Duplicate {
		t.Fatalf("expected StartDetached Device Hub Detach:true + DupStdio, got %+v", r2.calls)
	}

	// Live handle returned by StartHandle and RunHandle with Recorder.
	until := make(chan struct{})
	rec := &util.Recorder{Respond: func(inv util.Invocation) util.Response {
		if inv.Operation == "start" {
			return util.Response{Until: until}
		}
		return util.Response{}
	}}
	h, err := d.StartHandle(rec, env)
	if err != nil || h == nil {
		t.Fatalf("expected live Handle from StartHandle, got (%v, %v)", h, err)
	}
	select {
	case <-h.Done():
		t.Fatal("handle should still be live before Until is closed")
	default:
	}
	close(until)
	if _, err := h.Wait(); err != nil {
		t.Fatalf("handle Wait failed: %v", err)
	}
	if SimulatorArchForHost("arm64") != "arm64-sim" || SimulatorArchForHost("amd64") != "x86_64" {
		t.Fatal("SimulatorArchForHost mismatch")
	}
}

func TestRun(t *testing.T) {
	cfg := testConfig(t)
	env := testEnv(t)
	var out bytes.Buffer
	r := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, nil
	}}
	if err := Run(r, cfg, env, true, cm.NoiseLevelPolite, "SIM-ID", &out); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 2 || r.calls[1].Args[len(r.calls[1].Args)-1] != "--console" {
		t.Fatalf("nonInteractive calls = %+v", r.calls)
	}

	r.calls = nil
	if err := Run(r, cfg, env, false, cm.NoiseLevelPolite, "SIM-ID", &out); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 3 || !strings.Contains(r.calls[2].Args[len(r.calls[2].Args)-1], `subsystem = "com.example.demo"`) {
		t.Fatalf("polite interactive calls = %+v", r.calls)
	}

	r.calls = nil
	if err := Run(r, cfg, env, false, cm.NoiseLevelFranklyQuitePedantic, "SIM-ID", &out); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 3 || !strings.Contains(r.calls[2].Args[len(r.calls[2].Args)-1], `process == "Demo App"`) {
		t.Fatalf("pedantic interactive calls = %+v", r.calls)
	}

	rFail := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, errors.New("boom")
	}}
	if err := Run(rFail, cfg, env, true, cm.NoiseLevelPolite, "SIM-ID", &out); err == nil || !strings.Contains(err.Error(), "Failed to run command") {
		t.Fatalf("fail err = %v", err)
	}
}

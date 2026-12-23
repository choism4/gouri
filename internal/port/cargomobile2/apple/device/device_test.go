package device

import (
	"bytes"
	"os"
	"path/filepath"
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

type fakeTargetOps struct {
	built, archived, exported bool
}

func (f *fakeTargetOps) Build(util.Runner, *Device, *config.Config, *cm.Env, cm.NoiseLevel, cm.Profile, bool) error {
	f.built = true
	return nil
}
func (f *fakeTargetOps) Archive(util.Runner, *config.Config, *cm.Env, cm.NoiseLevel, cm.Profile, *string, bool) error {
	f.archived = true
	return nil
}
func (f *fakeTargetOps) Export(util.Runner, *config.Config, *cm.Env, cm.NoiseLevel, bool) error {
	f.exported = true
	return nil
}

func lookupTarget(arch string) (TargetInfo, bool) {
	switch arch {
	case "arm64":
		return TargetInfo{Key: "aarch64", Triple: "aarch64-apple-ios", Arch: "arm64", SDK: "iphoneos"}, true
	case "arm64-sim":
		return TargetInfo{Key: "aarch64-sim", Triple: "aarch64-apple-ios-sim", Arch: "arm64-sim", SDK: "iphonesimulator"}, true
	case "x86_64":
		return TargetInfo{Key: "x86_64", Triple: "x86_64-apple-ios", Arch: "x86_64", SDK: "iphonesimulator"}, true
	default:
		return TargetInfo{}, false
	}
}

func testEnv(t *testing.T) *cm.Env {
	t.Helper()
	env, err := cm.NewEnvForOS(func(k string) (string, bool) {
		if k == "HOME" {
			return "/home/example", true
		}
		if k == "PATH" {
			return "/usr/bin", true
		}
		return "", false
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

func TestDeviceRunUnzipQuirkAndFallback(t *testing.T) {
	cfg := testConfig(t)
	env := testEnv(t)
	if err := os.MkdirAll(cfg.ExportDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	ipa := filepath.Join(cfg.ExportDir(), "Demo App.ipa")
	if err := os.WriteFile(ipa, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "which" {
			return util.CommandOutput{ExitCode: 0}, nil
		}
		return util.CommandOutput{}, nil
	}}
	ops := &fakeTargetOps{}
	tinfo, _ := lookupTarget("arm64")
	dev := NewDevice("00000000-0000-0000-0000-000000000001", "Example Phone", "iPhone", tinfo, DeviceKindIOSDeployDevice)

	// Upstream quirk: unzip gets -q when noiseLevel.Pedantic() is true.
	if err := dev.Run(r, "darwin", ops, cfg, env, cm.NoiseLevelFranklyQuitePedantic, true, cm.ProfileDebug, &out); err != nil {
		t.Fatal(err)
	}
	if !ops.built || !ops.archived || !ops.exported {
		t.Fatalf("expected build+archive+export, got %+v", ops)
	}
	foundUnzipQ := false
	for _, c := range r.calls {
		if c.Program == "unzip" && len(c.Args) > 0 && c.Args[0] == "-q" {
			foundUnzipQ = true
		}
	}
	if !foundUnzipQ {
		t.Fatalf("expected upstream unzip -q quirk for pedantic mode, got %+v", r.calls)
	}

	// ListDevices falls back to ios-deploy when devicectl returns empty.
	tmp := t.TempDir()
	rList := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "xcrun" {
			p := cmd.Args[len(cmd.Args)-1]
			_ = os.WriteFile(p, []byte(`{"result":{"devices":[]}}`), 0o600)
			return util.CommandOutput{}, nil
		}
		if cmd.Program == "which" {
			return util.CommandOutput{ExitCode: 0}, nil
		}
		if cmd.Program == "ios-deploy" {
			return util.CommandOutput{Stdout: []byte(`{"Event":"DeviceDetected","Device":{"DeviceIdentifier":"00000000-0000-0000-0000-000000000002","DeviceName":"Legacy Phone","modelArch":"arm64","modelName":"iPhone"}}`)}, nil
		}
		return util.CommandOutput{}, nil
	}}
	devices, err := ListDevicesWithTempDir(rList, "darwin", env, tmp, lookupTarget)
	if err != nil || len(devices) != 1 || devices[0].Kind() != DeviceKindIOSDeployDevice {
		t.Fatalf("fallback ListDevices = (%+v, %v)", devices, err)
	}
	if devices[0].String() != "Legacy Phone (iPhone)" {
		t.Fatalf("String() = %q", devices[0].String())
	}

	// Malformed devicectl legacy device (null udid) must NOT become selectable and must NOT hide fallback to ios-deploy.
	rMalformed := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "xcrun" {
			p := cmd.Args[len(cmd.Args)-1]
			_ = os.WriteFile(p, []byte(`{"result":{"devices":[{"deviceProperties":{"name":"Bad"},"hardwareProperties":{"udid":null,"productType":"p","cpuType":{"name":"arm64"},"platform":"iOS"},"connectionProperties":{"tunnelState":"connected"}}]}}`), 0o600)
			return util.CommandOutput{}, nil
		}
		if cmd.Program == "which" {
			return util.CommandOutput{ExitCode: 0}, nil
		}
		if cmd.Program == "ios-deploy" {
			return util.CommandOutput{Stdout: []byte(`{"Event":"DeviceDetected","Device":{"DeviceIdentifier":"FB-1","DeviceName":"Fallback","modelArch":"arm64","modelName":"iPhone"}}`)}, nil
		}
		return util.CommandOutput{}, nil
	}}
	fbDevices, err := ListDevicesWithTempDir(rMalformed, "darwin", env, tmp, lookupTarget)
	if err != nil || len(fbDevices) != 1 || fbDevices[0].ID() != "FB-1" || fbDevices[0].Kind() != DeviceKindIOSDeployDevice {
		t.Fatalf("malformed devicectl fallback = (%+v, %v)", fbDevices, err)
	}

	// DeviceFromSimulator
	simDev, err := DeviceFromSimulator(Simulator{Name: "Sim", UDID: "SIM-1"}, "arm64", lookupTarget)
	if err != nil || simDev.Target().Arch != "arm64-sim" || simDev.Kind() != DeviceKindSimulator {
		t.Fatalf("DeviceFromSimulator = (%+v, %v)", simDev, err)
	}
	// Missing IPA error
	cfgEmpty := testConfig(t)
	err = dev.Run(r, "darwin", ops, cfgEmpty, env, cm.NoiseLevelPolite, true, cm.ProfileDebug, &out)
	if err == nil || !strings.Contains(err.Error(), "IPA appears to be missing") {
		t.Fatalf("missing ipa err = %v", err)
	}
}

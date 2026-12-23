package ios_deploy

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

func TestParseEventListAndDeviceList(t *testing.T) {
	stream := `{"Event":"Error","code":1,"status":"warn"}{"Event":"DeviceDetected","Device":{"DeviceIdentifier":"00000000-0000-0000-0000-000000000001","DeviceName":"Example Phone","modelArch":"arm64","modelName":"iPhone"}}{not json}{"Event":"BundleCopy","percent":50,"overall_percent":25,"path":"/a"}{"Event":"SomethingFuture","extra":1}`
	devices, err := ParseDeviceList([]byte(stream), func(arch string) bool { return arch == "arm64" })
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 || devices[0].ID != "00000000-0000-0000-0000-000000000001" || devices[0].Arch != "arm64" || devices[0].Name != "Example Phone" {
		t.Fatalf("devices = %+v", devices)
	}

	// Invalid arch
	if _, err := ParseDeviceList([]byte(stream), func(string) bool { return false }); err == nil || !strings.Contains(err.Error(), `isn't a valid target arch`) {
		t.Fatalf("invalid arch err = %v", err)
	}

	// Empty stdout and stderr => empty list, verify --detect flag.
	rEmpty := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, nil
	}}
	got, err := DeviceList(rEmpty, testEnv(t), func(string) bool { return true })
	if err != nil || len(got) != 0 {
		t.Fatalf("empty = (%+v, %v)", got, err)
	}
	if len(rEmpty.calls) != 1 || rEmpty.calls[0].Args[0] != "--detect" {
		t.Fatalf("expected --detect arg, got %+v", rEmpty.calls)
	}

	// Incomplete DeviceDetected payloads are dropped (matching Rust), and results are sorted/deduped.
	incomplete := `{"Event":"DeviceDetected","Device":{"DeviceName":"NoID","modelArch":"arm64","modelName":"M"}}{"Event":"DeviceDetected","Device":{"DeviceIdentifier":"Z","DeviceName":"Z","modelArch":"arm64","modelName":"M"}}{"Event":"DeviceDetected","Device":{"DeviceIdentifier":"A","DeviceName":"A","modelArch":"arm64","modelName":"M"}}{"Event":"DeviceDetected","Device":{"DeviceIdentifier":"A","DeviceName":"A","modelArch":"arm64","modelName":"M"}}{"Event":"DeviceDetected","Device":{"DeviceIdentifier":"B","DeviceName":"B","modelArch":"arm64","modelName":"M"}}{"Event":"DeviceDetected","Device":{"DeviceIdentifier":"X","DeviceName":"NoArch","modelName":"M"}}`
	sorted, err := ParseDeviceList([]byte(incomplete), func(arch string) bool { return arch == "arm64" })
	if err != nil || len(sorted) != 3 || sorted[0].ID != "A" || sorted[1].ID != "B" || sorted[2].ID != "Z" {
		t.Fatalf("sorted/incomplete = (%+v, %v)", sorted, err)
	}

	// Detection failure
	rFail := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, errors.New("boom")
	}}
	if _, err := DeviceList(rFail, testEnv(t), func(string) bool { return true }); err == nil || !strings.Contains(err.Error(), "Failed to request device list") {
		t.Fatalf("fail err = %v", err)
	}
}

func TestRunAndDebug(t *testing.T) {
	cfg := testConfig(t)
	env := testEnv(t)
	var out bytes.Buffer
	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "which" {
			return util.CommandOutput{ExitCode: 0}, nil
		}
		return util.CommandOutput{}, nil
	}}

	if err := RunAndDebug(r, "darwin", cfg, env, true, "DEV-01", cm.NoiseLevelPolite, &out); err != nil {
		t.Fatal(err)
	}
	foundDeploy := false
	for _, c := range r.calls {
		if c.Program == "ios-deploy" {
			foundDeploy = true
			hasBundle := false
			for _, a := range c.Args {
				if a == "--bundle" {
					hasBundle = true
				}
			}
			if !hasBundle {
				t.Fatalf("expected --bundle arg, got %v", c.Args)
			}
			if c.Args[len(c.Args)-1] != "--noninteractive" {
				t.Fatalf("expected --noninteractive, got %v", c.Args)
			}
		}
	}
	if !foundDeploy {
		t.Fatalf("expected ios-deploy call: %+v", r.calls)
	}

	r.calls = nil
	if err := RunAndDebug(r, "darwin", cfg, env, false, "DEV-01", cm.NoiseLevelPolite, &out); err != nil {
		t.Fatal(err)
	}
	last := r.calls[len(r.calls)-1]
	if last.Program != "idevicesyslog" || strings.Join(last.Args, " ") != "--process Demo App --match Demo App[" {
		t.Fatalf("polite interactive syslog = %+v", last)
	}

	r.calls = nil
	if err := RunAndDebug(r, "darwin", cfg, env, false, "DEV-01", cm.NoiseLevelFranklyQuitePedantic, &out); err != nil {
		t.Fatal(err)
	}
	last = r.calls[len(r.calls)-1]
	if last.Program != "idevicesyslog" || strings.Join(last.Args, " ") != "--process Demo App" {
		t.Fatalf("pedantic interactive syslog = %+v", last)
	}
}

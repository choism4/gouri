package devicectl

import (
	"bytes"
	"errors"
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

func TestParseDeviceListLegacyAndPropertiesAndFilters(t *testing.T) {
	legacy := `{"result":{"devices":[{
		"connectionProperties":{"pairingState":"unpaired","tunnelState":"connected"},
		"deviceProperties":{"name":"Example Device"},
		"hardwareProperties":{"udid":"00000000-0000-0000-0000-000000000001","platform":"iOS","productType":"iPhone","cpuType":{"name":"arm64"}},
		"visibilityClass":"default"
	}]}}`
	list, err := ParseDeviceList([]byte(legacy))
	if err != nil || len(list) != 1 || list[0].Arch != "arm64" || list[0].Paired {
		t.Fatalf("legacy = (%+v, %v)", list, err)
	}

	propsOnly := `{"result":{"devices":[{
		"properties":{
			"connection":{"pairingState":"paired","state":"connected"},
			"hardware":{"cpuType":{"type":16777228},"platform":"xrOS","productType":"RealityDevice","udid":"00000000-0000-0000-0000-000000000002"},
			"state":{"name":"Example Headset"}
		},
		"visibilityClass":"default"
	}]}}`
	list, err = ParseDeviceList([]byte(propsOnly))
	if err != nil || len(list) != 1 || list[0].Arch != "arm64" || !list[0].Paired || list[0].ID != "00000000-0000-0000-0000-000000000002" {
		t.Fatalf("propsOnly = (%+v, %v)", list, err)
	}

	// Filters: simulators, unavailable tunnel, empty hardwareProperties, missing name, macOS platform
	filtered := `{"result":{"devices":[
		{"connectionProperties":{"tunnelState":"connected"},"deviceProperties":{"name":"Sim"},"hardwareProperties":{"udid":"U1","platform":"iOS","productType":"iPhone","cpuType":{"name":"arm64"}},"visibilityClass":"simulators"},
		{"connectionProperties":{"tunnelState":"unavailable"},"deviceProperties":{"name":"Off"},"hardwareProperties":{"udid":"U2","platform":"iOS","productType":"iPhone","cpuType":{"name":"arm64"}}},
		{"connectionProperties":{"tunnelState":"connected"},"deviceProperties":{"name":"EmptyHW"},"hardwareProperties":{}},
		{"connectionProperties":{"tunnelState":"connected"},"deviceProperties":{},"hardwareProperties":{"udid":"U3","platform":"iOS","productType":"iPhone","cpuType":{"name":"arm64"}}},
		{"connectionProperties":{"tunnelState":"connected"},"deviceProperties":{"name":"Mac"},"hardwareProperties":{"udid":"U4","platform":"macOS","productType":"Mac","cpuType":{"name":"arm64"}}}
	]}}`
	list, err = ParseDeviceList([]byte(filtered))
	if err != nil || len(list) != 0 {
		t.Fatalf("filtered = (%+v, %v)", list, err)
	}

	// Upstream copy-paste quirk: invalid JSON says `simctl list`.
	if _, err := ParseDeviceList([]byte("{bad")); err == nil || !strings.Contains(err.Error(), "`simctl list` returned an invalid JSON") {
		t.Fatalf("bad json err = %v", err)
	}
	var e *DeviceListError
	if errors.As(err, &e) && !strings.Contains(e.Report().Msg, "simulators") {
		t.Fatalf("expected upstream report quirk, got %+v", e.Report())
	}
}

func TestDeviceListAndRunWithTempDir(t *testing.T) {
	tmp := t.TempDir()
	env := testEnv(t)
	cfg := testConfig(t)
	var out bytes.Buffer

	rList := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		p := cmd.Args[len(cmd.Args)-1]
		if cmd.Args[3] != "--json-output" {
			return util.CommandOutput{}, errors.New("missing --json-output")
		}
		if filepath.Dir(p) == tmp {
			return util.CommandOutput{}, errors.New("expected private subdir inside tempDir")
		}
		data := `{"result":{"devices":[{"connectionProperties":{"pairingState":"paired","tunnelState":"connected"},"deviceProperties":{"name":"Example Phone"},"hardwareProperties":{"udid":"00000000-0000-0000-0000-000000000009","platform":"iOS","productType":"iPhone","cpuType":{"name":"x86_64"}}}]}}`
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			return util.CommandOutput{}, err
		}
		return util.CommandOutput{}, nil
	}}
	// Pre-existing shared file at tmp/devicelist.json must not be truncated or overwritten.
	sharedList := filepath.Join(tmp, "devicelist.json")
	if err := os.WriteFile(sharedList, []byte("KEEP"), 0o600); err != nil {
		t.Fatal(err)
	}
	devices, err := DeviceListWithTempDir(rList, env, tmp)
	if err != nil || len(devices) != 1 || devices[0].Arch != "x86_64" {
		t.Fatalf("DeviceListWithTempDir = (%+v, %v)", devices, err)
	}
	if got, err := os.ReadFile(sharedList); err != nil || string(got) != "KEEP" {
		t.Fatalf("shared devicelist.json touched: (%q, %v)", string(got), err)
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 1 {
		t.Fatalf("expected private subdir to be cleaned up, entries=%+v err=%v", entries, err)
	}

	rRun := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "which" {
			return util.CommandOutput{ExitCode: 0}, nil
		}
		if cmd.Program == "xcrun" && len(cmd.Args) >= 3 && cmd.Args[1] == "device" && cmd.Args[2] == "install" {
			p := cmd.Args[len(cmd.Args)-1]
			if filepath.Dir(p) == tmp {
				return util.CommandOutput{}, errors.New("expected private subdir inside tempDir")
			}
			if err := os.WriteFile(p, []byte(`{"result":{"installedApplications":[{"bundleID":"com.example.demo"}]}}`), 0o600); err != nil {
				return util.CommandOutput{}, err
			}
		}
		return util.CommandOutput{}, nil
	}}
	sharedInstall := filepath.Join(tmp, "deviceinstall.json")
	if err := os.WriteFile(sharedInstall, []byte("KEEP"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RunWithTempDir(rRun, "darwin", cfg, env, false, "DEV-9", false, cm.NoiseLevelPolite, tmp, &out); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(sharedInstall); err != nil || string(got) != "KEEP" {
		t.Fatalf("shared deviceinstall.json touched: (%q, %v)", string(got), err)
	}
	if len(rRun.calls) < 5 || rRun.calls[0].Args[1] != "manage" || rRun.calls[0].Args[2] != "pair" || rRun.calls[0].Stdout != util.Duplicate || rRun.calls[0].ReplaceEnv {
		t.Fatalf("expected pair with AddEnv+DupStdio, got %+v", rRun.calls)
	}
	if rRun.calls[1].Stdout != util.Duplicate || rRun.calls[2].Stdout != util.Duplicate || rRun.calls[2].Args[3] != "launch" {
		t.Fatalf("expected install/launch with DupStdio and launch arg, got %+v", rRun.calls)
	}
	last := rRun.calls[len(rRun.calls)-1]
	if last.Program != "idevicesyslog" || strings.Join(last.Args, " ") != "--process Demo App --match Demo App[" {
		t.Fatalf("unexpected syslog call: %+v", last)
	}

	// Empty installedApplications, empty object, and duplicate bundleID errors.
	if _, err := ParseInstallOutput([]byte(`{"result":{"installedApplications":[]}}`)); err == nil || !strings.Contains(err.Error(), "did not return the installed application metadata") {
		t.Fatalf("missing app err = %v", err)
	}
	if _, err := ParseInstallOutput([]byte(`{"result":{"installedApplications":[{}]}}`)); err == nil || !strings.Contains(err.Error(), "missing field `bundleID`") {
		t.Fatalf("empty app obj err = %v", err)
	}
	if _, err := ParseInstallOutput([]byte(`{"result":{"installedApplications":[{"bundleID":"A","bundleID":"B"}]}}`)); err == nil || !strings.Contains(err.Error(), "duplicate field `bundleID`") {
		t.Fatalf("duplicate bundleID err = %v", err)
	}

	// Upstream quirk: launch error formats install command string.
	rLaunchErr := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "xcrun" && cmd.Args[2] == "install" {
			p := cmd.Args[len(cmd.Args)-1]
			_ = os.WriteFile(p, []byte(`{"result":{"installedApplications":[{"bundleID":"com.example.demo"}]}}`), 0o600)
			return util.CommandOutput{}, nil
		}
		if cmd.Program == "xcrun" && cmd.Args[2] == "process" {
			return util.CommandOutput{}, errors.New("launch failed")
		}
		return util.CommandOutput{}, nil
	}}
	err = RunWithTempDir(rLaunchErr, "darwin", cfg, env, true, "DEV-9", true, cm.NoiseLevelPolite, tmp, &out)
	if err == nil || !strings.Contains(err.Error(), "devicectl device install app") {
		t.Fatalf("expected upstream launch error command quirk, got %v", err)
	}

	// Strict null legacy field triggers fallback (skipped) and BTreeSet sort/dedupe.
	nullLegacy := `{"result":{"devices":[
		{"deviceProperties":{"name":"NullUDID"},"hardwareProperties":{"udid":null,"productType":"iphone","cpuType":{"name":"arm64e"},"platform":"iOS"},"connectionProperties":{"tunnelState":"connected"}},
		{"deviceProperties":{"name":"Z"},"hardwareProperties":{"udid":"Z","productType":"p","cpuType":{"name":"arm64"},"platform":"iOS"},"connectionProperties":{"tunnelState":"connected"}},
		{"deviceProperties":{"name":"A"},"hardwareProperties":{"udid":"A","productType":"p","cpuType":{"name":"arm64"},"platform":"iOS"},"connectionProperties":{"tunnelState":"connected"}},
		{"deviceProperties":{"name":"A"},"hardwareProperties":{"udid":"A","productType":"p","cpuType":{"name":"arm64"},"platform":"iOS"},"connectionProperties":{"tunnelState":"connected"}},
		{"deviceProperties":{"name":"B"},"hardwareProperties":{"udid":"B","productType":"p","cpuType":{"name":"arm64"},"platform":"iOS"},"connectionProperties":{"tunnelState":"connected"}}
	]}}`
	sorted, err := ParseDeviceList([]byte(nullLegacy))
	if err != nil || len(sorted) != 3 || sorted[0].ID != "A" || sorted[1].ID != "B" || sorted[2].ID != "Z" {
		t.Fatalf("sorted/nullLegacy = (%+v, %v)", sorted, err)
	}
}

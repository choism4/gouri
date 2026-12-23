package apple

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/deps"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/templating"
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

func TestDeviceCtlAvailable(t *testing.T) {
	if !DeviceCtlAvailable("14.0.0") || DeviceCtlAvailable("15.2") || DeviceCtlAvailable("14.0.0.1") || DeviceCtlAvailable("14.x.0") || DeviceCtlAvailable("13.6.9") || DeviceCtlAvailable("bad") || DeviceCtlAvailable("") {
		t.Fatal("DeviceCtlAvailable mismatch")
	}
}

func TestRetiredRustOnlySteps(t *testing.T) {
	var retired *deps.RetiredError
	if err := RustVersionCheck(util.DefaultTextWrapper()); !errors.As(err, &retired) {
		t.Fatalf("RustVersionCheck err = %v", err)
	}
	if err := DefaultTarget().Check(nil, nil, nil, cm.NoiseLevelPolite); !errors.As(err, &retired) {
		t.Fatalf("Target.Check err = %v", err)
	}
	if err := DefaultTarget().CompileLib(nil, nil, cm.NoiseLevelPolite, false, cm.ProfileDebug, nil, nil); !errors.As(err, &retired) {
		t.Fatalf("Target.CompileLib err = %v", err)
	}
	if err := RunCheck(); !errors.As(err, &retired) {
		t.Fatalf("RunCheck err = %v", err)
	}
	if err := RunXcodeScript(); !errors.As(err, &retired) {
		t.Fatalf("RunXcodeScript err = %v", err)
	}
	wildWest, err := templating.NewFilter(t.TempDir(), true, false)
	if err != nil {
		t.Fatal(err)
	}
	err = Gen(GenOptions{Filter: wildWest, SkipTargetsInstall: false})
	if !errors.As(err, &retired) {
		t.Fatalf("Gen SkipTargetsInstall=false err = %v", err)
	}
}

func TestGenMissingFilterAndAssetsProtection(t *testing.T) {
	cfg := testConfig(t)
	tplDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tplDir, "project.yml.hbs"), []byte("generated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.ProjectDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	existingProj := filepath.Join(cfg.ProjectDir(), "project.yml")
	if err := os.WriteFile(existingProj, []byte("KEEP\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, nil
	}}
	meta := config.DefaultMetadata()
	err := Gen(GenOptions{
		Config:             cfg,
		Metadata:           &meta,
		TemplateDir:        tplDir,
		Bike:               bicycle.New(nil, nil, nil),
		Runner:             r,
		Wrapper:            util.DefaultTextWrapper(),
		GOOS:               "darwin",
		GOARCH:             "arm64",
		DeviceCtlAvailable: true,
		NonInteractive:     true,
		SkipDevTools:       true,
		SkipTargetsInstall: true,
		// Filter intentionally omitted.
	})
	if err == nil || !strings.Contains(err.Error(), "missing template filter") {
		t.Fatalf("expected missing filter error, got %v", err)
	}
	got, err := os.ReadFile(existingProj)
	if err != nil || string(got) != "KEEP\n" {
		t.Fatalf("existing project.yml modified: (%q, %v)", string(got), err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("expected zero commands before missing-filter rejection, got %+v", r.calls)
	}

	// Non-symlink existing assets directory with user canary must fail without deleting it.
	if err := os.MkdirAll(cfg.App().AssetDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	assetsDest := filepath.Join(cfg.ProjectDir(), filepath.Base(cfg.App().AssetDir()))
	canary := filepath.Join(assetsDest, "canary")
	if err := os.MkdirAll(assetsDest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(canary, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	rAssets := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "which" {
			return util.CommandOutput{ExitCode: 0}, nil
		}
		if cmd.Program == "brew" && len(cmd.Args) > 0 && cmd.Args[0] == "outdated" {
			return util.CommandOutput{Stdout: []byte(`{"formulae":[]}`)}, nil
		}
		return util.CommandOutput{}, nil
	}}
	wildWest, err := templating.NewFilter(cfg.App().RootDir(), true, false)
	if err != nil {
		t.Fatal(err)
	}
	err = Gen(GenOptions{
		Config:             cfg,
		Metadata:           &meta,
		TemplateDir:        tplDir,
		Bike:               bicycle.New(nil, nil, nil),
		Runner:             rAssets,
		Wrapper:            util.DefaultTextWrapper(),
		GOOS:               "darwin",
		GOARCH:             "arm64",
		DeviceCtlAvailable: true,
		NonInteractive:     true,
		SkipDevTools:       true,
		SkipTargetsInstall: true,
		Filter:             wildWest,
	})
	if err == nil || !strings.Contains(err.Error(), "refusing to replace existing non-symlink") {
		t.Fatalf("expected assets protection error, got %v", err)
	}
	if data, err := os.ReadFile(canary); err != nil || string(data) != "precious" {
		t.Fatalf("canary disappeared or changed: (%q, %v)", string(data), err)
	}
	for _, c := range rAssets.calls {
		if c.Program == "ln" || c.Program == "xcodegen" {
			t.Fatalf("unexpected %s call after assets refusal: %+v", c.Program, rAssets.calls)
		}
	}
}

func TestTargetOpsAdapterBindsSelectedTarget(t *testing.T) {
	cfg := testConfig(t)
	env := testEnv(t)
	simTarget, ok := ForName("aarch64-sim")
	if !ok {
		t.Fatal("missing aarch64-sim")
	}
	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "xcode-select" {
			return util.CommandOutput{Stdout: []byte("/Applications/Xcode.app/Contents/Developer\n")}, nil
		}
		if cmd.Program == "xcrun" && len(cmd.Args) >= 3 && cmd.Args[1] == "list" && cmd.Args[2] == "runtimes" {
			return util.CommandOutput{Stdout: []byte(`{"runtimes":[{"isAvailable":true,"version":"17.2"}]}`)}, nil
		}
		return util.CommandOutput{}, nil
	}}
	// Verify Archive uses the bound simulator target (validates SDK -> calls xcode-select and passes -sdk iphonesimulator).
	adapter := targetOpsAdapter{target: simTarget, goarch: "arm64"}
	if err := adapter.Archive(r, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, nil, false); err == nil {
		// On a host without real SDKSettings.plist, ValidateSDK is expected to run and fail reading SDKSettings.plist!
		t.Fatal("expected simulator SDK validation to run for bound simulator target")
	}
	sawXcodeSelect := false
	for _, c := range r.calls {
		if c.Program == "xcode-select" {
			sawXcodeSelect = true
		}
	}
	if !sawXcodeSelect {
		t.Fatalf("expected Archive on bound simulator target to validate SDK via xcode-select, calls=%+v", r.calls)
	}
	// Verify WithReader path passes -sdk iphonesimulator and InheritStdio: true.
	r.calls = nil
	plistXML := []byte(`<plist><dict><key>Version</key><string>17.2</string></dict></plist>`)
	if err := simTarget.ArchiveWithReader(r, func(string) ([]byte, error) { return plistXML, nil }, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, nil, NewArchiveConfig(), "arm64"); err != nil {
		t.Fatal(err)
	}
	last := r.calls[len(r.calls)-1]
	if last.Program != "xcodebuild" || len(last.Args) != 0 || last.Stdout != util.Duplicate || last.Stderr != util.Duplicate || !last.ReplaceEnv || !strings.Contains(strings.Join(last.Argv(), " "), "-sdk iphonesimulator") {
		t.Fatalf("unexpected simulator archive call: %+v", last)
	}
}

func TestCommandSemanticsWithRecorder(t *testing.T) {
	cfg := testConfig(t)
	env := testEnv(t)
	simTarget, _ := ForName("aarch64")

	// Build: FullEnv (ReplaceEnv=true), NO FORCE_COLOR (overwritten by inner full_env in duct 1.1.2), DupStdio.
	rec := &util.Recorder{}
	if err := simTarget.Build(rec, nil, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, NewBuildConfig(), "arm64"); err != nil {
		t.Fatal(err)
	}
	calls := rec.Calls()
	if len(calls) != 1 || calls[0].Operation != "start" {
		t.Fatalf("expected Build to use Start+Wait, got %d calls", len(calls))
	}
	bc := calls[0].Command
	if !bc.ReplaceEnv || bc.Stdin != util.Duplicate || bc.Stdout != util.Duplicate || bc.Stderr != util.Duplicate {
		t.Fatalf("expected FullEnv+DupStdio on Build (replace=%v in=%v out=%v err=%v)", bc.ReplaceEnv, bc.Stdin, bc.Stdout, bc.Stderr)
	}
	if _, hasFC := bc.Env["FORCE_COLOR"]; hasFC {
		t.Fatalf("FORCE_COLOR must NOT be set on Build (overwritten by inner full_env in duct 1.1.2)")
	}
	if events := rec.Events(); len(events) != 1 || events[0].Operation != "wait" {
		t.Fatalf("expected wait event on Build handle, got %+v", events)
	}

	// Build spawn failure vs nonzero exit wait failure have distinct error contexts.
	recSpawn := &util.Recorder{Respond: func(util.Invocation) util.Response {
		return util.Response{StartErr: errors.New("no such file")}
	}}
	if err := simTarget.Build(recSpawn, nil, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, NewBuildConfig(), "arm64"); err == nil || !strings.Contains(err.Error(), "failed to execute xcodebuild") {
		t.Fatalf("expected spawn error context, got %v", err)
	}
	recWait := &util.Recorder{Respond: func(util.Invocation) util.Response {
		return util.Response{Output: util.CommandOutput{ExitCode: 65}}
	}}
	if err := simTarget.Build(recWait, nil, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, NewBuildConfig(), "arm64"); err == nil || !strings.Contains(err.Error(), "failed to build with xcodebuild") {
		t.Fatalf("expected wait error context, got %v", err)
	}

	// Archive and Export: FullEnv (ReplaceEnv=true) + DupStdio via Start+Wait.
	recAE := &util.Recorder{}
	if err := simTarget.Archive(recAE, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, nil, NewArchiveConfig(), "arm64"); err != nil {
		t.Fatal(err)
	}
	if err := simTarget.Export(recAE, cfg, env, cm.NoiseLevelPolite, NewExportConfig()); err != nil {
		t.Fatal(err)
	}
	for _, inv := range recAE.Calls() {
		if inv.Operation != "start" || !inv.Command.ReplaceEnv || inv.Command.Stdout != util.Duplicate || inv.Command.Stderr != util.Duplicate {
			t.Fatalf("expected start+FullEnv+DupStdio on Archive/Export, op=%s replace=%v out=%v err=%v", inv.Operation, inv.Command.ReplaceEnv, inv.Command.Stdout, inv.Command.Stderr)
		}
	}

	// ListDestinations captures stdout only (stderr remains Inherit).
	recDest := &util.Recorder{}
	if _, err := ListDestinations(recDest, "ws", "scheme"); err != nil {
		t.Fatal(err)
	}
	dc := recDest.Calls()[0].Command
	if dc.ReplaceEnv || dc.Stdout != util.Capture || dc.Stderr != util.Inherit {
		t.Fatalf("expected AddEnv + stdout-only capture on ListDestinations (replace=%v out=%v err=%v)", dc.ReplaceEnv, dc.Stdout, dc.Stderr)
	}

	// RunPod inherits stdio (AddEnv, not captured).
	recPod := &util.Recorder{}
	if err := RunPod(recPod, cfg, []string{"install"}); err != nil {
		t.Fatal(err)
	}
	pc := recPod.Calls()[0].Command
	if pc.ReplaceEnv || pc.Stdin != util.Inherit || pc.Stdout != util.Inherit || pc.Stderr != util.Inherit {
		t.Fatalf("expected AddEnv + Inherit stdio on RunPod (replace=%v in=%v out=%v err=%v)", pc.ReplaceEnv, pc.Stdin, pc.Stdout, pc.Stderr)
	}
}

func TestParseSDKSettingsVersionEdgeCases(t *testing.T) {
	// OpenStep dictionary (case 240).
	ver, err := ParseSDKSettingsVersion([]byte(`{Version = "17.2";}`))
	if err != nil || ver != "17.2" {
		t.Fatalf("openstep = (%q, %v)", ver, err)
	}
	// XML trailing garbage (case 241).
	if _, err := ParseSDKSettingsVersion([]byte(`<plist><dict><key>Version</key><string>17.2</string></dict></plist>oops`)); err == nil {
		t.Fatal("expected error for trailing XML garbage")
	} else if se, ok := err.(*SdkError); !ok || se.Kind != SdkErrParseSdkSettings {
		t.Fatalf("expected SdkErrParseSdkSettings, got %v", err)
	}
	// XML root array containing dict with Version (cases 243, 245).
	arrXML := []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><array><dict><key>Version</key><string>17.2</string></dict></array></plist>`)
	if _, err := ParseSDKSettingsVersion(arrXML); err == nil {
		t.Fatal("expected missing error for root array XML")
	} else if se, ok := err.(*SdkError); !ok || se.Kind != SdkErrMissingSdkVersion {
		t.Fatalf("expected SdkErrMissingSdkVersion, got %v", err)
	}
	// Corrupt binary plist redirecting value ref to root (cycle, case 219/222).
	cyc := []byte{98, 112, 108, 105, 115, 116, 48, 48, 210, 1, 2, 0, 6, 85, 79, 116, 104, 101, 114, 87, 86, 101, 114, 115, 105, 111, 110, 162, 4, 5, 16, 1, 16, 2, 84, 49, 55, 46, 50, 8, 13, 19, 27, 30, 32, 34, 0, 0, 0, 0, 0, 0, 1, 1, 0, 0, 0, 0, 0, 0, 0, 7, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 39}
	if _, err := ParseSDKSettingsVersion(cyc); err == nil {
		t.Fatal("expected error for cyclic bplist")
	}
	// Strict XML scalar validation on unused keys, OpenStep delimiters/trailing events, and binary null/fill/set markers.
	for _, badXML := range []string{
		`<plist><dict><key>Version</key><string>17</string><key>X</key><date>bad</date></dict></plist>`,
		`<plist><dict><key>Version</key><string>17</string><key>X</key><real>bad</real></dict></plist>`,
		`<plist><dict><key>Version</key><string>17</string><key>X</key><integer>abc</integer></dict></plist>`,
		`<plist><dict><key>Version</key><string>17</string><key>X</key><data>??</data></dict></plist>`,
		`<plist><dict><key>Version</key><string>17</string><key>X</key><true>bad</true></dict></plist>`,
		`<plist><dict><key>Version</key><string>17</string><key>X</key><false>x</false></dict></plist>`,
	} {
		if _, err := ParseSDKSettingsVersion([]byte(badXML)); err == nil {
			t.Fatalf("expected parse error for %s", badXML)
		} else if se, ok := err.(*SdkError); !ok || se.Kind != SdkErrParseSdkSettings {
			t.Fatalf("expected SdkErrParseSdkSettings for %s, got %v", badXML, err)
		}
	}
	if ver, err := ParseSDKSettingsVersion([]byte(`<plist><dict><key>Version</key><string>17</string><key>X</key><real>1e309</real></dict></plist>`)); err != nil || ver != "17" {
		t.Fatalf("real overflow 1e309 = (%q, %v), want (17, nil)", ver, err)
	}
	if _, err := ParseSDKSettingsVersion([]byte(`{Version="17.3";}`)); err == nil {
		t.Fatal("expected parse error for compact OpenStep {Version=\"17.3\";}")
	}
	if _, err := ParseSDKSettingsVersion([]byte(`{Version="17"; Junk={X=1;};}`)); err == nil {
		t.Fatal("expected parse error for OpenStep trailing }")
	}
	if ver, err := ParseSDKSettingsVersion([]byte(`{Version = "17.2";}`)); err != nil || ver != "17.2" {
		t.Fatalf("spaced OpenStep = (%q, %v), want (17.2, nil)", ver, err)
	}
	for _, marker := range []byte{0x00, 0x0F, 0xC0} {
		b := []byte{
			'b', 'p', 'l', 'i', 's', 't', '0', '0',
			marker,
			8,
			0, 0, 0, 0, 0, 0, 1, 1,
			0, 0, 0, 0, 0, 0, 0, 1,
			0, 0, 0, 0, 0, 0, 0, 0,
			0, 0, 0, 0, 0, 0, 0, 9,
		}
		if _, err := ParseSDKSettingsVersion(b); err == nil {
			t.Fatalf("expected parse error for binary plist root marker 0x%02x", marker)
		} else if se, ok := err.(*SdkError); !ok || se.Kind != SdkErrParseSdkSettings {
			t.Fatalf("expected SdkErrParseSdkSettings for marker 0x%02x, got %v", marker, err)
		}
	}
	// Strict runtimes: valid row followed by {} must fail.
	x86, _ := ForName("x86_64")
	rBadRT := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "xcode-select" {
			return util.CommandOutput{Stdout: []byte("/Applications/Xcode.app/Contents/Developer\n")}, nil
		}
		return util.CommandOutput{Stdout: []byte(`{"runtimes":[{"isAvailable":true,"version":"17.3"},{}]}`)}, nil
	}}
	if err := x86.ValidateSDKWithReader(rBadRT, func(string) ([]byte, error) {
		return []byte(`<plist><dict><key>Version</key><string>17.2</string></dict></plist>`), nil
	}); err == nil {
		t.Fatal("expected runtime parse error for empty object")
	} else if se, ok := err.(*SdkError); !ok || se.Kind != SdkErrParseRuntimes {
		t.Fatalf("expected SdkErrParseRuntimes, got %v", err)
	}
}

func TestMinXcodeVersionAndSDKValidation(t *testing.T) {
	x86, _ := ForName("x86_64")
	rLow := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte("Version: 10.3\n")}, nil
	}}
	if err := x86.MinXcodeVersionSatisfied(rLow); err == nil || !strings.Contains(err.Error(), "you need") && !strings.Contains(err.Error(), "Xcode 11.0; you have Xcode 10.3.") {
		t.Fatalf("low xcode err = %v", err)
	}
	rOK := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte("Version: 11.0\n")}, nil
	}}
	if err := x86.MinXcodeVersionSatisfied(rOK); err != nil {
		t.Fatalf("11.0 should pass: %v", err)
	}
	if err := DefaultTarget().MinXcodeVersionSatisfied(rLow); err != nil {
		t.Fatalf("aarch64 has no min xcode requirement: %v", err)
	}

	plistXML := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CanonicalName</key><string>iphonesimulator17.2</string><key>Version</key><string>17.2</string></dict></plist>`)
	ver, err := ParseSDKSettingsVersion(plistXML)
	if err != nil || ver != "17.2" {
		t.Fatalf("ParseSDKSettingsVersion = (%q, %v)", ver, err)
	}
	if _, err := ParseSDKSettingsVersion([]byte(`<plist><dict><key>Other</key><string>1</string></dict></plist>`)); err == nil || err.Error() != "SDKSettings.plist missing Version" {
		t.Fatalf("missing version err = %v", err)
	}

	rSim := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "xcode-select" {
			return util.CommandOutput{Stdout: []byte("/Applications/Xcode.app/Contents/Developer\n")}, nil
		}
		return util.CommandOutput{Stdout: []byte(`{"runtimes":[{"isAvailable":true,"version":"17.5"},{"isAvailable":false,"version":"18.0"}]}`)}, nil
	}}
	if err := x86.ValidateSDKWithReader(rSim, func(string) ([]byte, error) { return plistXML, nil }); err != nil {
		t.Fatalf("ValidateSDKWithReader ok failed: %v", err)
	}
	rNoSim := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "xcode-select" {
			return util.CommandOutput{Stdout: []byte("/Applications/Xcode.app/Contents/Developer\n")}, nil
		}
		return util.CommandOutput{Stdout: []byte(`{"runtimes":[{"isAvailable":true,"version":"16.4"}]}`)}, nil
	}}
	if err := x86.ValidateSDKWithReader(rNoSim, func(string) ([]byte, error) { return plistXML, nil }); err == nil || !strings.Contains(err.Error(), "Xcode Simulator SDK 17.2 is not installed") {
		t.Fatalf("missing runtime err = %v", err)
	}
	rUnavailable := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "xcode-select" {
			return util.CommandOutput{Stdout: []byte("/Applications/Xcode.app/Contents/Developer\n")}, nil
		}
		return util.CommandOutput{Stdout: []byte(`{"runtimes":[{"isAvailable":false,"version":"17.2"}]}`)}, nil
	}}
	if err := x86.ValidateSDKWithReader(rUnavailable, func(string) ([]byte, error) { return plistXML, nil }); err == nil || !strings.Contains(err.Error(), "Xcode Simulator SDK 17.2 is not installed") {
		t.Fatalf("unavailable matching runtime err = %v", err)
	}
	// iphoneos skips SDK validation entirely
	if err := DefaultTarget().ValidateSDKWithReader(rNoSim, nil); err != nil {
		t.Fatalf("iphoneos should skip ValidateSDK: %v", err)
	}
}

func TestXcodebuildArgsBuildArchiveExport(t *testing.T) {
	cfg := testConfig(t)
	env := testEnv(t)
	target := DefaultTarget()
	creds := AuthCredentials{KeyID: "KEY123", KeyPath: "/keys/fake.p8", KeyIssuerID: "ISS456"}

	bc := NewBuildConfig().SkipCodesign().AllowProvisioningUpdates().AuthenticationCredentials(creds)
	dev := device.NewDevice("DEV-1", "Example Phone", "iPhone", target.TargetInfo(), device.DeviceKindDeviceCtlDevice)
	args := target.BuildArgs(&dev, cfg, cm.ProfileRelease, bc, "arm64", "")
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"CODE_SIGNING_REQUIRED=NO",
		"-allowProvisioningUpdates",
		"-authenticationKeyID KEY123",
		"-authenticationKeyPath /keys/fake.p8",
		"-authenticationKeyIssuerID ISS456",
		"-destination id=DEV-1",
		"-scheme demo_app_iOS",
		"-sdk iphoneos",
		"-configuration release",
		"build",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("BuildArgs missing %q in %q", want, joined)
		}
	}

	// Archive omits .xcarchive; Export includes .xcarchive (upstream quirk).
	archArgs := target.ArchiveArgs(cfg, cm.NoiseLevelPolite, cm.ProfileDebug, NewArchiveConfig(), "arm64", "")
	if !strings.Contains(strings.Join(archArgs, " "), "-quiet") || strings.Contains(strings.Join(archArgs, " "), ".xcarchive") {
		t.Fatalf("unexpected ArchiveArgs: %v", archArgs)
	}
	expArgs := target.ExportArgs(cfg, cm.NoiseLevelFranklyQuitePedantic, NewExportConfig())
	expJoined := strings.Join(expArgs, " ")
	if strings.Contains(expJoined, "-quiet") || !strings.Contains(expJoined, "demo_app_iOS.xcarchive") {
		t.Fatalf("unexpected ExportArgs: %v", expArgs)
	}

	// Intel simulator forces ARCHS=x86_64 and picks highest-OS simulator destination.
	x86, _ := ForName("x86_64")
	destOut := `Available destinations for the "demo_app_iOS" scheme:
		{ platform:iOS Simulator, arch:x86_64, id:SIM-1, OS:16.4, name:iPhone 14 }
		{ platform:iOS Simulator, arch:x86_64, id:SIM-2, OS:17.2, name:iPhone 15 }
		{ platform:macOS, arch:x86_64, id:MAC-1, name:My Mac }`
	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		switch cmd.Program {
		case "xcode-select":
			return util.CommandOutput{Stdout: []byte("/Applications/Xcode.app/Contents/Developer\n")}, nil
		case "xcrun":
			return util.CommandOutput{Stdout: []byte(`{"runtimes":[{"isAvailable":true,"version":"17.2"}]}`)}, nil
		case "xcodebuild":
			if len(cmd.Args) >= 3 && cmd.Args[2] == "-showdestinations" {
				return util.CommandOutput{Stdout: []byte(destOut)}, nil
			}
			return util.CommandOutput{}, nil
		default:
			return util.CommandOutput{}, nil
		}
	}}
	plistXML := []byte(`<plist><dict><key>Version</key><string>17.2</string></dict></plist>`)
	if err := x86.BuildWithReader(r, func(string) ([]byte, error) { return plistXML, nil }, nil, cfg, env, cm.ProfileDebug, NewBuildConfig(), "amd64"); err != nil {
		t.Fatal(err)
	}
	last := r.calls[len(r.calls)-1]
	lastJoined := strings.Join(last.Argv(), " ")
	if len(last.Args) != 0 {
		t.Fatalf("expected xcodebuild args in BeforeSpawn (empty Cmd.Args), got %v", last.Args)
	}
	if !strings.Contains(lastJoined, "platform=iOS Simulator,name=iPhone 15") || !strings.Contains(lastJoined, "ARCHS=x86_64") || !last.ReplaceEnv || last.Stdout != util.Duplicate || last.Stderr != util.Duplicate {
		t.Fatalf("unexpected intel sim build call: %+v", last)
	}
	if _, hasFC := last.Env["FORCE_COLOR"]; hasFC {
		t.Fatalf("FORCE_COLOR must not be set on Build (overwritten by inner full_env in duct 1.1.2)")
	}

	// Failed Build/Archive/Export with credentials must print only ["xcodebuild"] exited with code 37.
	failCreds := AuthCredentials{KeyID: "TESTKEYID99", KeyPath: "/tmp/synthetic-key.p8", KeyIssuerID: "TESTISSUER88"}
	rFail := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "xcodebuild" {
			return util.CommandOutput{ExitCode: 37}, nil
		}
		return util.CommandOutput{}, nil
	}}
	failBC := NewBuildConfig().AllowProvisioningUpdates().AuthenticationCredentials(failCreds)
	err := target.BuildWithReader(rFail, nil, &dev, cfg, env, cm.ProfileRelease, failBC, "arm64")
	if err == nil {
		t.Fatal("expected exit 37 error from Build")
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, `command ["xcodebuild"] exited with code 37`) {
		t.Fatalf("unexpected Build error format: %s", errMsg)
	}
	for _, secret := range []string{"TESTKEYID99", "synthetic-key.p8", "TESTISSUER88", cfg.ProjectDir()} {
		if strings.Contains(errMsg, secret) {
			t.Fatalf("Build error disclosed %q: %s", secret, errMsg)
		}
	}
	gotArgv := strings.Join(rFail.calls[len(rFail.calls)-1].Argv(), " ")
	for _, want := range []string{"TESTKEYID99", "synthetic-key.p8", "TESTISSUER88"} {
		if !strings.Contains(gotArgv, want) {
			t.Fatalf("child argv missing %q: %s", want, gotArgv)
		}
	}
}

func TestGenProjectAndDestinationsAndCLIHelpers(t *testing.T) {
	cfg := testConfig(t)
	tplDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tplDir, "project.yml.hbs"), []byte("sim={{ios-sim-arch}}\nmacos={{macos-arch}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.App().AssetDir(), 0o755); err != nil {
		t.Fatal(err)
	}

	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		if cmd.Program == "which" {
			return util.CommandOutput{ExitCode: 0}, nil
		}
		if cmd.Program == "gem" {
			return util.CommandOutput{Stdout: []byte("")}, nil
		}
		if cmd.Program == "brew" && len(cmd.Args) > 0 && cmd.Args[0] == "outdated" {
			return util.CommandOutput{Stdout: []byte(`{"formulae":[]}`)}, nil
		}
		return util.CommandOutput{}, nil
	}}

	meta := config.DefaultMetadata()
	podVer := "1.0"
	meta.IOS.Pods = []util.Pod{{Name: "ExamplePod", Version: &podVer}}
	var out bytes.Buffer
	wildWest, err := templating.NewFilter(cfg.App().RootDir(), true, false)
	if err != nil {
		t.Fatal(err)
	}
	err = Gen(GenOptions{
		Config:             cfg,
		Metadata:           &meta,
		TemplateDir:        tplDir,
		Bike:               bicycle.New(nil, nil, nil),
		Runner:             r,
		Wrapper:            util.DefaultTextWrapper(),
		Out:                &out,
		ErrOut:             &out,
		GOOS:               "darwin",
		GOARCH:             "arm64",
		DeviceCtlAvailable: true,
		NonInteractive:     true,
		SkipDevTools:       true,
		SkipTargetsInstall: true,
		Filter:             wildWest,
	})
	if err != nil {
		t.Fatalf("Gen error: %v", err)
	}
	rendered, err := os.ReadFile(filepath.Join(cfg.ProjectDir(), "project.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rendered), "sim=aarch64-apple-ios-sim") || !strings.Contains(string(rendered), "macos=aarch64-apple-darwin") {
		t.Fatalf("unexpected rendered project.yml: %s", string(rendered))
	}
	sawXcodegen, sawPod := false, false
	for _, c := range r.calls {
		if c.Program == "xcodegen" {
			sawXcodegen = true
			if c.Stdout != util.Inherit || c.Stderr != util.Inherit {
				t.Fatalf("expected xcodegen Inherit stdio, got %+v", c)
			}
			hasNoEnv := false
			for _, a := range c.Args {
				if a == "--no-env" {
					hasNoEnv = true
				}
			}
			if !hasNoEnv {
				t.Fatalf("expected xcodegen --no-env arg, got %+v", c.Args)
			}
		}
		if c.Program == "pod" && c.Args[0] == "install" {
			sawPod = true
		}
	}
	if !sawXcodegen || !sawPod {
		t.Fatalf("expected xcodegen and pod install calls: %+v", r.calls)
	}

	// CLI helpers & quirks
	if !MacOSFromPlatform("macOS") || MacOSFromPlatform("iOS") {
		t.Fatal("MacOSFromPlatform mismatch")
	}
	if ProfileFromConfiguration("release") != cm.ProfileRelease || ProfileFromConfiguration("Debug") != cm.ProfileDebug {
		t.Fatal("ProfileFromConfiguration mismatch")
	}
	unsupported := (&CLIError{Kind: CLIErrUnsupported}).Report()
	if !strings.Contains(unsupported.Details, "support Android") {
		t.Fatalf("expected upstream copy-paste quirk in CLIErrUnsupported, got %+v", unsupported)
	}

	// BuildXcodeScriptEnv (including CFLAGS_/CXXFLAGS_ quirk and preserved `..` components).
	base := t.TempDir()
	sdkRoot := filepath.Join(base, "Platforms/iPhoneOS.platform/Developer/SDKs/iPhoneOS.sdk")
	macosSDK := filepath.Join(base, "Platforms/MacOSX.platform/Developer/SDKs/MacOSX.sdk")
	if err := os.MkdirAll(filepath.Join(sdkRoot, "usr/include"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(macosSDK, 0o755); err != nil {
		t.Fatal(err)
	}
	_, arches, envs, err := BuildXcodeScriptEnv(XcodeScriptArgs{
		Platform: "iOS Simulator",
		SDKRoot:  sdkRoot,
		Arches:   []string{"arm64", "x86_64"},
	}, "arm64")
	if err != nil || len(arches) != 1 || arches[0] != "arm64" {
		t.Fatalf("BuildXcodeScriptEnv simulator = (%v, %v)", arches, err)
	}
	if _, hasCXX := envs[0]["CXXFLAGS_aarch64_apple_ios_sim"]; hasCXX {
		t.Fatalf("expected upstream quirk omitting CXXFLAGS_aarch64_apple_ios_sim, got %+v", envs[0])
	}
	if _, hasC := envs[0]["CFLAGS_aarch64_apple_ios_sim"]; !hasC {
		t.Fatalf("expected CFLAGS_aarch64_apple_ios_sim, got %+v", envs[0])
	}
	if macFlags, hasMac := envs[0]["MAC_FLAGS"]; !hasMac || !strings.Contains(macFlags, "../../../../MacOSX.platform/Developer/SDKs/MacOSX.sdk") {
		t.Fatalf("expected MAC_FLAGS preserving parent components, got %+v", envs[0])
	}
}

// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package doctor

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/cargomobile2/doctor/section"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

type fakeRunner struct {
	calls []util.Command
	fn    func(util.Command) (util.CommandOutput, error)
}

func (f *fakeRunner) Run(cmd util.Command) (util.CommandOutput, error) {
	f.calls = append(f.calls, cmd)
	if f.fn != nil {
		out, err := f.fn(cmd)
		return util.CheckExitCode(cmd, out, err)
	}
	return util.CommandOutput{}, nil
}

func TestDoctorExecAndSections(t *testing.T) {
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		if c.Program == "ios-deploy" {
			return util.CommandOutput{Stdout: []byte("1.12.2\n")}, nil
		}
		if c.Program == "xcodegen" {
			return util.CommandOutput{Stdout: []byte("Version: 2.42.0\n")}, nil
		}
		return util.CommandOutput{}, errors.New("unexpected")
	}}
	var buf bytes.Buffer
	err := Exec(util.TextWrapper{Width: 80}, &buf, Hooks{
		InstallDir: t.TempDir(),
		Home:       "/u/me",
		GOOS:       "darwin",
		OSInfo:     func() (string, string, error) { return "macOS", "15.2", nil },
		Runner:     r,
		AppleStatus: &section.AppleStatus{
			XcodeMajor:   16,
			XcodeMinor:   2,
			DeveloperDir: "/Applications/Xcode.app/Contents/Developer",
			Teams:        []string{"Acme (TEAM123)"},
		},
		AndroidStatus: &section.AndroidStatus{
			AndroidHome: "/u/me/Android/Sdk",
			SDKVersion:  "35",
			NDKHome:     "/u/me/Android/Sdk/ndk/27",
			NDKVersion:  "27.0",
		},
		AppleDevices:   func() ([]string, error) { return []string{"iPhone 16"}, nil },
		AndroidDevices: func() ([]string, error) { return nil, errors.New("adb offline") },
	})
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"macOS v15.2",
		"Xcode v16.2",
		"ios-deploy v1.12.2",
		"XcodeGen v2.42.0",
		"Development team: Acme (TEAM123)",
		"SDK v35 installed at \"~/Android/Sdk\"",
		"NDK v27.0 installed at \"~/Android/Sdk/ndk/27\"",
		"iPhone 16",
		"Failed to get Android device list: adb offline",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in doctor output:\n%s", want, out)
		}
	}
	emptySec := section.CheckDeviceList(nil, func() ([]string, error) { return nil, nil })
	if !strings.Contains(emptySec.Format(util.DefaultTextWrapper()), "No connected devices were found") {
		t.Fatalf("expected empty device list fallback, got %q", emptySec.Format(util.DefaultTextWrapper()))
	}
}

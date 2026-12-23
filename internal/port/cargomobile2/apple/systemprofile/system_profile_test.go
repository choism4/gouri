package systemprofile

import (
	"errors"
	"strings"
	"testing"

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

func TestNewDeveloperTools(t *testing.T) {
	r := &fakeRunner{fn: func(cmd util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte("Developer:\n\n    Developer Tools:\n\n      Version: 15.4 (15F31d)\n")}, nil
	}}
	dt, err := NewDeveloperTools(r)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(r.calls) != 1 || r.calls[0].Program != "system_profiler" || len(r.calls[0].Args) != 1 || r.calls[0].Args[0] != "SPDeveloperToolsDataType" {
		t.Fatalf("unexpected command calls: %+v", r.calls)
	}
	if dt.Major != 15 || dt.Minor != 4 {
		t.Fatalf("got (%d, %d), want (15, 4)", dt.Major, dt.Minor)
	}
	if !dt.AtLeast(15, 4) || !dt.AtLeast(15, 0) || !dt.AtLeast(14, 99) || dt.AtLeast(15, 5) || dt.AtLeast(16, 0) {
		t.Fatalf("AtLeast checks failed for %+v", dt)
	}
}

func TestParseDeveloperToolsErrors(t *testing.T) {
	if _, err := ParseDeveloperTools("cmd", ""); err == nil || err.Error() != "Xcode doesn't appear to be installed." {
		t.Fatalf("empty output err = %v", err)
	}
	if _, err := ParseDeveloperTools("cmd", "no version here"); err == nil || !strings.Contains(err.Error(), "failed to match regex") {
		t.Fatalf("no match err = %v", err)
	}
	if _, err := ParseDeveloperTools("cmd", "Version: 99999999999999999999.1"); err == nil || !strings.Contains(err.Error(), "major version") {
		t.Fatalf("overflow major err = %v", err)
	}
	if _, err := ParseDeveloperTools("cmd", "Version: 15.99999999999999999999"); err == nil || !strings.Contains(err.Error(), "minor version") {
		t.Fatalf("overflow minor err = %v", err)
	}
	r := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, errors.New("boom")
	}}
	if _, err := NewDeveloperTools(r); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("runner failure err = %v", err)
	}
	// Trailing CRLF is trimmed (matching duct.read); newline-only -> XcodeNotInstalled; invalid UTF-8 -> SystemProfilerFailed.
	rNL := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte("\n")}, nil
	}}
	if _, err := NewDeveloperTools(rNL); err == nil || err.Error() != "Xcode doesn't appear to be installed." {
		t.Fatalf("newline-only err = %v", err)
	}
	rBadUTF8 := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte{0xff}}, nil
	}}
	if _, err := NewDeveloperTools(rBadUTF8); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("invalid UTF-8 err = %v", err)
	}
	rCRLF := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte("Version: 15.4\r\n")}, nil
	}}
	if dt, err := NewDeveloperTools(rCRLF); err != nil || dt.Major != 15 || dt.Minor != 4 {
		t.Fatalf("CRLF NewDeveloperTools = (%+v, %v)", dt, err)
	}
}

// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package util

import (
	"bytes"
	"errors"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

type fakeRunner struct {
	calls []Command
	fn    func(Command) (CommandOutput, error)
}

func (f *fakeRunner) Run(cmd Command) (CommandOutput, error) {
	f.calls = append(f.calls, cmd)
	if f.fn != nil {
		out, err := f.fn(cmd)
		return CheckExitCode(cmd, out, err)
	}
	return CommandOutput{ExitCode: 0}, nil
}

func TestCommandPresentAndRunAndSearch(t *testing.T) {
	r := &fakeRunner{
		fn: func(c Command) (CommandOutput, error) {
			if c.Program == "which" && len(c.Args) == 1 && c.Args[0] == "my tool" {
				return CommandOutput{Stdout: []byte("/usr/bin/my tool\n"), ExitCode: 0}, nil
			}
			if c.Program == "where.exe" && len(c.Args) == 1 && c.Args[0] == "code" {
				return CommandOutput{ExitCode: 1}, nil
			}
			return CommandOutput{}, errors.New("not found")
		},
	}
	if !CommandPresent(r, "my tool", "linux") {
		t.Fatal("expected my tool present on linux")
	}
	if CommandPresent(r, "code", "windows") {
		t.Fatal("expected code absent on windows")
	}
	// Verify zero shell invocation: program is "which" / "where.exe" directly.
	if r.calls[0].Program != "which" || !reflect.DeepEqual(r.calls[0].Args, []string{"my tool"}) {
		t.Fatalf("unexpected linux lookup: %+v", r.calls[0])
	}
	if r.calls[1].Program != "where.exe" || !reflect.DeepEqual(r.calls[1].Args, []string{"code"}) {
		t.Fatalf("unexpected windows lookup: %+v", r.calls[1])
	}

	re := regexp.MustCompile(`version=(?P<v>\d+\.\d+)`)
	r2 := &fakeRunner{fn: func(Command) (CommandOutput, error) {
		return CommandOutput{Stdout: []byte("noise\nversion=2.3\n")}, nil
	}}
	v, err := RunAndSearch(r2, Command{Program: "tool", Args: []string{"-v"}}, re, func(_ string, caps []string) (string, error) {
		return caps[1], nil
	})
	if err != nil || v != "2.3" {
		t.Fatalf("RunAndSearch = %q err %v", v, err)
	}
	r3 := &fakeRunner{fn: func(Command) (CommandOutput, error) {
		return CommandOutput{Stdout: []byte("unexpected odd output")}, nil
	}}
	if _, err := RunAndSearch(r3, Command{Program: "tool"}, re, func(_ string, _ []string) (string, error) { return "", nil }); err == nil || !strings.Contains(err.Error(), "failed to match regex") {
		t.Fatalf("expected SearchFailed, got %v", err)
	}
}

func TestGradlewCommand(t *testing.T) {
	env := map[string]string{"JAVA_HOME": "/jdk"}
	r := &fakeRunner{fn: func(c Command) (CommandOutput, error) {
		if c.Program == "gradlew" {
			return CommandOutput{ExitCode: 0}, nil
		}
		return CommandOutput{ExitCode: 1}, nil
	}}
	cmd := GradlewCommand(r, "/work/gen/android", env, func(string) bool { return true }, "linux")
	if cmd.Program != "/work/gen/android/gradlew" || !reflect.DeepEqual(cmd.Args, []string{"--project-dir", "/work/gen/android"}) || cmd.Env["JAVA_HOME"] != "/jdk" {
		t.Fatalf("project gradlew = %+v", cmd)
	}
	cmd2 := GradlewCommand(r, "/work/gen/android", env, func(string) bool { return false }, "linux")
	if cmd2.Program != "gradlew" {
		t.Fatalf("PATH gradlew = %+v", cmd2)
	}
	cmd3 := GradlewCommand(r, `C:\work\gen\android`, env, func(string) bool { return false }, "windows")
	if cmd3.Program != "gradle.bat" {
		t.Fatalf("windows fallback gradle = %+v", cmd3)
	}
}

func TestForceSymlinkAndErrors(t *testing.T) {
	r := &fakeRunner{}
	root := t.TempDir()
	src := filepath.Join(root, "src file")
	dst := filepath.Join(root, "dst link")
	if err := ForceSymlink(r, src, dst, TargetFile); err != nil {
		t.Fatal(err)
	}
	want := Command{Program: "ln", Args: []string{"-n", "-s", "-f", src, dst}, InheritStdio: true}
	if !reflect.DeepEqual(r.calls[0], want) {
		t.Fatalf("ln cmd = %+v, want %+v", r.calls[0], want)
	}
	if err := ForceSymlink(r, "", dst, TargetDirectory); err == nil || !strings.Contains(err.Error(), "Neither the source nor target") {
		t.Fatalf("expected missing filename error, got %v", err)
	}
	rErr := &fakeRunner{fn: func(Command) (CommandOutput, error) { return CommandOutput{}, errors.New("denied") }}
	if err := ForceSymlink(rErr, src, dst, TargetFile); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("expected ln error, got %v", err)
	}
}

func TestPrompter(t *testing.T) {
	var out bytes.Buffer
	p := NewPrompter(bytes.NewBufferString("\nmaybe\ny\n\nbad\n9\n1\n"), &out)
	def := "fallback"
	got, err := p.Default("Name", &def)
	if err != nil || got != "fallback" {
		t.Fatalf("Default = %q err %v", got, err)
	}
	yn, err := p.YesNo("Continue?", nil)
	if err != nil || yn != nil {
		t.Fatalf("YesNo invalid = %v err %v", yn, err)
	}
	yn, err = p.YesNo("Continue?", nil)
	if err != nil || yn == nil || !*yn {
		t.Fatalf("YesNo y = %v err %v", yn, err)
	}
	idx, err := p.List("Pick", []string{"a", "b"}, "device", nil, "Choice")
	if err != nil || idx != 1 {
		t.Fatalf("List = %d err %v", idx, err)
	}
}

func TestHomeAndInstallDirForOS(t *testing.T) {
	if got := ExpandHomeForOS("~/foo/bar", "/u/me", "linux"); got != "/u/me/foo/bar" {
		t.Fatalf("ExpandHome = %q", got)
	}
	if got := ContractHomeForOS("/u/me/foo", "/u/me", "linux"); got != "~/foo" {
		t.Fatalf("ContractHome linux = %q", got)
	}
	if got := ContractHomeForOS(`C:\Users\me\foo`, `C:\Users\me`, "windows"); got != `C:\Users\me\foo` {
		t.Fatalf("ContractHome windows = %q", got)
	}
	dir, err := InstallDirForOS(func(k string) (string, bool) {
		if k == "CARGO_HOME" {
			return "/custom", true
		}
		return "", false
	}, "/u/me", "linux")
	if err != nil || dir != "/custom/.cargo-mobile2" {
		t.Fatalf("InstallDir CARGO_HOME = %q err %v", dir, err)
	}
}

func TestReportAndTextWrapper(t *testing.T) {
	w := TextWrapper{Width: 40}
	var stdout, stderr bytes.Buffer
	if err := ReportVictory("Done", "All good").PrintTo(w, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "victory: Done") || stderr.Len() != 0 {
		t.Fatalf("stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	stdout.Reset()
	if err := ReportError("Bad", "Oops").PrintTo(w, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "error: Bad") || stdout.Len() != 0 {
		t.Fatalf("stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

type rawNonZeroRunner struct{ code int }

func (r rawNonZeroRunner) Run(Command) (CommandOutput, error) {
	return CommandOutput{Stdout: []byte("out"), Stderr: []byte("boom"), ExitCode: r.code}, nil
}

func TestRunnerExitCodeContract(t *testing.T) {
	cmd := Command{Program: "git", Args: []string{"init"}}
	out, err := RunCommand(rawNonZeroRunner{code: 128}, cmd)
	if err == nil {
		t.Fatal("expected *ExitError on exit 128 with nil runner error")
	}
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected *ExitError, got %T: %v", err, err)
	}
	if exitErr.ExitCode != 128 || string(exitErr.Output.Stdout) != "out" || string(exitErr.Output.Stderr) != "boom" || exitErr.Command.Program != "git" {
		t.Fatalf("unexpected ExitError: %+v", exitErr)
	}
	if out.ExitCode != 128 {
		t.Fatalf("output lost: %+v", out)
	}
	// NewRunnerFunc also enforces CheckExitCode.
	rf := NewRunnerFunc(func(Command) (CommandOutput, error) {
		return CommandOutput{ExitCode: 2}, nil
	})
	if _, err := rf.Run(cmd); !errors.As(err, &exitErr) || exitErr.ExitCode != 2 {
		t.Fatalf("NewRunnerFunc err = %v", err)
	}
	// ForceSymlink fails when runner returns exit 128 with nil err.
	if err := ForceSymlink(rawNonZeroRunner{code: 128}, filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b"), TargetFile); err == nil {
		t.Fatal("ForceSymlink must fail on exit 128")
	}
	// GradlewCommand sets InheritStdio: true.
	gw := GradlewCommand(&fakeRunner{}, "/work/gen/android", nil, func(string) bool { return true }, "linux")
	if !gw.InheritStdio {
		t.Fatalf("GradlewCommand must set InheritStdio: true, got %+v", gw)
	}
}

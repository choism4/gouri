// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package util

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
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
			if c.Program == "sh" && len(c.Args) == 4 && c.Args[3] == "my tool" {
				return CommandOutput{Stdout: []byte("/usr/bin/my tool\n"), ExitCode: 0}, nil
			}
			if c.Program == "command" && len(c.Args) == 2 && c.Args[0] == "-v" && c.Args[1] == "xcodebuild" {
				return CommandOutput{Stdout: []byte("/usr/bin/xcodebuild\n"), ExitCode: 0}, nil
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
	if !CommandPresent(r, "xcodebuild", "darwin") {
		t.Fatal("expected xcodebuild present on darwin")
	}
	if CommandPresent(r, "code", "windows") {
		t.Fatal("expected code absent on windows")
	}
	if r.calls[0].Program != "sh" || !reflect.DeepEqual(r.calls[0].Args, []string{"-c", `command -v "$1"`, "sh", "my tool"}) {
		t.Fatalf("unexpected linux lookup: %+v", r.calls[0])
	}
	if r.calls[1].Program != "command" || !reflect.DeepEqual(r.calls[1].Args, []string{"-v", "xcodebuild"}) || !r.calls[1].InheritStdio {
		t.Fatalf("unexpected darwin lookup: %+v", r.calls[1])
	}
	if r.calls[2].Program != "where.exe" || !reflect.DeepEqual(r.calls[2].Args, []string{"code"}) {
		t.Fatalf("unexpected windows lookup: %+v", r.calls[2])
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
	if cmd2.Program != "gradlew" || cmd2.ReplaceEnv || cmd2.Stdin != Duplicate || cmd2.Stdout != Duplicate || cmd2.Stderr != Duplicate {
		t.Fatalf("PATH gradlew = %+v", cmd2)
	}
	// Verify gradlew -v probe uses inherited env only (AddEnv(nil)) and DupStdio().
	if len(r.calls) == 0 || r.calls[0].Program != "gradlew" || !reflect.DeepEqual(r.calls[0].Args, []string{"-v"}) ||
		r.calls[0].ReplaceEnv || len(r.calls[0].Env) != 0 ||
		r.calls[0].Stdin != Duplicate || r.calls[0].Stdout != Duplicate || r.calls[0].Stderr != Duplicate {
		t.Fatalf("gradlew -v probe cmd = %+v", r.calls)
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
	if err := ForceSymlinkForOS(r, src, dst, TargetFile, "linux"); err != nil {
		t.Fatal(err)
	}
	want := Command{Program: "ln", Args: []string{"-n", "-s", "-f", src, dst}, InheritStdio: true}
	if !reflect.DeepEqual(r.calls[0], want) {
		t.Fatalf("ln cmd = %+v, want %+v", r.calls[0], want)
	}
	if err := ForceSymlinkForOS(r, "", dst, TargetDirectory, "linux"); err == nil || !strings.Contains(err.Error(), "Neither the source nor target") {
		t.Fatalf("expected missing filename error, got %v", err)
	}
	rErr := &fakeRunner{fn: func(Command) (CommandOutput, error) { return CommandOutput{}, errors.New("denied") }}
	if err := ForceSymlinkForOS(rErr, src, dst, TargetFile, "linux"); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("expected ln error, got %v", err)
	}
	// Windows native symlink path replaces an existing dangling symlink and points to src.
	if err := os.WriteFile(src, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "dangling-target"), dst); err == nil {
		if err := ForceSymlinkForOS(nil, src, dst, TargetFile, "windows"); err != nil {
			// Skip only for Windows ERROR_PRIVILEGE_NOT_HELD (1314).
			if runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege") {
				t.Skipf("symlink privilege unavailable on Windows: %v", err)
			}
			t.Fatalf("forceSymlinkNative failed: %v", err)
		}
		target, rerr := os.Readlink(dst)
		if rerr != nil || target != src {
			t.Fatalf("replaced symlink target = %q err=%v, want %q", target, rerr, src)
		}
	} else if runtime.GOOS != "windows" || !strings.Contains(strings.ToLower(err.Error()), "privilege") {
		t.Fatalf("failed to create initial symlink: %v", err)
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
	if !strings.Contains(out.String(), "Not to be pushy, but you need to pick a device.") {
		t.Fatalf("Prompter missing retry message, got %q", out.String())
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
	if got := ReportError("", "").Format(DefaultTextWrapper()); got != "error:\n    \n" {
		t.Fatalf("ReportError empty = %q, want %q", got, "error:\\n    \\n")
	}
	// Invalid UTF-8 bytes must be replaced with U+FFFD and never panic.
	if got := ReportError("m", "error: \xff file").Format(TextWrapper{Width: 80}); !strings.Contains(got, "error: \uFFFD file") {
		t.Fatalf("invalid UTF-8 report = %q", got)
	}
	// Upstream uses WordSplitter::NoHyphenation (never splits at '-').
	if got := (TextWrapper{Width: 10}).Fill("abcd foo-bar"); got != "abcd\nfoo-bar" {
		t.Fatalf("NoHyphenation wrap = %q, want %q", got, "abcd\nfoo-bar")
	}
	// Digit after '/' suppresses break-after (UAX #14 LB25).
	if got := (TextWrapper{Width: 6}).Fill("xx a/1b"); got != "xx\na/1b" {
		t.Fatalf("digit after slash wrap = %q, want %q", got, "xx\na/1b")
	}
	// First-line width uses InitialIndent while subsequent lines use SubsequentIndent.
	if got := (TextWrapper{Width: 10, InitialIndent: ">> ", SubsequentIndent: ".... "}).Fill("aaa bbb ccc ddd"); got != ">> aaa bbb\n.... ccc\n.... ddd" {
		t.Fatalf("initial/subsequent indent wrap = %q", got)
	}
	// CommandPresent on Linux falls back to exec.LookPath when sh returns exec.ErrNotFound.
	binDir := t.TempDir()
	fakeToolName := "gouri-fake-tool-probe"
	if runtime.GOOS == "windows" {
		fakeToolName += ".exe"
	}
	fakeToolPath := filepath.Join(binDir, fakeToolName)
	if err := os.WriteFile(fakeToolPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	rNoSh := &fakeRunner{fn: func(Command) (CommandOutput, error) {
		return CommandOutput{}, &exec.Error{Name: "sh", Err: exec.ErrNotFound}
	}}
	if !CommandPresent(rNoSh, fakeToolName, "linux") {
		t.Fatalf("CommandPresent Linux fallback on exec.ErrNotFound must find %s on PATH", fakeToolName)
	}
	// Short-last-line and OptimalFit gap balance.
	if got := (TextWrapper{Width: 37}).Fill("This is a demo of the short last line penalty."); got != "This is a demo of the short last\nline penalty." {
		t.Fatalf("OptimalFit short last line = %q", got)
	}
	// Overflow penalty vs gap penalty (textwrap optimal_fit doc example: width 53 keeps single line).
	if got := (TextWrapper{Width: 53}).Fill("foo " + strings.Repeat("x", 50)); got != "foo "+strings.Repeat("x", 50) {
		t.Fatalf("OptimalFit overflow tie-break = %q", got)
	}
	// textwrap 0.16.4 behavior: Hangul syllable breaking, slash break-after,
	// OptimalFit short-last-line avoidance, and Report initial indent wrapping.
	if got := (TextWrapper{Width: 8}).Fill("안녕하세요"); got != "안녕하세\n요" {
		t.Fatalf("Hangul wrap = %q, want %q", got, "안녕하세\n요")
	}
	kr := strings.Repeat("한국어 ", 20)
	if got := (TextWrapper{Width: 40}).Fill(kr); !strings.Contains(got, "한국\n어") {
		t.Fatalf("Hangul width 40 should break inside word per UAX #14: %q", got)
	}
	longPath := strings.Repeat("/very/long/path/", 8) + " tail"
	if got := ReportError(longPath, longPath).Format(TextWrapper{Width: 40}); !strings.HasPrefix(got, "error: /very/long/path//very/long/path//\n") {
		t.Fatalf("slash report wrap mismatch: %q", got)
	}
	// Wide chars, preserved spaces/tabs, and long-word breaking.
	if got := (TextWrapper{Width: 80}).Fill("a  b\tc"); got != "a  b\tc" {
		t.Fatalf("Fill preserve spaces/tabs = %q", got)
	}
	if got := (TextWrapper{Width: 80}).Fill("  lead"); got != "  lead" {
		t.Fatalf("Fill preserve lead = %q", got)
	}
	longOut := (TextWrapper{Width: 10}).Fill("abcdefghijklmno")
	if longOut != "abcdefghij\nklmno" {
		t.Fatalf("Fill long word = %q", longOut)
	}
	cjkOut := (TextWrapper{Width: 6}).Fill("한국어한")
	if cjkOut != "한국어\n한" {
		t.Fatalf("Fill CJK = %q", cjkOut)
	}
	// RustDebugQuote escapes combining marks and control chars like Rust {:?}.
	if got := RustDebugQuote("e\u0301\a\u200b"); got != `"e\u{301}\u{7}\u{200b}"` {
		t.Fatalf("RustDebugQuote = %s", got)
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
	// ForceSymlink uses `ln` via Runner on Unix; Windows uses native os.Symlink without an external program.
	if err := ForceSymlinkForOS(rawNonZeroRunner{code: 128}, filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b"), TargetFile, "linux"); err == nil {
		t.Fatal("ForceSymlinkForOS(linux) must fail on exit 128")
	}
	// GradlewCommand uses DupStdio() (duplicated parent streams) with additive env.
	gw := GradlewCommand(&fakeRunner{}, "/work/gen/android", nil, func(string) bool { return true }, "linux")
	if gw.ReplaceEnv || gw.Stdin != Duplicate || gw.Stdout != Duplicate || gw.Stderr != Duplicate {
		t.Fatalf("GradlewCommand must use DupStdio() and AddEnv, got %+v", gw)
	}
}

func TestRustFileNameAndForceSymlinkRelativeRealDirs(t *testing.T) {
	// Rust std::path::Path::file_name() semantics.
	cases := []struct {
		p, goos string
		want    string
		ok      bool
	}{
		{"", "linux", "", false},
		{"/", "linux", "", false},
		{".", "linux", "", false},
		{"..", "linux", "", false},
		{"../", "linux", "", false},
		{"/.", "linux", "", false},
		{"P/src/.", "linux", "src", true},
		{"P/src/..", "linux", "", false},
		{"a/b/", "linux", "b", true},
		{`C:\`, "windows", "", false},
		{`C:\a\..`, "windows", "", false},
		{`C:\a\.`, "windows", "a", true},
	}
	for _, tc := range cases {
		got, ok := RustFileNameForOS(tc.p, tc.goos)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("RustFileNameForOS(%q, %q) = (%q, %v), want (%q, %v)", tc.p, tc.goos, got, ok, tc.want, tc.ok)
		}
	}

	// Real folder test from review-162.md blocker #2:
	// source P/src, target P/src/gen (directory style) must create P/src/gen/src -> ../
	// and MUST keep P/src/gen and its contents intact!
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	genDir := filepath.Join(srcDir, "gen")
	if err := os.MkdirAll(genDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(genDir, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &fakeRunner{}
	sep := string(filepath.Separator)
	err := ForceSymlinkRelativeForOS(r, srcDir, genDir, TargetDirectory, runtime.GOOS)
	if err != nil && !(runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege")) {
		t.Fatal(err)
	}
	if data, rerr := os.ReadFile(sentinel); rerr != nil || string(data) != "precious" {
		t.Fatalf("sentinel file in P/src/gen was destroyed! err=%v data=%q", rerr, string(data))
	}
	wantLink := filepath.Join(genDir, "src")
	if runtime.GOOS != "windows" {
		wantArgs := []string{"-n", "-s", "-f", "../", wantLink}
		if len(r.calls) != 1 || !reflect.DeepEqual(r.calls[0].Args, wantArgs) {
			t.Fatalf("ln calls = %+v, want args %v", r.calls, wantArgs)
		}
	} else if err == nil {
		target, lerr := os.Readlink(wantLink)
		if lerr != nil || target != `..\` {
			t.Fatalf("windows symlink target = %q err=%v, want %q", target, lerr, `..\`)
		}
	}

	// ForceSymlink with source ending in ".." must return MissingFileName error and NOT delete target.
	if err := ForceSymlinkForOS(r, srcDir+sep+"..", genDir, TargetDirectory, runtime.GOOS); err == nil || !strings.Contains(err.Error(), "Neither the source nor target") {
		t.Fatalf("expected MissingFileName for '..', got %v", err)
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("sentinel deleted after '..' error: %v", err)
	}

	// Source ending in "/." inside a real dir (P/src/.) is accepted upstream; bare "/." is refused.
	if err := ForceSymlinkForOS(r, srcDir+sep+".", genDir, TargetDirectory, runtime.GOOS); err != nil {
		if !(runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege")) {
			t.Fatalf("P/src/. should be accepted, got %v", err)
		}
	}
	if err := ForceSymlinkForOS(r, "/.", genDir, TargetDirectory, "linux"); err == nil {
		t.Fatal("bare '/.' must be refused")
	}
	if err := ForceSymlinkForOS(r, `\.`, genDir, TargetDirectory, "windows"); err == nil {
		t.Fatal(`bare '\.' must be refused on windows`)
	}

	// Native os.Symlink path (used on Windows, pure Go, zero cgo).
	nativeDst := filepath.Join(root, "native_link")
	if err := forceSymlinkNative(sentinel, nativeDst, TargetFile, runtime.GOOS); err != nil {
		if !(runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege")) {
			t.Fatal(err)
		}
	} else if target, rerr := os.Readlink(nativeDst); rerr != nil || target != sentinel {
		t.Fatalf("native symlink target = %q err %v", target, rerr)
	}
	// OpenInEditor delegates to provided opener.
	var opened string
	if err := OpenInEditor("/proj", func(p string) error { opened = p; return nil }); err != nil || opened != "/proj" {
		t.Fatalf("OpenInEditor = %q err %v", opened, err)
	}
	if err := OpenInEditor("/proj", nil); err == nil {
		t.Fatal("OpenInEditor nil opener must fail")
	}

	// ClobberFileOnly passes -f; ClobberFileOrDirectory removes existing dir at TargetOverride only.
	rClob := &fakeRunner{}
	callFO, err := NewLinkCallForOS(LinkSymbolic, ClobberFileOnly, sentinel, filepath.Join(root, "fo_dst"), TargetFile, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if err := callFO.Exec(rClob); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rClob.calls[0].Args, []string{"-n", "-s", "-f", sentinel, filepath.Join(root, "fo_dst")}) {
		t.Fatalf("ClobberFileOnly args = %v", rClob.calls[0].Args)
	}
	existingChild := filepath.Join(genDir, "src")
	_ = os.Remove(existingChild)
	if err := os.MkdirAll(existingChild, 0o755); err != nil {
		t.Fatal(err)
	}
	dirMarker := filepath.Join(existingChild, "old_dir_marker")
	if err := os.WriteFile(dirMarker, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ForceSymlinkForOS(rClob, srcDir, genDir, TargetDirectory, runtime.GOOS); err != nil {
		if !(runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege")) {
			t.Fatal(err)
		}
	} else if runtime.GOOS == "windows" {
		if fi, lerr := os.Lstat(existingChild); lerr != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("expected existing dir at TargetOverride to be replaced by symlink, stat=%v err=%v", fi, lerr)
		}
	} else {
		if _, err := os.Stat(existingChild); !os.IsNotExist(err) {
			t.Fatalf("expected existing dir at TargetOverride to be removed")
		}
	}
	if _, err := os.Stat(dirMarker); !os.IsNotExist(err) {
		t.Fatalf("expected old_dir_marker inside replaced TargetOverride to be removed")
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("parent sentinel must remain untouched: %v", err)
	}
}

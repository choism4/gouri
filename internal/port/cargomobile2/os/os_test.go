// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package osutil

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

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

// Carried over from cargo-mobile2 0.22.5, src/os/linux/xdg.rs tests.
func TestParseXDGCommandUpstream(t *testing.T) {
	if got, want := ParseXDGCommand(`simple.sh %u`, "~/myfolder/src", "", ""), []string{"simple.sh", "~/myfolder/src"}; !reflect.DeepEqual(got, want) {
		t.Errorf("simple: got %#v, want %#v", got, want)
	}
	if got, want := ParseXDGCommand(`simple.sh "%u" "single 'quotes' inside" 'double "quotes" inside' \"not quoted\"`, "~/my folder/src", "", ""),
		[]string{"simple.sh", "~/my folder/src", "single 'quotes' inside", `double "quotes" inside`, `"not`, `quoted"`}; !reflect.DeepEqual(got, want) {
		t.Errorf("quotes: got %#v, want %#v", got, want)
	}
	if got, want := ParseXDGCommand(`cargo run -- these are separated these\ are\ together "This is a dollar sign: \\$" %u \\ \$ \`+"`", "filename.txt", "", ""),
		[]string{"cargo", "run", "--", "these", "are", "separated", "these are together", "This is a dollar sign: $", "filename.txt", `\`, "$", "`"}; !reflect.DeepEqual(got, want) {
		t.Errorf("escape: got %#v, want %#v", got, want)
	}
	if got, want := ParseXDGCommand(`test_command --flag %u --another "thing \\\\" %i %% %k My\ Work\ Place`, "/my/file/folder/file.rs", "/foo/bar/something/myicon.xpg", "/foo/bar/applications/test.desktop"),
		[]string{"test_command", "--flag", "/my/file/folder/file.rs", "--another", `thing \`, "/foo/bar/something/myicon.xpg", "%", "/foo/bar/applications/test.desktop", "My Work Place"}; !reflect.DeepEqual(got, want) {
		t.Errorf("complex: got %#v, want %#v", got, want)
	}
}

func TestOSInfoAndCommands(t *testing.T) {
	info, err := ParseOSRelease("/etc/os-release", "NAME=\"Ubuntu\"\nVERSION=\"24.04 LTS\"\n")
	if err != nil || info.Name != "Ubuntu" || info.Version != "24.04 LTS" {
		t.Fatalf("ParseOSRelease = %+v err %v", info, err)
	}
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		if c.Program == "system_profiler" {
			return util.CommandOutput{Stdout: []byte("System Version: macOS 15.2 (24C101)\n")}, nil
		}
		if c.Program == "xdg-mime" {
			return util.CommandOutput{Stdout: []byte("code.desktop\n")}, nil
		}
		return util.CommandOutput{}, nil
	}}
	mi, err := CheckMacOSInfo(r)
	if err != nil || mi.Name != "macOS" || mi.Version != "15.2 (24C101)" {
		t.Fatalf("CheckMacOSInfo = %+v err %v", mi, err)
	}
	if entry, ok := QueryMimeEntry(r, "text/rust"); !ok || entry != "code.desktop" {
		t.Fatalf("QueryMimeEntry = %q ok=%v", entry, ok)
	}
	if err := MacOSOpenFileWith(r, "Xcode", "/proj/App.xcodeproj", map[string]string{"K": "V"}, "/Applications/Xcode.app/Contents/Developer"); err != nil {
		t.Fatal(err)
	}
	last := r.calls[len(r.calls)-1]
	if last.Program != "open" || !reflect.DeepEqual(last.Args, []string{"-a", "/Applications/Xcode.app", "/proj/App.xcodeproj"}) || !last.Detach || last.Env["K"] != "V" {
		t.Fatalf("MacOSOpenFileWith cmd = %+v", last)
	}

	// Linux XDG desktop entry lookup + DetectEditor + OpenFileWith.
	dataHome := t.TempDir()
	appsDir := filepath.Join(dataHome, "applications")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	desktop := "[Desktop Entry]\nName=Android Studio\nExec=studio.sh %f\nIcon=studio\n"
	if err := os.WriteFile(filepath.Join(appsDir, "code.desktop"), []byte(desktop), 0o644); err != nil {
		t.Fatal(err)
	}
	envLookup := func(k string) (string, bool) {
		if k == "XDG_DATA_HOME" {
			return dataHome, true
		}
		return "", false
	}
	app, err := LinuxDetectEditor(r, envLookup, "/home/u")
	if err != nil || app.ExecCommand != "studio.sh %f" {
		t.Fatalf("LinuxDetectEditor = %+v err %v", app, err)
	}
	if err := app.OpenFile(r, "/proj"); err != nil {
		t.Fatal(err)
	}
	if got := r.calls[len(r.calls)-1]; got.Program != "studio.sh" || !reflect.DeepEqual(got.Args, []string{"/proj"}) || !got.Detach {
		t.Fatalf("LinuxApplication.OpenFile cmd = %+v", got)
	}
	if err := LinuxOpenFileWith(r, envLookup, "/home/u", "Android Studio", "/proj/android", map[string]string{"A": "B"}); err != nil {
		t.Fatal(err)
	}
	if got := r.calls[len(r.calls)-1]; got.Program != "studio.sh" || !reflect.DeepEqual(got.Args, []string{"/proj/android"}) {
		t.Fatalf("LinuxOpenFileWith cmd = %+v", got)
	}

	// Windows OpenFileWith (via lookPath and fallback).
	if err := WindowsOpenFileWith(r, "Android Studio", "/proj/android", nil, func(string) (string, bool) { return `C:\AS\studio.cmd`, true }, nil); err != nil {
		t.Fatal(err)
	}
	if got := r.calls[len(r.calls)-1]; got.Program != `C:\AS\studio.cmd` || !got.Detach {
		t.Fatalf("WindowsOpenFileWith cmd = %+v", got)
	}
	if err := WindowsOpenFileWith(r, "Unknown", "/proj", nil, nil, nil); err == nil {
		t.Fatal("WindowsOpenFileWith must reject unknown app")
	}
	if err := OpenInXcode(r, "/proj/App.xcodeproj"); err != nil {
		t.Fatal(err)
	}
	if got := r.calls[len(r.calls)-1]; got.Program != "xed" || !got.Detach {
		t.Fatalf("OpenInXcode cmd = %+v", got)
	}
	dirs := GetXDGDataDirs(func(string) (string, bool) { return "", false }, "/home/u")
	if !reflect.DeepEqual(dirs, []string{"/home/u/.local/share", "/usr/local/share", "/usr/share"}) {
		t.Fatalf("default XDG dirs = %v", dirs)
	}
}

func TestWindowsHelpers(t *testing.T) {
	if got := ReplaceWindowsCommandArg(`--file=%1 %2 %%`, `C:\a.rs`); got != `--file=C:\a.rs  %` {
		t.Fatalf("ReplaceWindowsCommandArg = %q", got)
	}
	info, err := MatchWindowsVersion(func(e WindowsVersionEntry) bool { return e.BuildNumber != nil && *e.BuildNumber == 22000 })
	if err != nil || info.Name != "Windows 11" || info.Version != "10.0" {
		t.Fatalf("MatchWindowsVersion = %+v err %v", info, err)
	}
	if _, err := MatchWindowsVersion(func(e WindowsVersionEntry) bool { return e.BuildNumber != nil && *e.BuildNumber == 22001 }); err == nil {
		t.Fatal("build 22001 must not match Windows 11 entry")
	}
}

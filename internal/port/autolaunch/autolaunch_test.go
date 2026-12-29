// Copyright (c) 2022 zzzgydi
// SPDX-License-Identifier: MIT

package autolaunch

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func newLaunch(t *testing.T, goos string) (*AutoLaunch, string) {
	home := t.TempDir()
	app := filepath.ToSlash(filepath.Join(home, "My App"))
	if err := os.WriteFile(app, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	return &AutoLaunch{Name: "My App", Path: app, Home: func() (string, error) { return home, nil }, sys: system{goos: goos}}, home
}

// cycle switches a on and off and returns what the file had.
func cycle(t *testing.T, a *AutoLaunch, file string) string {
	t.Helper()
	enabled := func(want bool) {
		t.Helper()
		if on, err := a.IsEnabled(); on != want || err != nil {
			t.Errorf("enabled %t %v, want %t", on, err, want)
		}
	}
	enabled(false)
	if err := errors.Join(a.Disable(), a.Enable(), a.Enable()); err != nil {
		t.Fatal(err)
	}
	enabled(true)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Error(err)
	}
	if err := errors.Join(a.Disable(), a.Disable()); err != nil {
		t.Fatal(err)
	}
	enabled(false)
	return string(data)
}

func TestLinux(t *testing.T) {
	a, home := newLaunch(t, "linux")
	a.Args = []string{"--flag", "two words"}
	got := cycle(t, a, filepath.Join(home, ".config/autostart/My App.desktop"))
	want := "[Desktop Entry]\nType=Application\nVersion=1.0\nName=My App\nComment=My App startup script\nExec=\"" + a.Path +
		"\" --flag \"two words\"\nStartupNotify=false\nTerminal=false"
	if got != want {
		t.Errorf("%s\nwant\n%s", got, want)
	}
	a.Args = nil
	if !strings.Contains(a.xdgAutostartData(), "My App\" \nStartup") {
		t.Error("without arguments the line ends with a space, as upstream")
	}
}

func TestQuoteXDG(t *testing.T) {
	for in, want := range map[string]string{
		"": `""`, "plain": "plain", "100%": "100%%", "a b%": `"a b%%"`, `a\b`: `"a\\\\b"`, `"`: `"\\""`, "`$": "\"\\\\`\\\\$\"",
		"a\nb\tc\rd": `"a\nb\tc\rd"`, "雪😀": "雪😀", "a;b": `"a;b"`,
	} {
		if got := quoteXDGExecArgument(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

func TestLaunchAgent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a path of Windows does not begin with a slash")
	}
	a, home := newLaunch(t, "darwin")
	if err := a.Enable(); err == nil || !strings.HasSuffix(err.Error(), "(os error 2)") {
		t.Error("only the folder LaunchAgents is made:", err)
	}
	if err := os.Mkdir(filepath.Join(home, "Library"), 0o700); err != nil {
		t.Fatal(err)
	}
	a.Args = []string{"--a=<b>", "x & y"}
	got := cycle(t, a, filepath.Join(home, "Library/LaunchAgents/My App.plist"))
	want := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
  <dict>
  <key>Label</key>
  <string>My App</string>
  <key>AssociatedBundleIdentifiers</key>
  <array></array>
  <key>ProgramArguments</key>
  <array><string>` + a.Path + `</string><string>--a=&lt;b&gt;</string><string>x &amp; y</string></array>
  <key>RunAtLoad</key>
  <true/>
  </dict>
</plist>`
	if got != want {
		t.Errorf("%s\nwant\n%s", got, want)
	}
	if _, err := exec.LookPath("plutil"); err == nil {
		cmd := exec.Command("plutil", "-lint", "-")
		cmd.Stdin = strings.NewReader(got)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s %v", out, err)
		}
	}
}

func TestMacOSErrors(t *testing.T) {
	a := &AutoLaunch{Name: "x", Path: "/does/not/exist", sys: system{goos: "darwin"}}
	if err := a.Enable(); err == nil || err.Error() != "app path doesn't exist: /does/not/exist" {
		t.Error(err)
	}
	a.Path = "."
	if err := a.Enable(); err == nil || err.Error() != "app path is not absolute: ." {
		t.Error(err)
	}
	a.Home = func() (string, error) { return "", nil }
	if _, err := a.IsEnabled(); err == nil || err.Error() != "Failed to find home directory" {
		t.Error(err)
	}
	a.sys.goos = "plan9"
	if _, err := a.IsEnabled(); errors.Join(a.Enable(), a.Disable(), err) == nil {
		t.Error("no error on another system")
	}
}

func TestAppleScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a path of Windows is not absolute on macOS")
	}
	a, home := newLaunch(t, "darwin")
	a.Path = home + "/Some.app"
	if err := os.Mkdir(a.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	a.AppleScript, a.Args = true, []string{"--x", "--minimized"}
	var calls [][]string
	out, code := "true\n", 0
	a.sys.osascript = func(args ...string) (string, int, error) { calls = append(calls, args); return out, code, nil }
	on, err := a.IsEnabled()
	if err := errors.Join(err, a.Enable(), a.Disable()); err != nil || !on {
		t.Error(on, err)
	}
	script := func(s string) string { return "on run argv\n" + s + "\nend run" }
	want := [][]string{
		{"-e", script(appleScriptIsEnabled), "--", "Some"},
		{"-e", script(appleScriptEnable), "--", "Some", a.Path, "true"},
		{"-e", script(appleScriptDisable), "--", "Some"},
	}
	if !slices.EqualFunc(calls, want, slices.Equal[[]string]) {
		t.Errorf("%q", calls)
	}
	code = 1
	if on, err := a.IsEnabled(); on || err != nil {
		t.Error(on, err)
	}
	if err := a.Enable(); err == nil || err.Error() != "Failed to execute apple script with status: 1" {
		t.Error(err)
	}
}

// osascript gets the arguments as they are. Nothing asks System Events: the script only looks at them.
func TestOsascript(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("osascript is a program of macOS")
	}
	s := system{osascript: osascript}
	for _, value := range []string{"Plain App", `My "App"`, `App\new`, `" & (error "injected") & "`, "--leading"} {
		out, code, err := s.appleScript("return item 1 of argv", value)
		if out != value+"\n" || code != 0 || err != nil {
			t.Errorf("%q: %q %d %v", value, out, code, err)
		}
	}
	if _, code, err := s.appleScript("error 5"); code != 1 || err != nil {
		t.Error(code, err)
	}
	for _, script := range []string{appleScriptEnable, appleScriptDisable, appleScriptIsEnabled} {
		if out, code, err := s.appleScript("if false then\n"+script+"\nend if\nreturn true", "a", "b", "true"); out != "true\n" || code != 0 || err != nil {
			t.Error("the script does not compile:", script, code, err)
		}
	}
}

// memory is a registry in which the keys Run exist.
type memory struct {
	values   map[string]string
	noAdmin  bool
	noManage bool // no key of the task manager
}

func (m *memory) at(r root, key, name string, write bool) (string, error) {
	if write && m.noAdmin && r == localMachine {
		return "", fmt.Errorf("denied: %w", errAccessDenied)
	}
	if m.noManage && key == taskManagerKey {
		return "", errNotFound
	}
	return fmt.Sprint(int(r), key[len(`SOFTWARE\Microsoft\Windows\CurrentVersion\`):], name), nil
}

func (m *memory) set(r root, key, name, value string) error {
	at, err := m.at(r, key, name, true)
	if err == nil {
		m.values[at] = value
	}
	return err
}
func (m *memory) setString(r root, key, name, value string) error { return m.set(r, key, name, value) }
func (m *memory) setBytes(r root, key, name, value string) error  { return m.set(r, key, name, value) }
func (m *memory) remove(r root, key, name string) error {
	at, err := m.at(r, key, name, true)
	if _, ok := m.values[at]; err == nil && !ok {
		return errNotFound
	}
	delete(m.values, at)
	return err
}
func (m *memory) bytes(r root, key, name string) (string, error) {
	at, err := m.at(r, key, name, false)
	v, ok := m.values[at]
	if err == nil && !ok {
		err = errNotFound
	}
	return v, err
}
func (m *memory) hasString(r root, key, name string) error {
	_, err := m.bytes(r, key, name)
	return err
}

func TestWindows(t *testing.T) {
	for _, c := range []struct {
		noAdmin, noManage bool
		want              map[string]string
	}{
		{want: map[string]string{"0 Run App": `"C:\a b.exe" x`, `0 Explorer\StartupApproved\Run App`: taskManagerEnabled}},
		{noAdmin: true, want: map[string]string{"1 Run App": `"C:\a b.exe" x`, `1 Explorer\StartupApproved\Run App`: taskManagerEnabled}},
		{noAdmin: true, noManage: true, want: map[string]string{"1 Run App": `"C:\a b.exe" x`}},
	} {
		m := &memory{values: map[string]string{}, noAdmin: c.noAdmin, noManage: c.noManage}
		a := &AutoLaunch{Name: "App", Path: `C:\a b.exe`, Args: []string{"x"}, sys: system{goos: "windows", registry: m}}
		if on, err := a.IsEnabled(); on || err != nil {
			t.Error(on, err)
		}
		if err := errors.Join(a.Disable(), a.Enable()); err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for k, v := range m.values {
			got[strings.Replace(strings.Replace(k, "Run", " Run ", 1), `Explorer\StartupApproved\ Run `, ` Explorer\StartupApproved\Run `, 1)] = v
		}
		if len(got) != len(c.want) {
			t.Errorf("%q", got)
		}
		for k, v := range c.want {
			if got[k] != v {
				t.Errorf("%s: %q in %q", k, got[k], got)
			}
		}
		if on, err := a.IsEnabled(); !on || err != nil {
			t.Error(on, err)
		}
		if !c.noManage { // the task manager writes the time
			if err := m.setBytes(currentUser, taskManagerKey, "App", "\x03\x00\x00\x00\x01\x02\x03\x04\x05\x06\x07\x08"); err != nil {
				t.Fatal(err)
			}
			if on, err := a.IsEnabled(); on || err != nil {
				t.Error("the person has switched it off:", on, err)
			}
		}
		if err := a.Disable(); err != nil {
			t.Error(err)
		}
		if on, err := a.IsEnabled(); on || err != nil {
			t.Error(on, err)
		}
	}
}

func TestCommandLine(t *testing.T) {
	for in, want := range map[string]string{
		"": `""`, "two words": `"two words"`, "a\tb": "\"a\tb\"", `a"b`: `"a\"b"`, `a\"b`: `"a\\\"b"`, `a\\"b`: `"a\\\\\"b"`,
		`C:\plain\`: `C:\plain\`, `C:\two words\`: `"C:\two words\\"`, `C:\two words\\`: `"C:\two words\\\\"`, "雪😀": "雪😀", "%PATH%&|<>^": "%PATH%&|<>^",
	} {
		if got, err := buildCommandLine("app.exe", []string{in}); err != nil || got != `"app.exe" `+want {
			t.Errorf("%q: %s %v", in, got, err)
		}
	}
	for _, path := range []string{`C:\Users\John Doe\app.exe`, `\\server\share name\app.exe`} {
		if got, err := buildCommandLine(`"`+path+`"`, nil); got != `"`+path+`"` || err != nil {
			t.Error(got, err)
		}
	}
	for _, path := range []string{"", "app\x00.exe", `a"b.exe`, `"`, `""`, `"app.exe`, `app.exe"`, `""app.exe""`, "\"app\x00.exe\""} {
		if got, err := buildCommandLine(path, nil); err == nil {
			t.Errorf("%q: %s", path, got)
		}
	}
	if _, err := buildCommandLine("app.exe", []string{"bad\x00arg"}); err == nil {
		t.Error("an argument with NUL")
	}
}

func TestDesktopVersions(t *testing.T) {
	for _, tc := range []struct {
		version          Version
		comment, command string
		needsParent      bool
	}{
		{V05, "My Appstartup script", "/opt/My App --volume=75% two words ", true},
		{V05IgnoreMissing, "My Appstartup script", "/opt/My App --volume=75% two words ", true},
		{V060, "My App startup script", "/opt/My App --volume=75% two words ", false},
		{V061, "My App startup script", `"/opt/My App" --volume=75%% "two words" ""`, false},
	} {
		a, home := newLaunch(t, "linux")
		a.Version = tc.version
		a.Path = "/opt/My App"
		a.Args = []string{"--volume=75%", "two words", ""}
		file := filepath.Join(home, ".config/autostart/My App.desktop")
		if tc.needsParent {
			if err := a.Enable(); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%d: missing parent: %v", tc.version, err)
			}
			if err := os.Mkdir(filepath.Join(home, ".config"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if got := cycle(t, a, file); !strings.Contains(got, "\nComment="+tc.comment+"\nExec="+tc.command+"\n") {
			t.Errorf("version %d: %q", tc.version, got)
		}
		a.Args = []string{"a\nother=value"}
		if strings.Contains(a.xdgAutostartData(), "\nother=") {
			t.Error("multiline argument became a separate key")
		}
		if err := os.Mkdir(file, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := a.Disable(); err == nil || !exists(file) {
			t.Errorf("version %d: a folder replaced the login item, disable returned %v", tc.version, err)
		}
	}
}

func TestEarlierLoginItems(t *testing.T) {
	a, _ := newLaunch(t, "darwin")
	a.Path = "/Applications/Reader.app"
	a.Version = V05
	if strings.Contains(a.launchAgentPlist(), "AssociatedBundleIdentifiers") {
		t.Error("0.5 wrote the identifiers of a later LaunchAgent")
	}
	a.Version = V060
	if !strings.Contains(a.launchAgentPlist(), "AssociatedBundleIdentifiers") {
		t.Error("0.6 is missing the list of identifiers")
	}
	a.AppleScript = true
	out := " Other, Reader Pro, Another\n"
	a.sys.osascript = func(args ...string) (string, int, error) {
		if len(args) != 2 || args[0] != "-e" || !strings.Contains(args[1], "get the name of every login item") {
			t.Fatal(args)
		}
		return out, 0, nil
	}
	if enabled, err := a.IsEnabled(); enabled || err != nil {
		t.Error(enabled, err)
	}
	out = " Other, Reader, Another\n"
	if enabled, err := a.IsEnabled(); !enabled || err != nil {
		t.Error(enabled, err)
	}
}

func TestPerUserLoginItems(t *testing.T) {
	for _, v := range []Version{V05, V05IgnoreMissing} {
		for _, noManager := range []bool{false, true} {
			m := &memory{values: map[string]string{}, noManage: noManager}
			a := &AutoLaunch{Version: v, Name: "Reader", Path: `C:\Reader.exe`, Args: []string{"--open", "a b"}, sys: system{goos: "windows", registry: m}}
			if err := m.setString(localMachine, runKey, a.Name, "machine"); err != nil {
				t.Fatal(err)
			}
			if on, err := a.IsEnabled(); on || err != nil {
				t.Errorf("only registered on the machine: %v %v", on, err)
			}
			if err := a.Disable(); v == V05 && !errors.Is(err, errNotFound) || v == V05IgnoreMissing && err != nil {
				t.Fatalf("version %d: missing entry: %v", v, err)
			}
			if err := a.Enable(); err != nil {
				t.Fatal(err)
			}
			if got, err := m.bytes(currentUser, runKey, a.Name); err != nil || got != `C:\Reader.exe --open a b` {
				t.Errorf("user: %q, %v", got, err)
			}
			if on, err := a.IsEnabled(); !on || err != nil {
				t.Errorf("registered: %v %v", on, err)
			}
			if !noManager {
				if err := m.setBytes(currentUser, taskManagerKey, a.Name, "disabled"); err != nil {
					t.Fatal(err)
				}
				if on, err := a.IsEnabled(); on || err != nil {
					t.Errorf("disabled: %v %v", on, err)
				}
			}
			if err := a.Disable(); err != nil {
				t.Fatal(err)
			}
			if got, err := m.bytes(localMachine, runKey, a.Name); err != nil || got != "machine" {
				t.Errorf("machine: %q, %v", got, err)
			}
		}
	}
}

func TestAutoLaunch060(t *testing.T) {
	m := &memory{values: map[string]string{}}
	a := &AutoLaunch{Version: V060, Name: "Reader", Path: `C:\My Documents\Reader.exe`, Args: []string{"--open", "a b"}, sys: system{goos: "windows", registry: m}}
	if err := a.Enable(); err != nil {
		t.Fatal(err)
	}
	if got, err := m.bytes(localMachine, runKey, a.Name); err != nil || got != `"C:\My Documents\Reader.exe" --open a b` {
		t.Errorf("machine: %q, %v", got, err)
	}
}

//go:build (darwin && !ios) || windows || (linux && !android)

package tauripluginautostart

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/autolaunch"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func TestPlugin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test of autolaunch uses the registry with a name of its own")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPIMAGE", "")
	if err := os.Mkdir(filepath.Join(home, "Library"), 0o700); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := Builder{Args: []string{"--quiet"}}.Build()
	b, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(p)
	if err != nil {
		t.Fatal(err)
	}
	app, err := b.Build(&tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "My App"}})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	file := filepath.Join(home, "Library/LaunchAgents/My App.plist")
	if runtime.GOOS == "linux" {
		file = filepath.Join(home, ".config/autostart/My App.desktop")
	}
	call := func(command string) string {
		t.Helper()
		got := make(chan ipc.InvokeResponse, 1)
		r := ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) { got <- r }, command, 1, 2)
		if !p.ExtendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(nil, command, ipc.NewInvokeBodyJSON(json.RawMessage("{}")), nil), Resolver: r}) {
			t.Fatal(command, "is no command")
		}
		answer := <-got
		if answer.IsErr {
			t.Fatal(command, answer.Err.Error())
		}
		return answer.Ok.JSON
	}
	for _, step := range []struct{ command, want string }{
		{"is_enabled", "false"}, {"enable", "null"}, {"is_enabled", "true"},
	} {
		if got := call(step.command); got != step.want {
			t.Errorf("%s: %s, want %s", step.command, got, step.want)
		}
	}
	if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), "--quiet") {
		t.Errorf("%s %v", data, err)
	}
	if s, ok := tauri.TryState[*autolaunch.AutoLaunch](app.Handle()); !ok || (*s.Inner()).Name != "My App" {
		t.Error("Go code does not find the plugin")
	}
	call("disable")
	if got := call("is_enabled"); got != "false" {
		t.Error(got)
	}
}

func TestAppPath(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.ToSlash(dir)
	exe := dir + "/An App.app/Contents/MacOS/app"
	if err := os.MkdirAll(filepath.Dir(exe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		goos, image string
		appleScript bool
		want        string
	}{
		{"linux", "", false, exe}, {"linux", "/x.AppImage", false, "/x.AppImage"}, {"windows", "/x.AppImage", true, exe},
		{"darwin", "", false, exe}, {"darwin", "", true, dir + "/An App.app"},
	} {
		if c.goos == "darwin" && runtime.GOOS == "windows" {
			continue // EvalSymlinks gives other separators there
		}
		if got, err := appPath(c.goos, exe, c.image, c.appleScript); filepath.ToSlash(got) != c.want || err != nil {
			t.Errorf("%+v: %s %v", c, got, err)
		}
	}
	if _, err := appPath("darwin", dir+"/none", "", false); err == nil {
		t.Error("no error for a program that is not there")
	}
}

func TestLaunchVersion(t *testing.T) {
	for _, tc := range []struct {
		plugin, dependency string
		want               autolaunch.Version
	}{
		{"", "", autolaunch.V061},
		{"2.0.0", "0.5.0", autolaunch.V05},
		{"2.5.1", "", autolaunch.V05},
		{"2.6.0", "0.5.0", autolaunch.V05IgnoreMissing},
		{"2.7.0", "0.6.0", autolaunch.V060},
		{"2.7.0", "0.6.1", autolaunch.V061},
		{"2.7.0", "", autolaunch.V061},
	} {
		if got := launchVersion(tc.plugin, tc.dependency); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}

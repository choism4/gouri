// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
)

type fakeProcSys struct {
	osName     string
	allowSym   bool
	exe        string
	exeErr     error
	hasSym     bool
	files      map[string][]byte
	openErr    error
	openCode   int
	openStderr []byte
	runCalls   []tauri.SpawnSpec
	spawnCalls []tauri.SpawnSpec
	spawnErr   error
	exited     []int
}

func (f *fakeProcSys) OS() string                               { return f.osName }
func (f *fakeProcSys) AllowSymlinkMacOS() bool                  { return f.allowSym }
func (f *fakeProcSys) CurrentExe() (string, error)              { return f.exe, f.exeErr }
func (f *fakeProcSys) HasSymlinkComponent(string) (bool, error) { return f.hasSym, nil }
func (f *fakeProcSys) ReadFile(p string) ([]byte, error) {
	if b, ok := f.files[p]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeProcSys) RunOutput(s tauri.SpawnSpec) ([]byte, int, error) {
	f.runCalls = append(f.runCalls, s)
	return f.openStderr, f.openCode, f.openErr
}
func (f *fakeProcSys) Spawn(s tauri.SpawnSpec) error {
	f.spawnCalls = append(f.spawnCalls, s)
	return f.spawnErr
}
func (f *fakeProcSys) Exit(code int) { f.exited = append(f.exited, code) }

func TestProcessCurrentBinaryAndRestart(t *testing.T) {
	// 1. Linux AppImage overrides CurrentExe.
	ai := "/tmp/App.AppImage"
	sLin := &fakeProcSys{osName: "linux", exe: "/usr/bin/other"}
	if got, err := tauri.CurrentBinary(sLin, tauri.Env{AppImage: &ai}); err != nil || got != ai {
		t.Fatalf("AppImage got (%q, %v)", got, err)
	}
	// 2. macOS symlink rejected by default, allowed when flagged.
	sSym := &fakeProcSys{osName: "darwin", exe: "/link/app", hasSym: true}
	if _, err := tauri.CurrentBinary(sSym, tauri.Env{}); !errors.Is(err, tauri.ErrSymlinkExecutableMacOS) {
		t.Fatalf("expected symlink error, got %v", err)
	}
	sSym.allowSym = true
	if got, err := tauri.CurrentBinary(sSym, tauri.Env{}); err != nil || got != "/link/app" {
		t.Fatalf("allowed symlink got (%q, %v)", got, err)
	}
	// 3. Deleted/missing executable skips spawn and still exits 0.
	sMiss := &fakeProcSys{osName: "linux", exeErr: errors.New("deleted")}
	tauri.Restart(sMiss, tauri.Env{ArgsOS: []string{"app", "--a"}})
	if len(sMiss.spawnCalls) != 0 || !reflect.DeepEqual(sMiss.exited, []int{0}) {
		t.Fatalf("missing exe spawns=%v exited=%v", sMiss.spawnCalls, sMiss.exited)
	}
	// 4. macOS bundle LaunchServices success.
	sLS := &fakeProcSys{osName: "darwin", exe: "/Applications/Demo.app/Contents/MacOS/demo"}
	tauri.Restart(sLS, tauri.Env{ArgsOS: []string{"demo", "--flag", "1"}})
	if len(sLS.runCalls) != 1 || sLS.runCalls[0].Path != "/usr/bin/open" ||
		!reflect.DeepEqual(sLS.runCalls[0].Args, []string{"-n", "-g", "/Applications/Demo.app", "--args", "--flag", "1"}) ||
		!sLS.runCalls[0].NullStdin || len(sLS.spawnCalls) != 0 || !reflect.DeepEqual(sLS.exited, []int{0}) {
		t.Fatalf("LaunchServices got run=%+v spawn=%+v exit=%v", sLS.runCalls, sLS.spawnCalls, sLS.exited)
	}
	// 5. LaunchServices failure -> Info.plist CFBundleExecutable fallback.
	sPlist := &fakeProcSys{
		osName:     "darwin",
		exe:        "/Applications/Demo.app/Contents/MacOS/old-bin",
		openCode:   1,
		openStderr: []byte("LS failed"),
		files: map[string][]byte{
			"/Applications/Demo.app/Contents/Info.plist": []byte(`<plist><dict><key>CFBundleExecutable</key><string>new-bin</string></dict></plist>`),
		},
	}
	tauri.Restart(sPlist, tauri.Env{ArgsOS: []string{"old-bin", "arg1"}})
	if len(sPlist.spawnCalls) != 1 || sPlist.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/new-bin" ||
		!sPlist.spawnCalls[0].NullStdin || !sPlist.spawnCalls[0].NullStdout || !sPlist.spawnCalls[0].NullStderr ||
		!sPlist.spawnCalls[0].NewProcessGroup || !reflect.DeepEqual(sPlist.exited, []int{0}) {
		t.Fatalf("Info.plist fallback got spawn=%+v exit=%v", sPlist.spawnCalls, sPlist.exited)
	}
	// 6. LaunchServices + Info.plist missing -> direct Spawn fallback.
	sDir := &fakeProcSys{osName: "darwin", exe: "/Applications/Demo.app/Contents/MacOS/demo", openErr: errors.New("no open")}
	tauri.Restart(sDir, tauri.Env{ArgsOS: []string{"demo", "x"}})
	if len(sDir.spawnCalls) != 1 || sDir.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/demo" ||
		!reflect.DeepEqual(sDir.spawnCalls[0].Args, []string{"x"}) {
		t.Fatalf("direct fallback got spawn=%+v", sDir.spawnCalls)
	}
	// 7. Linux "(deleted)" path forwarded verbatim.
	sDel := &fakeProcSys{osName: "linux", exe: "/tmp/app (deleted)"}
	tauri.Restart(sDel, tauri.Env{ArgsOS: []string{"app", "hello"}})
	if len(sDel.spawnCalls) != 1 || sDel.spawnCalls[0].Path != "/tmp/app (deleted)" {
		t.Fatalf("linux deleted got spawn=%+v", sDel.spawnCalls)
	}
}

// TestProcessHelperChild is a harmless subprocess check (never restarts an app).
func TestProcessHelperChild(t *testing.T) {
	if os.Getenv("GOURI_PROC_HELPER") == "1" {
		fmt.Print(strings.Join(os.Args[1:], "|"))
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessHelperChild$", "--", "a", "b")
	cmd.Env = append(os.Environ(), "GOURI_PROC_HELPER=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("helper child failed: %v", err)
	}
	if !strings.Contains(string(out), "a|b") {
		t.Fatalf("helper output = %q, expected a|b", out)
	}
}

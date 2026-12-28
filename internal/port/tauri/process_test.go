// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri_test

import (
	"encoding/binary"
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
	osName       string
	startupCalls int
	startupExe   string
	startupErr   error
	files        map[string][]byte
	openErr      error
	openCode     int
	openStderr   []byte
	runCalls     []tauri.SpawnSpec
	spawnCalls   []tauri.SpawnSpec
	spawnErr     error
	exited       []int
}

func (f *fakeProcSys) OS() string { return f.osName }
func (f *fakeProcSys) StartupBinary() (string, error) {
	f.startupCalls++
	return f.startupExe, f.startupErr
}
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

// buildBinaryPlistDict builds a valid bplist00 containing a single top-level
// dict of ASCII key->value pairs for deterministic cross-OS tests.
func buildBinaryPlistDict(pairs [][2]string) []byte {
	var buf []byte
	buf = append(buf, "bplist00"...)
	var offsets []uint64
	// Object 0: dict with count pairs; keys are 1..n, values are n+1..2n.
	offsets = append(offsets, uint64(len(buf)))
	n := len(pairs)
	buf = append(buf, byte(0xD0|n))
	for i := 0; i < n; i++ {
		buf = append(buf, byte(1+i))
	}
	for i := 0; i < n; i++ {
		buf = append(buf, byte(1+n+i))
	}
	// Key strings
	for _, p := range pairs {
		offsets = append(offsets, uint64(len(buf)))
		buf = append(buf, byte(0x50|len(p[0])))
		buf = append(buf, p[0]...)
	}
	// Value strings
	for _, p := range pairs {
		offsets = append(offsets, uint64(len(buf)))
		buf = append(buf, byte(0x50|len(p[1])))
		buf = append(buf, p[1]...)
	}
	// Extended length helper not needed for short strings (<15 bytes? Handle >=15!).
	// Wait: use explicit length encoding so arbitrary strings work cleanly.
	_ = buf
	var out []byte
	out = append(out, "bplist00"...)
	var offs []uint64
	writeASCIIStr := func(s string) {
		offs = append(offs, uint64(len(out)))
		if len(s) < 0x0F {
			out = append(out, byte(0x50|len(s)))
		} else {
			out = append(out, 0x5F, 0x10, byte(len(s)))
		}
		out = append(out, s...)
	}
	offs = append(offs, uint64(len(out)))
	out = append(out, byte(0xD0|n))
	for i := 0; i < n; i++ {
		out = append(out, byte(1+i))
	}
	for i := 0; i < n; i++ {
		out = append(out, byte(1+n+i))
	}
	for _, p := range pairs {
		writeASCIIStr(p[0])
	}
	for _, p := range pairs {
		writeASCIIStr(p[1])
	}
	tableOff := uint64(len(out))
	for _, off := range offs {
		var b [2]byte
		binary.BigEndian.PutUint16(b[:], uint16(off))
		out = append(out, b[:]...)
	}
	var trailer [32]byte
	trailer[6] = 2 // offsetIntSize
	trailer[7] = 1 // objRefSize
	binary.BigEndian.PutUint64(trailer[8:16], uint64(len(offs)))
	binary.BigEndian.PutUint64(trailer[16:24], 0) // topObject
	binary.BigEndian.PutUint64(trailer[24:32], tableOff)
	out = append(out, trailer[:]...)
	return out
}

func TestMacOSRestartByTauriVersion(t *testing.T) {
	const bundle = "/Applications/My Book.app"
	const macos = bundle + "/Contents/MacOS/"
	for _, tc := range []struct {
		version string
		flags   []string
	}{
		{"2.0.0", nil}, {"2.12.1", nil},
		{"2.12.2", []string{"-n"}}, {"2.12.5", []string{"-n"}},
		{"2.12.6", []string{"-n", "-g"}}, {"2.13.1", []string{"-n", "-g"}},
		{"", []string{"-n", "-g"}},
	} {
		t.Run(tc.version, func(t *testing.T) {
			args := []string{"Old", "", "한 글", "--book"}
			for _, code := range []int{0, 1} {
				sys := &fakeProcSys{
					osName: "darwin", startupExe: macos + "Old", openCode: code,
					files: map[string][]byte{bundle + "/Contents/Info.plist": []byte(`<plist version="1.0"><dict><key>CFBundleExecutable</key><string>New Name</string></dict></plist>`)},
				}
				tauri.Restart(sys, tauri.Env{ArgsOS: args, TauriCrateVersion: tc.version})
				var run, spawn []tauri.SpawnSpec
				detached := tc.flags != nil
				if detached {
					openArgs := append(append([]string{}, tc.flags...), bundle, "--args")
					run = []tauri.SpawnSpec{{Path: "/usr/bin/open", Args: append(openArgs, args[1:]...), NullStdin: true}}
				}
				if !detached || code != 0 {
					spawn = []tauri.SpawnSpec{{Path: macos + "New Name", Args: args[1:], NullStdin: detached, NullStdout: detached, NullStderr: detached, NewProcessGroup: detached}}
				}
				if !reflect.DeepEqual(sys.runCalls, run) || !reflect.DeepEqual(sys.spawnCalls, spawn) || !reflect.DeepEqual(sys.exited, []int{0}) {
					t.Errorf("open status %d: run=%+v spawn=%+v exit=%v", code, sys.runCalls, sys.spawnCalls, sys.exited)
				}
			}
		})
	}
}

func TestProcessCurrentBinaryAndRestart(t *testing.T) {
	// 1. Linux AppImage overrides StartupBinary without calling it.
	ai := "/tmp/App.AppImage"
	sLin := &fakeProcSys{osName: "linux", startupExe: "/usr/bin/other"}
	if got, err := tauri.CurrentBinary(sLin, tauri.Env{AppImage: &ai}); err != nil || got != ai || sLin.startupCalls != 0 {
		t.Fatalf("AppImage got (%q, %v) startupCalls=%d", got, err, sLin.startupCalls)
	}
	// 2. Startup error is cached/propagated; Restart skips spawn and exits 0.
	sMiss := &fakeProcSys{osName: "linux", startupErr: errors.New("initial lookup failed")}
	tauri.Restart(sMiss, tauri.Env{ArgsOS: []string{"app", "--a"}})
	if len(sMiss.spawnCalls) != 0 || !reflect.DeepEqual(sMiss.exited, []int{0}) {
		t.Fatalf("startup err spawns=%v exited=%v", sMiss.spawnCalls, sMiss.exited)
	}
	// 3. After updater deletes/replaces original file on disk, Restart still uses cached canonical path.
	sRepl := &fakeProcSys{osName: "linux", startupExe: "/opt/Runner"}
	tauri.Restart(sRepl, tauri.Env{ArgsOS: []string{"runner", "--x"}})
	if len(sRepl.spawnCalls) != 1 || sRepl.spawnCalls[0].Path != "/opt/Runner" || !reflect.DeepEqual(sRepl.exited, []int{0}) {
		t.Fatalf("replacement restart spawn=%+v exit=%v", sRepl.spawnCalls, sRepl.exited)
	}
	// 4. macOS symlink rejection error from StartupBinary propagates.
	sSym := &fakeProcSys{osName: "darwin", startupErr: tauri.ErrSymlinkExecutableMacOS}
	if _, err := tauri.CurrentBinary(sSym, tauri.Env{}); !errors.Is(err, tauri.ErrSymlinkExecutableMacOS) {
		t.Fatalf("expected symlink error, got %v", err)
	}
	// 5. macOS bundle LaunchServices success with empty, spaced, "--", and Japanese args.
	sLS := &fakeProcSys{osName: "darwin", startupExe: "/Applications/Demo.app/Contents/MacOS/demo"}
	tauri.Restart(sLS, tauri.Env{ArgsOS: []string{"demo", "", "two words", "--", "日本語"}})
	if len(sLS.runCalls) != 1 || sLS.runCalls[0].Path != "/usr/bin/open" ||
		!reflect.DeepEqual(sLS.runCalls[0].Args, []string{"-n", "-g", "/Applications/Demo.app", "--args", "", "two words", "--", "日本語"}) ||
		!sLS.runCalls[0].NullStdin || len(sLS.spawnCalls) != 0 || !reflect.DeepEqual(sLS.exited, []int{0}) {
		t.Fatalf("LaunchServices got run=%+v spawn=%+v exit=%v", sLS.runCalls, sLS.spawnCalls, sLS.exited)
	}
	// 6a. LaunchServices failure -> XML Info.plist with entity A&amp;B unescaped to A&B.
	sXML := &fakeProcSys{
		osName:     "darwin",
		startupExe: "/Applications/Demo.app/Contents/MacOS/Old",
		openCode:   1,
		openStderr: []byte("LS failed"),
		files: map[string][]byte{
			"/Applications/Demo.app/Contents/Info.plist": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>CFBundleExecutable</key><string>A&amp;B</string></dict></plist>`),
		},
	}
	tauri.Restart(sXML, tauri.Env{ArgsOS: []string{"Old", "arg1"}})
	if len(sXML.spawnCalls) != 1 || sXML.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/A&B" ||
		!sXML.spawnCalls[0].NullStdin || !sXML.spawnCalls[0].NullStdout || !sXML.spawnCalls[0].NullStderr ||
		!sXML.spawnCalls[0].NewProcessGroup || !reflect.DeepEqual(sXML.exited, []int{0}) {
		t.Fatalf("XML entity fallback got spawn=%+v exit=%v", sXML.spawnCalls, sXML.exited)
	}
	// 6b. XML Info.plist with nested dict containing CFBundleExecutable=Helper before root Main.
	sNested := &fakeProcSys{
		osName:     "darwin",
		startupExe: "/Applications/Demo.app/Contents/MacOS/Old",
		openErr:    errors.New("no open"),
		files: map[string][]byte{
			"/Applications/Demo.app/Contents/Info.plist": []byte(`<plist version="1.0"><dict>
<key>Nested</key><dict><key>CFBundleExecutable</key><string>Helper</string></dict>
<key>CFBundleExecutable</key><string>Main App</string>
</dict></plist>`),
		},
	}
	tauri.Restart(sNested, tauri.Env{ArgsOS: []string{"Old"}})
	if len(sNested.spawnCalls) != 1 || sNested.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/Main App" {
		t.Fatalf("nested XML fallback got spawn=%+v", sNested.spawnCalls)
	}
	// 6c. Binary plist (bplist00) naming A&B.
	sBin := &fakeProcSys{
		osName:     "darwin",
		startupExe: "/Applications/Demo.app/Contents/MacOS/Old",
		openErr:    errors.New("no open"),
		files: map[string][]byte{
			"/Applications/Demo.app/Contents/Info.plist": buildBinaryPlistDict([][2]string{
				{"CFBundleName", "Demo"},
				{"CFBundleExecutable", "A&B"},
			}),
		},
	}
	tauri.Restart(sBin, tauri.Env{ArgsOS: []string{"Old"}})
	if len(sBin.spawnCalls) != 1 || sBin.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/A&B" {
		t.Fatalf("binary plist fallback got spawn=%+v", sBin.spawnCalls)
	}
	// 6d. Valid XML naming "雪 & Sugar" with nested "Sub" before root.
	sUnicode := &fakeProcSys{
		osName:     "darwin",
		startupExe: "/Applications/Demo.app/Contents/MacOS/Old",
		openErr:    errors.New("no open"),
		files: map[string][]byte{
			"/Applications/Demo.app/Contents/Info.plist": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>Nested</key><dict><key>CFBundleExecutable</key><string>Sub</string></dict>
<key>CFBundleExecutable</key><string>雪 &amp; Sugar</string>
</dict></plist>`),
		},
	}
	tauri.Restart(sUnicode, tauri.Env{ArgsOS: []string{"Old"}})
	if len(sUnicode.spawnCalls) != 1 || sUnicode.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/雪 & Sugar" {
		t.Fatalf("unicode XML fallback got spawn=%+v", sUnicode.spawnCalls)
	}
	// 6e. Truncated XML immediately before final </dict> MUST be rejected as a whole and fall back to startup path.
	sTrunc := &fakeProcSys{
		osName:     "darwin",
		startupExe: "/Applications/Demo.app/Contents/MacOS/Old",
		openErr:    errors.New("no open"),
		files: map[string][]byte{
			"/Applications/Demo.app/Contents/Info.plist": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CFBundleExecutable</key><string>雪 &amp; Sugar</string>`),
		},
	}
	tauri.Restart(sTrunc, tauri.Env{ArgsOS: []string{"Old"}})
	if len(sTrunc.spawnCalls) != 1 || sTrunc.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/Old" || sTrunc.spawnCalls[0].NewProcessGroup {
		t.Fatalf("truncated XML must fall back to direct startup spawn, got %+v", sTrunc.spawnCalls)
	}
	// 6f. Unrelated invalid <integer> or hex <real> entry invalidates the whole plist.
	sBadInt := &fakeProcSys{
		osName:     "darwin",
		startupExe: "/Applications/Demo.app/Contents/MacOS/Old",
		openErr:    errors.New("no open"),
		files: map[string][]byte{
			"/Applications/Demo.app/Contents/Info.plist": []byte(`<plist version="1.0"><dict><key>CFBundleExecutable</key><string>New</string><key>Bad</key><integer>abc</integer></dict></plist>`),
		},
	}
	tauri.Restart(sBadInt, tauri.Env{ArgsOS: []string{"Old"}})
	if len(sBadInt.spawnCalls) != 1 || sBadInt.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/Old" || sBadInt.spawnCalls[0].NewProcessGroup {
		t.Fatalf("invalid unrelated integer must fall back to startup spawn, got %+v", sBadInt.spawnCalls)
	}
	for _, hexReal := range []string{"0x1p0", "+0X1P0", "-0x1.8p2"} {
		sHexReal := &fakeProcSys{
			osName:     "darwin",
			startupExe: "/Applications/Demo.app/Contents/MacOS/Old",
			openErr:    errors.New("no open"),
			files: map[string][]byte{
				"/Applications/Demo.app/Contents/Info.plist": []byte(`<plist version="1.0"><dict><key>CFBundleExecutable</key><string>Main</string><key>Other</key><real>` + hexReal + `</real></dict></plist>`),
			},
		}
		tauri.Restart(sHexReal, tauri.Env{ArgsOS: []string{"Old"}})
		if len(sHexReal.spawnCalls) != 1 || sHexReal.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/Old" || sHexReal.spawnCalls[0].NewProcessGroup {
			t.Fatalf("hex real %q must fall back to startup spawn, got %+v", hexReal, sHexReal.spawnCalls)
		}
	}
	// 6g. Non-string value falls back to startup path.
	sNonStr := &fakeProcSys{
		osName:     "darwin",
		startupExe: "/Applications/Demo.app/Contents/MacOS/Old",
		openErr:    errors.New("no open"),
		files: map[string][]byte{
			"/Applications/Demo.app/Contents/Info.plist": []byte(`<plist version="1.0"><dict><key>CFBundleExecutable</key><integer>42</integer></dict></plist>`),
		},
	}
	tauri.Restart(sNonStr, tauri.Env{ArgsOS: []string{"Old"}})
	if len(sNonStr.spawnCalls) != 1 || sNonStr.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/Old" || sNonStr.spawnCalls[0].NewProcessGroup {
		t.Fatalf("non-string CFBundleExecutable must fall back, got %+v", sNonStr.spawnCalls)
	}
	// 6h. Trailing XML garbage after </plist> invalidates the whole plist.
	sTrail := &fakeProcSys{
		osName:     "darwin",
		startupExe: "/Applications/Demo.app/Contents/MacOS/Old",
		openErr:    errors.New("no open"),
		files: map[string][]byte{
			"/Applications/Demo.app/Contents/Info.plist": []byte(`<plist version="1.0"><dict><key>CFBundleExecutable</key><string>New</string></dict></plist><junk/>`),
		},
	}
	tauri.Restart(sTrail, tauri.Env{ArgsOS: []string{"Old"}})
	if len(sTrail.spawnCalls) != 1 || sTrail.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/Old" || sTrail.spawnCalls[0].NewProcessGroup {
		t.Fatalf("trailing XML garbage must fall back, got %+v", sTrail.spawnCalls)
	}
	// 6i. Empty string matches Rust plist::Value::as_string() -> joins and spawns macosDir + "/".
	sEmpty := &fakeProcSys{
		osName:     "darwin",
		startupExe: "/Applications/Demo.app/Contents/MacOS/Old",
		openErr:    errors.New("no open"),
		files: map[string][]byte{
			"/Applications/Demo.app/Contents/Info.plist": []byte(`<plist version="1.0"><dict><key>CFBundleExecutable</key><string></string></dict></plist>`),
		},
	}
	tauri.Restart(sEmpty, tauri.Env{ArgsOS: []string{"Old"}})
	if len(sEmpty.spawnCalls) != 1 || sEmpty.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/" || !sEmpty.spawnCalls[0].NewProcessGroup {
		t.Fatalf("empty CFBundleExecutable should match Rust join+spawn, got %+v", sEmpty.spawnCalls)
	}
	// 7. LaunchServices + Info.plist missing -> direct Spawn fallback.
	sDir := &fakeProcSys{osName: "darwin", startupExe: "/Applications/Demo.app/Contents/MacOS/demo", openErr: errors.New("no open")}
	tauri.Restart(sDir, tauri.Env{ArgsOS: []string{"demo", "x"}})
	if len(sDir.spawnCalls) != 1 || sDir.spawnCalls[0].Path != "/Applications/Demo.app/Contents/MacOS/demo" ||
		!reflect.DeepEqual(sDir.spawnCalls[0].Args, []string{"x"}) {
		t.Fatalf("direct fallback got spawn=%+v", sDir.spawnCalls)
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

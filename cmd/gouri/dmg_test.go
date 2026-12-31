package main

import (
	"context"
	"encoding/base64"
	"errors"
	"html"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// Reference arguments and artifact names are from tauri-cli 2.12.6
// bundle -b dmg --no-sign --ci -vv and tauri-bundler's create-dmg defaults.
func TestTauriDMGSettings(t *testing.T) {
	dir := t.TempDir()
	src, out := filepath.Join(dir, "src-tauri"), filepath.Join(dir, "backend")
	for _, tc := range []struct {
		raw  string
		want []string
	}{
		{`{}`, []string{"", "", "10", "60", "660", "400", "180", "170", "480", "170"}},
		{`{"background":"graphics/paper.png","windowPosition":{"x":44,"y":96},"windowSize":{"width":710,"height":445},"appPosition":{"x":157,"y":206},"applicationFolderPosition":{"x":520,"y":212}}`, []string{"../src-tauri/graphics/paper.png", "paper.png", "44", "96", "710", "445", "157", "206", "520", "212"}},
		{`{"app-position":{"x":0,"y":0},"window-size":{"width":620,"height":335},"application-folder-position":{"x":440,"y":180}}`, []string{"", "", "10", "60", "620", "335", "0", "0", "440", "180"}},
	} {
		writeTestFile(t, filepath.Join(src, "tauri.conf.json"), `{"identifier":"org.example.notes","bundle":{"macOS":{"dmg":`+tc.raw+`}}}`)
		project, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{SrcTauriDir: src, OutputDir: out})
		if err != nil {
			t.Fatal(err)
		}
		for _, warning := range project.Warnings {
			if strings.Contains(warning, ".dmg") {
				t.Error(warning)
			}
		}
		cfg, err := core.ParseConfig(project.ConfigJSON)
		if err != nil || cfg.Bundle.MacOS == nil {
			t.Fatalf("missing macOS settings: %v", err)
		}
		dmg, err := tauriutils.UnmarshalDmgConfigJSON(cfg.Bundle.MacOS.DMG)
		if err != nil {
			t.Fatal(err)
		}
		var path, bg string
		if dmg.Background != nil {
			path = filepath.ToSlash(*dmg.Background)
			bg = filepath.Base(path)
		}
		args := dmgLayoutArgs("volume", "Notes Viewer.app", bg, dmg)
		if !slices.Equal(append([]string{path}, args[2:]...), tc.want) || args[1] != "Notes Viewer.app" {
			t.Errorf("path %q, args %q", path, args)
		}
	}
	for _, invalid := range []string{`null`, `{"windowSize":{"height":2}}`, `{"appPosition":{"x":1.5,"y":0}}`, `{"window-position":{"x":44,"y":0}}`, `{"applicationFolderPosition":{"x":0,"y":-1}}`} {
		if _, _, err := migrate.TranslateConfigBytes([]byte(`{"identifier":"org.example.notes","bundle":{"macOS":{"dmg":`+invalid+`}}}`), "Notes"); err == nil || !strings.Contains(err.Error(), "bundle.macOS.dmg") {
			t.Errorf("accepted %s: %v", invalid, err)
		}
	}
	for arch, suffix := range map[string]string{"amd64": "x64", "arm64": "aarch64", "universal": "universal"} {
		got, err := tauriDMGName("Notes Viewer", "2.8.9", arch)
		if err != nil || got != "Notes Viewer_2.8.9_"+suffix+".dmg" {
			t.Fatal(got, err)
		}
	}
	if _, err := tauriDMGName("Notes", "../path", "amd64"); err == nil {
		t.Fatal("version is not a filename")
	}
}

func TestTauriDMGFinderAndLicense(t *testing.T) {
	for _, tc := range []struct {
		ci, force string
		want      bool
	}{{"", "", true}, {"true", "", false}, {"true", "true", true}, {"true", "false", false}, {"1", "", true}} {
		t.Setenv("CI", tc.ci)
		t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", tc.force)
		if dmgUseFinder() != tc.want {
			t.Errorf("CI=%q force=%q", tc.ci, tc.force)
		}
	}
	for kind, content := range map[string]string{"TEXT": "Terms & conditions.", "RTF ": `{\rtf1\ansi Terms}`} {
		xml := renderDMGLicense([]byte(content))
		if !strings.Contains(xml, "<key>"+kind+"</key>") || !strings.Contains(xml, base64.StdEncoding.EncodeToString([]byte(content))) {
			t.Fatalf("incorrect license type or bytes for %q", kind)
		}
		if _, err := parsePlistXML([]byte(xml)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CI", "")
	app := `Notes & "Quotes".app`
	background := `A & B.png`
	var calls []string
	volumes := t.TempDir()
	tmp, err := os.MkdirTemp(t.TempDir(), "gouri-dmg-")
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) ([]byte, error) {
		switch name {
		case "hdiutil":
			calls = append(calls, args[0])
			if args[0] == "attach" {
				return mockDMGAttach(t, filepath.Join(volumes, filepath.Base(tmp))), nil
			}
		case "osascript":
			calls = append(calls, name)
			script, err := os.ReadFile(args[0])
			if err != nil || string(script) != dmgLayout || args[2] != app || args[3] != background {
				t.Fatal("expected script and separate arguments")
			}
			return []byte("(-1743)"), errors.New("denied")
		default:
			t.Fatal(name)
		}
		return nil, nil
	}
	volume := dmgVolume{work: tmp, raw: "image.dmg", app: app, background: background, layout: tauriutils.DefaultDmgConfig()}
	err = volume.finish(volumes, run, func(time.Duration) {})
	if err == nil || !strings.Contains(err.Error(), "Finder") || !slices.Equal(calls, []string{"attach", "osascript", "detach"}) {
		t.Fatalf("Finder error handling: %v %v", calls, err)
	}
}

// A partitioned HFS+ attach reports both the disk and its mounted slice.
const hfsAttachment = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>system-entities</key><array>
<dict><key>dev-entry</key><string>/dev/disk21</string><key>content-hint</key><string>GUID_partition_scheme</string></dict>
<dict><key>dev-entry</key><string>/dev/disk21s1</string><key>content-hint</key><string>Apple_HFS</string><key>mount-point</key><string>MOUNT</string></dict>
</array></dict></plist>`

func TestDMGDetachUsesAttachedDevice(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", "")
	work, err := os.MkdirTemp(t.TempDir(), "gouri-dmg-")
	if err != nil {
		t.Fatal(err)
	}
	volumes := t.TempDir()
	mount := filepath.Join(volumes, filepath.Base(work))
	var detached string
	var steps []string
	run := func(name string, args ...string) ([]byte, error) {
		if name == "chmod" {
			if !slices.Equal(args, []string{"-RfP", "go-w", mount}) {
				t.Fatalf("chmod outside image: %v", args)
			}
			steps = append(steps, "permissions")
			return nil, errors.New("read-only metadata")
		}
		if name == "SetFile" {
			steps = append(steps, args[0])
			return nil, nil
		}
		if name != "hdiutil" {
			t.Fatalf("unexpected %s", name)
		}
		switch args[0] {
		case "attach":
			if !slices.Contains(args, "-plist") {
				t.Errorf("no device information requested: %v", args)
			}
			return mockDMGAttach(t, mount), nil
		case "detach":
			detached = args[1]
			return nil, nil
		}
		t.Fatalf("unexpected %s %v", name, args)
		return nil, nil
	}
	volume := dmgVolume{work: work, raw: "image.dmg", app: "Demo.app", icon: true, layout: tauriutils.DefaultDmgConfig()}
	if err := volume.finish(volumes, run, func(time.Duration) { t.Fatal("CI should skip Finder") }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(steps, []string{"-c", "permissions", "-a"}) {
		t.Errorf("CI volume finishing sequence: %v", steps)
	}
	if detached != "/dev/disk21" {
		t.Errorf("detached %s, want attached HFS+ device", detached)
	}
}

func TestDMGDetachTarget(t *testing.T) {
	const mount = "/Volumes/gouri-dmg-123"
	ok := strings.ReplaceAll(hfsAttachment, "MOUNT", mount)
	for _, tc := range []struct{ out, want string }{
		{ok, "/dev/disk21"},
		{"invalid", mount},
		{hfsAttachment, mount},
		{strings.Replace(ok, "/dev/disk21s1", "/dev/disk3s2", 1), "/dev/disk3s2"},
		{strings.Replace(ok, "/dev/disk21s1", "/dev/other", 1), mount},
		{strings.Replace(ok, "/dev/disk21s1", "/dev/disk21s1/..", 1), mount},
	} {
		if got := dmgDetachTarget([]byte(tc.out), mount); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}

func TestDMGDetachRetriesOnlyBusy(t *testing.T) {
	for _, tc := range []struct {
		code, failures int
		want           []time.Duration
	}{
		{1, 1, nil},
		{16, 2, []time.Duration{2 * time.Second, 4 * time.Second}},
		{16, 3, []time.Duration{2 * time.Second, 4 * time.Second}},
	} {
		var waits []time.Duration
		calls := 0
		run := func(name string, args ...string) ([]byte, error) {
			calls++
			if calls <= tc.failures {
				return []byte("device error"), exitCodeError{code: tc.code, err: errors.New("exit")}
			}
			return nil, nil
		}
		err := detachDMG(run, "/dev/disk21", func(d time.Duration) { waits = append(waits, d) })
		if !slices.Equal(tc.want, waits) || calls != 1+len(tc.want) || (err != nil) != (tc.failures >= calls) || err != nil && !strings.Contains(err.Error(), "device error") {
			t.Errorf("exit %d: %d calls, waits %v, err %v", tc.code, calls, waits, err)
		}
	}
}

// The real tools run only in the macOS installer job. Here attach creates a
// disposable volume so the CI and Finder paths can also run on other hosts.
func mockDMGAttach(t *testing.T, mount string) []byte {
	t.Helper()
	if err := os.Mkdir(mount, 0755); err != nil {
		t.Fatal(err)
	}
	return []byte(strings.ReplaceAll(hfsAttachment, "MOUNT", html.EscapeString(mount)))
}

func TestDMGVolumeFinishing(t *testing.T) {
	for _, tc := range []struct {
		name     string
		ci, icon bool
		want     []string
	}{
		{"finder", false, true, []string{"attach", "-c", "2s", "osascript", "1s", "1s", "4s", "chmod", "-a", "detach"}},
		{"iconless-ci", true, false, []string{"attach", "chmod", "detach"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI", strconv.FormatBool(tc.ci))
			t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", "")
			volumes := t.TempDir()
			v := dmgVolume{work: t.TempDir(), raw: "stage.dmg", app: "Test.app", icon: tc.icon, layout: tauriutils.DefaultDmgConfig()}
			mount := filepath.Join(volumes, filepath.Base(v.work))
			journal := filepath.Join(mount, ".fseventsd", "log")
			store := filepath.Join(mount, ".DS_Store")
			var steps []string
			polls := 0
			wait := func(d time.Duration) {
				steps = append(steps, d.String())
				if d == time.Second {
					polls++
					if polls == 2 {
						writeTestFile(t, store, "saved")
					}
				}
			}
			run := func(name string, args ...string) ([]byte, error) {
				step := name
				if name == "hdiutil" || name == "SetFile" {
					step = args[0]
				}
				steps = append(steps, step)
				switch step {
				case "attach":
					result := mockDMGAttach(t, mount)
					writeTestFile(t, journal, "events")
					return result, nil
				case "detach":
					if _, err := os.Stat(journal); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("transient log retained: %v", err)
					}
					if !tc.ci {
						if data, err := os.ReadFile(store); err != nil || string(data) != "saved" {
							t.Errorf("layout lost: %v", err)
						}
					}
				}
				return nil, nil
			}
			if err := v.finish(volumes, run, wait); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(steps, tc.want) {
				t.Errorf("steps %v, want %v", steps, tc.want)
			}
		})
	}
}

func TestDMGUnconfirmedVolume(t *testing.T) {
	volumes := t.TempDir()
	v := dmgVolume{work: t.TempDir(), raw: "image.dmg", icon: true}
	mount := filepath.Join(volumes, filepath.Base(v.work))
	journal := filepath.Join(mount, ".fseventsd", "log")
	var calls []string
	detachFailure := errors.New("not detached")
	run := func(name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+args[0])
		if args[0] == "attach" {
			writeTestFile(t, journal, "unchanged")
			return []byte(hfsAttachment), nil // Refers to another mount path.
		}
		if args[0] == "detach" && args[1] == mount {
			return nil, detachFailure
		}
		t.Fatalf("unexpected %s %v", name, args)
		return nil, nil
	}
	err := v.finish(volumes, run, func(time.Duration) { t.Fatal("unexpected wait") })
	if !errors.Is(err, detachFailure) || !strings.Contains(err.Error(), "did not confirm") || !slices.Equal(calls, []string{"hdiutil attach", "hdiutil detach"}) {
		t.Fatalf("%v: %v", calls, err)
	}
	if data, err := os.ReadFile(journal); err != nil || string(data) != "unchanged" {
		t.Errorf("unexpected journal change: %v", err)
	}
}

func TestBusyDMGEjectChecksMountAndDevice(t *testing.T) {
	dir := t.TempDir()
	original, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	busy := exitCodeError{code: 16, err: errors.New("resource busy")}
	for _, tc := range []struct {
		device, point, target string
		eject, ok             bool
	}{
		{"/dev/disk21s1", dir, "/dev/disk21", true, true},
		{"/dev/disk21s1", dir, "/dev/disk21s1", true, true},
		{"/dev/disk21s1", dir, "/dev/disk21", true, false},
		{"/dev/disk210s1", dir, "/dev/disk21", false, false},
		{"/dev/disk21s1", dir, "/dev/disk21s2", false, false},
		{"/dev/disk21s1", "/Volumes/other", "/dev/disk21", false, false},
		{"/dev/disk21s1", dir, dir, false, false},
	} {
		ejected := false
		run := func(name string, args ...string) ([]byte, error) {
			if name != "diskutil" {
				t.Fatalf("unexpected %s", name)
			}
			if slices.Equal(args, []string{"info", "-plist", dir}) {
				xml := `<plist><dict><key>MountPoint</key><string>` + html.EscapeString(tc.point) + `</string><key>DeviceNode</key><string>` + tc.device + `</string></dict></plist>`
				return []byte(xml), nil
			}
			if !slices.Equal(args, []string{"eject", dir}) {
				t.Fatalf("unexpected args %v", args)
			}
			ejected = true
			if !tc.ok {
				return nil, errors.New("still busy")
			}
			return nil, nil
		}
		err := ejectBusyDMG(run, dir, tc.target, original, busy)
		if ejected != tc.eject || (err == nil) != tc.ok || err != nil && !errors.Is(err, busy) {
			t.Errorf("%+v eject=%t err=%v", tc, ejected, err)
		}
	}
	noCall := func(string, ...string) ([]byte, error) { t.Fatal("mount changed"); return nil, nil }
	if err := ejectBusyDMG(noCall, t.TempDir(), "/dev/disk21", original, busy); !errors.Is(err, busy) {
		t.Fatal(err)
	}
}

func mockHDIUtilInfoPlist(imagePath, parent, slice, mountPoint string) []byte {
	if imagePath == "" {
		return []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>images</key><array/></dict></plist>`)
	}
	mountEntry := ""
	if mountPoint != "" {
		mountEntry = `<key>mount-point</key><string>` + html.EscapeString(mountPoint) + `</string>`
	}
	return []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>images</key><array><dict><key>image-path</key><string>` + html.EscapeString(imagePath) + `</string><key>system-entities</key><array><dict><key>dev-entry</key><string>` + parent + `</string><key>content-hint</key><string>GUID_partition_scheme</string></dict><dict><key>dev-entry</key><string>` + slice + `</string><key>content-hint</key><string>Apple_HFS</string>` + mountEntry + `</dict></array></dict></array></dict></plist>`)
}

func totalWait(waits []time.Duration) time.Duration {
	var sum time.Duration
	for _, d := range waits {
		sum += d
	}
	return sum
}

func TestDMGDetachBusyUnmountedRecovers(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", "")
	for _, tc := range []struct {
		name            string
		ejectFails      bool
		detachFailCount int
		wantForce       bool
	}{
		{"diskutil-eject", false, 3, false},
		{"retry-clears", true, 4, false},
		{"force-last-resort", true, 99, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			volumes := t.TempDir()
			work, err := os.MkdirTemp(t.TempDir(), "gouri-dmg-")
			if err != nil {
				t.Fatal(err)
			}
			raw := filepath.Join(work, "writable.dmg")
			writeTestFile(t, raw, "raw")
			mount := filepath.Join(volumes, filepath.Base(work))
			var waits []time.Duration
			detachCalls := 0
			forceCalled := false
			ejectCalled := false
			unmounted := false
			run := func(name string, args ...string) ([]byte, error) {
				switch name {
				case "chmod":
					return nil, nil
				case "hdiutil":
					switch args[0] {
					case "attach":
						return mockDMGAttach(t, mount), nil
					case "info":
						if !slices.Equal(args, []string{"info", "-plist"}) {
							t.Fatalf("unexpected hdiutil info args: %v", args)
						}
						mp := mount
						if unmounted {
							mp = ""
						}
						return mockHDIUtilInfoPlist(raw, "/dev/disk21", "/dev/disk21s1", mp), nil
					case "detach":
						isForce := slices.Contains(args, "-force")
						if isForce {
							if !unmounted {
								t.Fatal("forced detach called while volume was still mounted")
							}
							forceCalled = true
							return nil, nil
						}
						detachCalls++
						// First detach unmounts the volume while the device stays busy.
						if detachCalls == 1 && !unmounted {
							_ = os.Remove(mount)
							unmounted = true
						}
						if detachCalls <= tc.detachFailCount {
							return []byte(`hdiutil: couldn't eject "disk21" - Resource busy`), exitCodeError{code: 16, err: errors.New("exit status 16")}
						}
						return nil, nil
					}
				case "diskutil":
					if !slices.Equal(args, []string{"eject", "/dev/disk21"}) {
						t.Fatalf("unexpected diskutil args: %v", args)
					}
					ejectCalled = true
					if tc.ejectFails {
						return []byte("unable to eject"), exitCodeError{code: 1, err: errors.New("exit status 1")}
					}
					return nil, nil
				}
				t.Fatalf("unexpected command: %s %v", name, args)
				return nil, nil
			}
			v := dmgVolume{work: work, raw: raw, app: "Demo.app", layout: tauriutils.DefaultDmgConfig()}
			if err := v.finish(volumes, run, func(d time.Duration) { waits = append(waits, d) }); err != nil {
				t.Fatalf("expected recovery, got error: %v", err)
			}
			if !ejectCalled {
				t.Error("expected diskutil eject to be tried on unmounted busy device")
			}
			if forceCalled != tc.wantForce {
				t.Errorf("forceCalled=%v, want %v", forceCalled, tc.wantForce)
			}
			if total := totalWait(waits); total > 35*time.Second {
				t.Errorf("total extra wait %s exceeds bound", total)
			}
		})
	}
}

func TestDMGDetachBusyRecycledDevice(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", "")
	volumes := t.TempDir()
	work, err := os.MkdirTemp(t.TempDir(), "gouri-dmg-")
	if err != nil {
		t.Fatal(err)
	}
	raw := filepath.Join(work, "writable.dmg")
	other := filepath.Join(t.TempDir(), "other.dmg")
	writeTestFile(t, raw, "raw")
	writeTestFile(t, other, "other")
	mount := filepath.Join(volumes, filepath.Base(work))
	detachCalls := 0
	run := func(name string, args ...string) ([]byte, error) {
		switch name {
		case "chmod":
			return nil, nil
		case "hdiutil":
			switch args[0] {
			case "attach":
				return mockDMGAttach(t, mount), nil
			case "info":
				return mockHDIUtilInfoPlist(other, "/dev/disk21", "/dev/disk21s1", ""), nil
			case "detach":
				if slices.Contains(args, "-force") {
					t.Fatal("must never force detach a recycled device")
				}
				detachCalls++
				if detachCalls == 1 {
					_ = os.Remove(mount)
				}
				if detachCalls > 3 {
					t.Fatal("must not detach device after hdiutil info showed it was recycled")
				}
				return []byte(`hdiutil: couldn't eject "disk21" - Resource busy`), exitCodeError{code: 16, err: errors.New("exit status 16")}
			}
		case "diskutil":
			t.Fatalf("must not touch recycled device with diskutil: %v", args)
		}
		t.Fatalf("unexpected command: %s %v", name, args)
		return nil, nil
	}
	v := dmgVolume{work: work, raw: raw, app: "Demo.app", layout: tauriutils.DefaultDmgConfig()}
	err = v.finish(volumes, run, func(time.Duration) {})
	if err == nil {
		t.Fatal("expected error for recycled device")
	}
	msg := err.Error()
	for _, want := range []string{"hdiutil detach", "hdiutil info", "other.dmg"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing %q: %s", want, msg)
		}
	}
}

func TestDMGDetachBusyMountedNeverForced(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", "")
	volumes := t.TempDir()
	work, err := os.MkdirTemp(t.TempDir(), "gouri-dmg-")
	if err != nil {
		t.Fatal(err)
	}
	raw := filepath.Join(work, "writable.dmg")
	writeTestFile(t, raw, "raw")
	mount := filepath.Join(volumes, filepath.Base(work))
	var waits []time.Duration
	ejectCalled := false
	run := func(name string, args ...string) ([]byte, error) {
		switch name {
		case "chmod":
			return nil, nil
		case "hdiutil":
			switch args[0] {
			case "attach":
				return mockDMGAttach(t, mount), nil
			case "info":
				return mockHDIUtilInfoPlist(raw, "/dev/disk21", "/dev/disk21s1", mount), nil
			case "detach":
				if slices.Contains(args, "-force") {
					t.Fatal("must never force detach while volume is mounted")
				}
				return []byte(`hdiutil: couldn't unmount "disk21" - Resource busy`), exitCodeError{code: 16, err: errors.New("exit status 16")}
			}
		case "diskutil":
			if slices.Equal(args, []string{"info", "-plist", mount}) {
				return []byte(`<plist><dict><key>MountPoint</key><string>` + html.EscapeString(mount) + `</string><key>DeviceNode</key><string>/dev/disk21s1</string></dict></plist>`), nil
			}
			if slices.Equal(args, []string{"eject", mount}) {
				ejectCalled = true
				return []byte("volume busy"), exitCodeError{code: 1, err: errors.New("exit status 1")}
			}
		}
		t.Fatalf("unexpected command: %s %v", name, args)
		return nil, nil
	}
	v := dmgVolume{work: work, raw: raw, app: "Demo.app", layout: tauriutils.DefaultDmgConfig()}
	err = v.finish(volumes, run, func(d time.Duration) { waits = append(waits, d) })
	if err == nil {
		t.Fatal("expected error for busy mounted volume")
	}
	if !ejectCalled {
		t.Error("expected normal diskutil eject attempt")
	}
	total := totalWait(waits)
	if total <= 6*time.Second || total > 35*time.Second {
		t.Errorf("total extra wait %s outside expected bound (6s, 35s]", total)
	}
	msg := err.Error()
	for _, want := range []string{"hdiutil detach", "hdiutil info", "diskutil eject", "still mounted"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing %q: %s", want, msg)
		}
	}
}

func TestDMGDetachDeviceGoneBetweenTries(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", "")
	for _, tc := range []struct {
		name           string
		secondCode     int
		otherAttached  bool
		wantErr        bool
		wantErrContain string
	}{
		{"gone-after-busy-retries", 16, false, false, ""},
		{"gone-with-nonbusy-error", 1, false, false, ""},
		{"image-still-attached-elsewhere", 16, true, true, "/dev/disk99"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			volumes := t.TempDir()
			work, err := os.MkdirTemp(t.TempDir(), "gouri-dmg-")
			if err != nil {
				t.Fatal(err)
			}
			raw := filepath.Join(work, "writable.dmg")
			writeTestFile(t, raw, "raw")
			mount := filepath.Join(volumes, filepath.Base(work))
			detachCalls := 0
			run := func(name string, args ...string) ([]byte, error) {
				switch name {
				case "chmod":
					return nil, nil
				case "hdiutil":
					switch args[0] {
					case "attach":
						return mockDMGAttach(t, mount), nil
					case "info":
						if tc.otherAttached {
							return mockHDIUtilInfoPlist(raw, "/dev/disk99", "/dev/disk99s1", ""), nil
						}
						return mockHDIUtilInfoPlist("", "", "", ""), nil
					case "detach":
						if args[1] == "/dev/disk99" {
							t.Fatal("must not detach unexpected device")
						}
						detachCalls++
						if detachCalls == 1 {
							_ = os.Remove(mount)
							return []byte(`hdiutil: couldn't eject "disk21" - Resource busy`), exitCodeError{code: 16, err: errors.New("exit status 16")}
						}
						if tc.secondCode != 16 {
							return []byte("hdiutil: detach failed - No such file or directory"), exitCodeError{code: tc.secondCode, err: errors.New("exit status 1")}
						}
						return []byte(`hdiutil: couldn't eject "disk21" - Resource busy`), exitCodeError{code: 16, err: errors.New("exit status 16")}
					}
				}
				t.Fatalf("unexpected command: %s %v", name, args)
				return nil, nil
			}
			v := dmgVolume{work: work, raw: raw, app: "Demo.app", layout: tauriutils.DefaultDmgConfig()}
			err = v.finish(volumes, run, func(time.Duration) {})
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				if !strings.Contains(err.Error(), tc.wantErrContain) {
					t.Errorf("error missing %q: %v", tc.wantErrContain, err)
				}
			} else if err != nil {
				t.Fatalf("expected nil when device is gone, got %v", err)
			}
		})
	}
}

func TestDMGDetachPermanentlyBusy(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", "")
	volumes := t.TempDir()
	work, err := os.MkdirTemp(t.TempDir(), "gouri-dmg-")
	if err != nil {
		t.Fatal(err)
	}
	raw := filepath.Join(work, "writable.dmg")
	writeTestFile(t, raw, "raw")
	mount := filepath.Join(volumes, filepath.Base(work))
	var waits []time.Duration
	detachCalls := 0
	run := func(name string, args ...string) ([]byte, error) {
		switch name {
		case "chmod":
			return nil, nil
		case "hdiutil":
			switch args[0] {
			case "attach":
				return mockDMGAttach(t, mount), nil
			case "info":
				return mockHDIUtilInfoPlist(raw, "/dev/disk21", "/dev/disk21s1", ""), nil
			case "detach":
				detachCalls++
				if detachCalls == 1 {
					_ = os.Remove(mount)
				}
				return []byte(`hdiutil: couldn't eject "disk21" - Resource busy`), exitCodeError{code: 16, err: errors.New("exit status 16")}
			}
		case "diskutil":
			if slices.Equal(args, []string{"eject", "/dev/disk21"}) {
				return []byte("eject failed"), exitCodeError{code: 1, err: errors.New("exit status 1")}
			}
		}
		t.Fatalf("unexpected command: %s %v", name, args)
		return nil, nil
	}
	v := dmgVolume{work: work, raw: raw, app: "Demo.app", layout: tauriutils.DefaultDmgConfig()}
	err = v.finish(volumes, run, func(d time.Duration) { waits = append(waits, d) })
	if err == nil {
		t.Fatal("expected error for permanently busy device")
	}
	total := totalWait(waits)
	if total <= 6*time.Second || total > 35*time.Second {
		t.Errorf("total extra wait %s outside expected bound (6s, 35s]", total)
	}
	msg := err.Error()
	for _, want := range []string{"hdiutil detach", "hdiutil info", "diskutil eject", "-force"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing %q: %s", want, msg)
		}
	}
}

func TestDMGDetachBusyMatchesSymlinkedImagePath(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", "")
	volumes := t.TempDir()
	realDir := t.TempDir()
	linkDir := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	work, err := os.MkdirTemp(linkDir, "gouri-dmg-")
	if err != nil {
		t.Fatal(err)
	}
	raw := filepath.Join(work, "writable.dmg")
	realRaw := filepath.Join(realDir, filepath.Base(work), "writable.dmg")
	writeTestFile(t, raw, "raw")
	mount := filepath.Join(volumes, filepath.Base(work))
	detachCalls := 0
	ejectCalled := false
	run := func(name string, args ...string) ([]byte, error) {
		switch name {
		case "chmod":
			return nil, nil
		case "hdiutil":
			switch args[0] {
			case "attach":
				return mockDMGAttach(t, mount), nil
			case "info":
				return mockHDIUtilInfoPlist(realRaw, "/dev/disk21", "/dev/disk21s1", ""), nil
			case "detach":
				detachCalls++
				if detachCalls == 1 {
					_ = os.Remove(mount)
				}
				return []byte(`hdiutil: couldn't eject "disk21" - Resource busy`), exitCodeError{code: 16, err: errors.New("exit status 16")}
			}
		case "diskutil":
			if slices.Equal(args, []string{"eject", "/dev/disk21"}) {
				ejectCalled = true
				return nil, nil
			}
		}
		t.Fatalf("unexpected command: %s %v", name, args)
		return nil, nil
	}
	v := dmgVolume{work: work, raw: raw, app: "Demo.app", layout: tauriutils.DefaultDmgConfig()}
	if err := v.finish(volumes, run, func(time.Duration) {}); err != nil {
		t.Fatalf("expected symlinked image path to match, got %v", err)
	}
	if !ejectCalled {
		t.Error("expected diskutil eject after matching symlinked image path")
	}
}

func TestDMGCreateRetriesBusyOnce(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", "")
	dir := t.TempDir()
	bundle := filepath.Join(dir, "Demo.app")
	writeTestFile(t, filepath.Join(bundle, "Contents", "MacOS", "Demo"), "bin")
	output := filepath.Join(dir, "Demo.dmg")
	stopAfterCreate := errors.New("stop after create")
	createCalls := 0
	run := func(name string, args ...string) ([]byte, error) {
		if name != "hdiutil" {
			t.Fatalf("unexpected command: %s %v", name, args)
		}
		switch args[0] {
		case "create":
			createCalls++
			if createCalls == 1 {
				return []byte("hdiutil: create failed - Resource busy"), exitCodeError{code: 1, err: errors.New("exit status 1")}
			}
			return nil, nil
		case "attach":
			// Stop before touching /Volumes.
			return nil, stopAfterCreate
		default:
			t.Fatalf("unexpected hdiutil subcommand: %v", args)
			return nil, nil
		}
	}
	err := createTauriDMG(context.Background(), dir, bundle, output, "", core.Config{ProductName: "Demo"}, run)
	if !errors.Is(err, stopAfterCreate) || createCalls != 2 {
		t.Fatalf("createCalls=%d, err=%v; want 2 create calls reaching attach", createCalls, err)
	}
}

func TestDMGCreateBusyExhausted(t *testing.T) {
	dir := t.TempDir()
	raw := filepath.Join(dir, "writable.dmg")
	var waits []time.Duration
	calls := 0
	run := func(name string, args ...string) ([]byte, error) {
		calls++
		return []byte("hdiutil: create failed - Resource busy"), exitCodeError{code: 1, err: errors.New("exit status 1")}
	}
	err := createDMGImage(context.Background(), raw, "Demo", filepath.Join(dir, "src"), run, func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	})
	if err == nil {
		t.Fatal("expected error when create stays busy")
	}
	if !slices.Equal(waits, dmgBusyWaits) || totalWait(waits) != 30*time.Second {
		t.Errorf("waits=%v (total %s), want %v (30s)", waits, totalWait(waits), dmgBusyWaits)
	}
	if calls != 1+len(dmgBusyWaits) {
		t.Errorf("calls=%d, want %d", calls, 1+len(dmgBusyWaits))
	}
	msg := err.Error()
	for _, want := range []string{"Resource busy", "tried:", "attempt 1", "attempt 8"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing %q: %s", want, msg)
		}
	}
}

func TestDMGCreateNonBusyFailsImmediately(t *testing.T) {
	dir := t.TempDir()
	raw := filepath.Join(dir, "writable.dmg")
	for _, tc := range []struct {
		name string
		code int
		out  string
	}{
		{"other-error-exit-1", 1, "hdiutil: create failed - No space left on device"},
		{"exit-16-without-busy-message", 16, "hdiutil: create failed - Permission denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			run := func(name string, args ...string) ([]byte, error) {
				calls++
				return []byte(tc.out), exitCodeError{code: tc.code, err: errors.New("exit")}
			}
			err := createDMGImage(context.Background(), raw, "Demo", filepath.Join(dir, "src"), run, func(_ context.Context, d time.Duration) error {
				t.Fatalf("unexpected wait of %s", d)
				return nil
			})
			if err == nil || calls != 1 || !strings.Contains(err.Error(), tc.out) {
				t.Fatalf("calls=%d, err=%v; want 1 call with %q", calls, err, tc.out)
			}
			if strings.Contains(err.Error(), "tried:") {
				t.Errorf("unexpected retry summary on immediate failure: %v", err)
			}
		})
	}
}

func TestDMGCreateRemovesPartialFile(t *testing.T) {
	dir := t.TempDir()
	raw := filepath.Join(dir, "writable.dmg")
	keep := filepath.Join(dir, "keep.txt")
	writeTestFile(t, keep, "untouched")
	calls := 0
	run := func(name string, args ...string) ([]byte, error) {
		calls++
		if calls == 1 {
			writeTestFile(t, raw, "partial")
			return []byte("hdiutil: create failed - Resource busy"), exitCodeError{code: 1, err: errors.New("exit status 1")}
		}
		if _, err := os.Stat(raw); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("partial output %s still exists before retry: %v", raw, err)
		}
		return nil, nil
	}
	err := createDMGImage(context.Background(), raw, "Demo", filepath.Join(dir, "src"), run, func(_ context.Context, _ time.Duration) error {
		return nil
	})
	if err != nil || calls != 2 {
		t.Fatalf("calls=%d, err=%v; want 2 calls with nil error", calls, err)
	}
	if data, err := os.ReadFile(keep); err != nil || string(data) != "untouched" {
		t.Errorf("sibling file modified: data=%q err=%v", data, err)
	}
}

func TestDMGCreateCancelDuringWait(t *testing.T) {
	dir := t.TempDir()
	raw := filepath.Join(dir, "writable.dmg")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	waiting := make(chan struct{})
	run := func(name string, args ...string) ([]byte, error) {
		calls++
		if calls == 1 {
			close(waiting)
			return []byte("hdiutil: create failed - Resource busy"), exitCodeError{code: 1, err: errors.New("exit status 1")}
		}
		t.Fatal("must not retry after context cancellation")
		return nil, nil
	}
	go func() {
		<-waiting
		time.Sleep(25 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	err := createDMGImage(ctx, raw, "Demo", filepath.Join(dir, "src"), run, waitWithContext)
	elapsed := time.Since(start)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want context.Canceled", err)
	}
	if calls != 1 {
		t.Errorf("calls=%d, want 1", calls)
	}
	if elapsed >= 500*time.Millisecond {
		t.Errorf("wait took %s after cancel, expected immediate stop", elapsed)
	}
}

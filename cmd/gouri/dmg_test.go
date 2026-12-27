package main

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	tmp, err := os.MkdirTemp(t.TempDir(), "gouri-dmg-")
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) ([]byte, error) {
		switch name {
		case "hdiutil":
			calls = append(calls, args[0])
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
	err = finishDMGVolume(tmp, "image.dmg", app, background, false, tauriutils.DefaultDmgConfig(), run)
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
	mount := filepath.Join("/Volumes", filepath.Base(work))
	var detached string
	run := func(name string, args ...string) ([]byte, error) {
		if name == "SetFile" {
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
			return []byte(strings.ReplaceAll(hfsAttachment, "MOUNT", mount)), nil
		case "detach":
			detached = args[1]
			return nil, nil
		}
		t.Fatalf("unexpected %s %v", name, args)
		return nil, nil
	}
	if err := finishDMGVolume(work, "image.dmg", "Demo.app", "", true, tauriutils.DefaultDmgConfig(), run); err != nil {
		t.Fatal(err)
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

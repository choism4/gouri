// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package info

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCheckMismatchedPackagesDeparture(t *testing.T) {
	// Same major, same minor -> silent.
	var warns []string
	err := CheckMismatchedPackages("/proj", CheckOptions{
		Counterparts: map[string]string{"@tauri-apps/api": "2.12.7"},
		LookupNPMVersions: func([]string, string) (map[string]string, error) {
			return map[string]string{"@tauri-apps/api": "2.12.9"}, nil
		},
		Warn: func(m string) { warns = append(warns, m) },
	})
	if err != nil || len(warns) != 0 {
		t.Fatalf("same minor: err=%v warns=%v", err, warns)
	}

	// Same major, older npm minor -> silent.
	err = CheckMismatchedPackages("/proj", CheckOptions{
		Counterparts: map[string]string{"@tauri-apps/api": "2.12.7"},
		LookupNPMVersions: func([]string, string) (map[string]string, error) {
			return map[string]string{"@tauri-apps/api": "2.11.0"}, nil
		},
		Warn: func(m string) { warns = append(warns, m) },
	})
	if err != nil || len(warns) != 0 {
		t.Fatalf("older minor must be silent: err=%v warns=%v", err, warns)
	}

	// Same major, newer npm minor -> warns, never fails build.
	err = CheckMismatchedPackages("/proj", CheckOptions{
		Counterparts: map[string]string{"@tauri-apps/api": "2.12.7"},
		LookupNPMVersions: func([]string, string) (map[string]string, error) {
			return map[string]string{"@tauri-apps/api": "2.13.0"}, nil
		},
		Warn: func(m string) { warns = append(warns, m) },
	})
	if err != nil || len(warns) != 1 || !strings.Contains(warns[0], "@tauri-apps/api (v2.13.0)") {
		t.Fatalf("newer minor: err=%v warns=%v", err, warns)
	}

	// Different major -> warns, never fails build; plugins without a counterpart version are skipped.
	warns = nil
	err = CheckMismatchedPackages("/proj", CheckOptions{
		Counterparts: map[string]string{
			"@tauri-apps/api":           "2.12.7",
			"@tauri-apps/plugin-dialog": "2.1.0",
		},
		LookupNPMVersions: func([]string, string) (map[string]string, error) {
			return map[string]string{
				"@tauri-apps/api":           "1.9.0",
				"@tauri-apps/plugin-dialog": "2.2.0",
				"@tauri-apps/plugin-fs":     "9.0.0", // no counterpart -> ignored
			}, nil
		},
		Warn: func(m string) { warns = append(warns, m) },
	})
	if err != nil || len(warns) != 1 {
		t.Fatalf("major mismatch + plugin: err=%v warns=%v", err, warns)
	}
	if !strings.Contains(warns[0], "@tauri-apps/api (v1.9.0)") || !strings.Contains(warns[0], "@tauri-apps/plugin-dialog (v2.2.0)") || strings.Contains(warns[0], "plugin-fs") {
		t.Fatalf("unexpected warning text: %q", warns[0])
	}

	// --ignore-version-mismatches silences warning completely.
	warns = nil
	err = CheckMismatchedPackages("/proj", CheckOptions{
		IgnoreVersionMismatches: true,
		Counterparts:            map[string]string{"@tauri-apps/api": "2.12.7"},
		LookupNPMVersions: func([]string, string) (map[string]string, error) {
			return map[string]string{"@tauri-apps/api": "9.9.9"}, nil
		},
		Warn: func(m string) { warns = append(warns, m) },
	})
	if err != nil || len(warns) != 0 {
		t.Fatalf("ignore flag must silence warning: err=%v warns=%v", err, warns)
	}

	// Lookup error is ignored and never stops a build.
	if err := CheckMismatchedPackages("/proj", CheckOptions{
		LookupNPMVersions: func([]string, string) (map[string]string, error) { return nil, errors.New("npm missing") },
		Warn:              func(m string) { warns = append(warns, m) },
	}); err != nil || len(warns) != 0 {
		t.Fatalf("lookup error must not fail: err=%v warns=%v", err, warns)
	}
}

func TestYarnClassicAndBerryVersionParsing(t *testing.T) {
	// Yarn classic: line-delimited JSON with data.trees[].name.
	classic := strings.Join([]string{
		`{"type":"info","data":"ignored"}`,
		`{"type":"tree","data":{"type":"list","trees":[{"name":"@tauri-apps/api@2.12.7","children":[]},{"name":"@tauri-apps/plugin-dialog@2.1.0","children":[]},{"name":"bad-entry","children":[]},{"name":"@tauri-apps/plugin-fs@notsemver","children":[]}]}}`,
	}, "\n")
	gotClassic := parseYarnClassicListJSON([]byte(classic))
	if gotClassic["@tauri-apps/api"] != "2.12.7" || gotClassic["@tauri-apps/plugin-dialog"] != "2.1.0" || len(gotClassic) != 2 {
		t.Fatalf("parseYarnClassicListJSON = %+v", gotClassic)
	}

	// Yarn berry: line-delimited JSON with value and children.Version.
	berry := strings.Join([]string{
		`{"value":"@tauri-apps/api@npm:2.13.0","children":{"Version":"2.13.0"}}`,
		`{"value":"unrelated@npm:9.9.9","children":{"Version":"9.9.9"}}`,
		`{"value":"@tauri-apps/plugin-dialog@npm:2.2.1","children":{"Version":"2.2.1"}}`,
		`{"value":"@tauri-apps/plugin-fs@npm:bad","children":{"Version":"not-semver"}}`,
	}, "\n")
	gotBerry := parseYarnBerryInfoJSON([]byte(berry), []string{"@tauri-apps/api", "@tauri-apps/plugin-dialog", "@tauri-apps/plugin-fs"})
	if gotBerry["@tauri-apps/api"] != "2.13.0" || gotBerry["@tauri-apps/plugin-dialog"] != "2.2.1" || len(gotBerry) != 2 {
		t.Fatalf("parseYarnBerryInfoJSON = %+v", gotBerry)
	}

	// Yarn flavor detection from version string.
	if got := yarnManagerFromVersion("1.22.22"); got != "yarn" {
		t.Fatalf("yarn 1.x = %q, want yarn", got)
	}
	if got := yarnManagerFromVersion("4.5.0"); got != "yarn-berry" {
		t.Fatalf("yarn 4.x = %q, want yarn-berry", got)
	}

	// Package manager detection from npm_config_user_agent and lockfiles.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "yarn.lock"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := detectPackageManager(dir, "", func() string { return "yarn-berry" }); got != "yarn-berry" {
		t.Fatalf("yarn.lock = %q, want yarn-berry", got)
	}
	if got := detectPackageManager(dir, "pnpm/9.0.0 npm/?", func() string { return "yarn" }); got != "pnpm" {
		t.Fatalf("user agent pnpm = %q, want pnpm", got)
	}
	if got := detectPackageManager(dir, "yarn/1.22.22", func() string { return "yarn" }); got != "yarn" {
		t.Fatalf("user agent yarn classic = %q, want yarn", got)
	}
	if got := detectPackageManager(dir, "yarn/4.5.0", func() string { return "yarn-berry" }); got != "yarn-berry" {
		t.Fatalf("user agent yarn berry = %q, want yarn-berry", got)
	}
}

func TestReadInstalledNPMVersions(t *testing.T) {
	if got, err := ReadInstalledNPMVersions([]string{"@tauri-apps/api"}, ""); err != nil || got != nil {
		t.Fatalf("empty dir: got=%v err=%v, want nil, nil", got, err)
	}
	if got, err := ReadInstalledNPMVersions(nil, t.TempDir()); err != nil || got != nil {
		t.Fatalf("empty packages: got=%v err=%v, want nil, nil", got, err)
	}
	noPkg := t.TempDir()
	if got, err := ReadInstalledNPMVersions([]string{"@tauri-apps/api"}, noPkg); err != nil || got != nil {
		t.Fatalf("no package.json: got=%v err=%v, want nil, nil", got, err)
	}

	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "package.json"), []byte(`{"name":"demo"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "package-lock.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	jsonOut := `{"dependencies":{"@tauri-apps/api":{"version":"2.12.7"}}}`
	if runtime.GOOS == "windows" {
		if err := os.WriteFile(filepath.Join(binDir, "npm.cmd"), []byte("@echo off\r\necho "+jsonOut+"\r\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	} else {
		script := "#!/bin/sh\nprintf '%s\\n' '" + jsonOut + "'\n"
		if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("npm_config_user_agent", "npm/10.0.0")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	got, err := ReadInstalledNPMVersions([]string{"@tauri-apps/api"}, proj)
	if err != nil {
		t.Fatalf("ReadInstalledNPMVersions: %v", err)
	}
	if got["@tauri-apps/api"] != "2.12.7" {
		t.Fatalf("got = %v, want @tauri-apps/api=2.12.7", got)
	}
}

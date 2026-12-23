// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package info

import (
	"errors"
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

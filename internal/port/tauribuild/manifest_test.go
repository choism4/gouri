// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

func TestArrayDiffUpstream(t *testing.T) {
	cases := []struct {
		current  []string
		expected []string
		want     featureDiff
	}{
		{nil, nil, featureDiff{}},
		{[]string{"a"}, nil, featureDiff{remove: []string{"a"}}},
		{[]string{"a"}, []string{"a"}, featureDiff{}},
		{[]string{"a", "b"}, []string{"a"}, featureDiff{remove: []string{"b"}}},
		{[]string{"a", "b"}, []string{"a", "c"}, featureDiff{remove: []string{"b"}, add: []string{"c"}}},
	}
	for _, tc := range cases {
		got := featuresDiff(tc.current, tc.expected)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("featuresDiff(%v, %v) = %+v, want %+v", tc.current, tc.expected, got, tc.want)
		}
	}
}

func TestCheckManifest(t *testing.T) {
	// Matching config passes; tray-icon is ignored.
	cfg := tauriutils.DefaultConfig()
	cfg.App.MacOSPrivateAPI = true
	manifest := CargoManifest{
		Dependencies: map[string]CargoDependency{
			"tauri": {Features: []string{"macos-private-api", "tray-icon", "custom-protocol"}},
		},
		BuildDependencies: map[string]CargoDependency{
			"tauri-build": {Features: []string{}},
		},
	}
	if err := CheckManifest(cfg, &manifest); err != nil {
		t.Fatalf("expected match, got %v", err)
	}

	// Both remove (singular) and add (plural) in target-specific deps.
	cfg2 := tauriutils.DefaultConfig()
	cfg2.App.MacOSPrivateAPI = true
	cfg2.App.Security.AssetProtocol.Enable = true
	cfg2.App.Security.Pattern = tauriutils.PatternKind{Use: "isolation"}
	manifest2 := CargoManifest{
		TargetDeps: map[string]CargoTargetDeps{
			"cfg(unix)": {
				Dependencies: map[string]CargoDependency{
					"tauri": {Features: []string{"isolation"}},
				},
			},
		},
	}
	err := CheckManifest(cfg2, &manifest2)
	if err == nil {
		t.Fatal("expected mismatch error")
	}
	if !strings.Contains(err.Error(), "add the `macos-private-api, protocol-asset` features") {
		t.Fatalf("unexpected error text: %q", err.Error())
	}

	// Plural remove + singular add.
	cfg3 := tauriutils.DefaultConfig()
	cfg3.App.MacOSPrivateAPI = true
	manifest3 := CargoManifest{
		Dependencies: map[string]CargoDependency{
			"tauri": {Features: []string{"isolation", "protocol-asset"}},
		},
	}
	err = CheckManifest(cfg3, &manifest3)
	if err == nil || !strings.Contains(err.Error(), "remove the `isolation, protocol-asset` features and add the `macos-private-api` feature") {
		t.Fatalf("unexpected error text: %v", err)
	}
}

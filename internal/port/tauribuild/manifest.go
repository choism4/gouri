// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-build 2.7.6, src/manifest.rs.
// Note: Cargo.toml dependency feature validation is a Cargo-only build concept.
// Go builds do not use Cargo.toml; callers either pass a ManifestParser or
// skip manifest checks when no Cargo.toml is present.

package tauribuild

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

type featureDiff struct {
	remove []string
	add    []string
}

type allowlistedDependency struct {
	name                  string
	alias                 string
	kind                  CargoDependencyKind
	allCLIManagedFeatures []string
	expectedFeatures      []string
}

// CheckManifest translates manifest::check from src/manifest.rs.
// It checks that `tauri-build` (build-dependencies) and `tauri` (dependencies)
// in manifest match the features implied by config.
// The manifest maps are mutated (matching upstream remove semantics).
func CheckManifest(config tauriutils.Config, manifest *CargoManifest) error {
	if manifest == nil {
		return fmt.Errorf("cargo manifest is nil")
	}

	var tauriBuildExpected []string
	if config.App.Security.Pattern.Use == "isolation" {
		tauriBuildExpected = []string{"isolation"}
	}

	var allTauriFeatures []string
	for _, f := range tauriutils.AllFeatures() {
		if f != "tray-icon" {
			allTauriFeatures = append(allTauriFeatures, f)
		}
	}
	var expectedTauriFeatures []string
	for _, f := range config.App.Features() {
		if f != "tray-icon" {
			expectedTauriFeatures = append(expectedTauriFeatures, f)
		}
	}

	dependencies := []allowlistedDependency{
		{
			name:                  "tauri-build",
			kind:                  CargoDependencyBuild,
			allCLIManagedFeatures: []string{"isolation"},
			expectedFeatures:      tauriBuildExpected,
		},
		{
			name:                  "tauri",
			kind:                  CargoDependencyNormal,
			allCLIManagedFeatures: allTauriFeatures,
			expectedFeatures:      expectedTauriFeatures,
		},
	}

	for _, meta := range dependencies {
		name := meta.name
		deps := findDependency(manifest, meta.name, meta.kind)
		if len(deps) == 0 && meta.alias != "" {
			deps = findDependency(manifest, meta.alias, meta.kind)
			name = meta.alias
		}
		for _, dep := range deps {
			if err := checkFeatures(dep, meta); err != nil {
				return fmt.Errorf("\n      The `%s` dependency features on the `Cargo.toml` file does not match the allowlist defined under `tauri.conf.json`.\n      Please run `tauri dev` or `tauri build` or %s.\n    ", name, err.Error())
			}
		}
	}
	return nil
}

func findDependency(manifest *CargoManifest, name string, kind CargoDependencyKind) []CargoDependency {
	var topMap map[string]CargoDependency
	switch kind {
	case CargoDependencyBuild:
		topMap = manifest.BuildDependencies
	default:
		topMap = manifest.Dependencies
	}
	if dep, ok := topMap[name]; ok {
		delete(topMap, name)
		return []CargoDependency{dep}
	}

	// Sort target keys for deterministic iteration (upstream iterates HashMap/BTreeMap).
	keys := make([]string, 0, len(manifest.TargetDeps))
	for k := range manifest.TargetDeps {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var deps []CargoDependency
	for _, k := range keys {
		td := manifest.TargetDeps[k]
		var m map[string]CargoDependency
		switch kind {
		case CargoDependencyBuild:
			m = td.BuildDependencies
		default:
			m = td.Dependencies
		}
		if dep, ok := m[name]; ok {
			delete(m, name)
			deps = append(deps, dep)
		}
	}
	return deps
}

func featuresDiff(current, expected []string) featureDiff {
	var diff featureDiff
	for _, f := range current {
		if !slices.Contains(expected, f) {
			diff.remove = append(diff.remove, f)
		}
	}
	for _, f := range expected {
		if !slices.Contains(current, f) {
			diff.add = append(diff.add, f)
		}
	}
	return diff
}

func checkFeatures(dep CargoDependency, meta allowlistedDependency) error {
	var managed []string
	for _, f := range dep.Features {
		if slices.Contains(meta.allCLIManagedFeatures, f) {
			managed = append(managed, f)
		}
	}
	diff := featuresDiff(managed, meta.expectedFeatures)

	var b strings.Builder
	if len(diff.remove) > 0 {
		b.WriteString("remove the `")
		b.WriteString(strings.Join(diff.remove, ", "))
		if len(diff.remove) == 1 {
			b.WriteString("` feature")
		} else {
			b.WriteString("` features")
		}
		if len(diff.add) > 0 {
			b.WriteString(" and ")
		}
	}
	if len(diff.add) > 0 {
		b.WriteString("add the `")
		b.WriteString(strings.Join(diff.add, ", "))
		if len(diff.add) == 1 {
			b.WriteString("` feature")
		} else {
			b.WriteString("` features")
		}
	}
	if b.Len() > 0 {
		return fmt.Errorf("%s", b.String())
	}
	return nil
}

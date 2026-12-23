// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-cli 2.12.6, src/info/plugins.rs (check_mismatched_packages
// and installed_tauri_packages).
//
// Intentional Gouri departure (see port/ARCHITECTURE.md):
//   - There are no Cargo crates in a Go project, so npm packages are compared
//     against the pinned Tauri version in port/upstream.json (2.12.7) for
//     @tauri-apps/api, and against a plugin's documented Go counterpart version
//     when one exists (plugins without a Go counterpart version are skipped).
//   - Emits a warning only when the major version differs or the npm minor
//     version is newer than Gouri's. An older minor version is silent.
//   - Never stops a build; --ignore-version-mismatches silences the warning.

package info

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// DefaultTauriVersion matches the pinned "tauri" version in port/upstream.json.
const DefaultTauriVersion = "2.12.7"

// KnownPlugins mirrors crate::helpers::plugins::known_plugins (non-rust-only
// plugin names that publish @tauri-apps/plugin-<name> npm packages).
var KnownPlugins = []string{
	"authenticator",
	"autostart",
	"barcode-scanner",
	"biometric",
	"cli",
	"clipboard-manager",
	"deep-link",
	"dialog",
	"fs",
	"geolocation",
	"global-shortcut",
	"haptics",
	"http",
	"log",
	"nfc",
	"notification",
	"opener",
	"os",
	"positioner",
	"process",
	"shell",
	"sql",
	"store",
	"stronghold",
	"updater",
	"upload",
	"websocket",
	"window-state",
}

// DefaultCounterparts maps npm package names to the upstream version Gouri
// implements. No @tauri-apps/plugin-* Go counterparts currently declare a
// pinned plugin version in port/upstream.json, so only @tauri-apps/api is
// populated by default.
func DefaultCounterparts() map[string]string {
	return map[string]string{
		"@tauri-apps/api": DefaultTauriVersion,
	}
}

// SemVer holds parsed major.minor.patch integers (ignoring prerelease/build tags).
type SemVer struct {
	Major int
	Minor int
	Patch int
}

// ParseSemVer parses a semantic version string such as "2.12.7" or "2.13.0-beta.1".
func ParseSemVer(raw string) (SemVer, error) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return SemVer{}, fmt.Errorf("invalid semver %q", raw)
	}
	maj, err := strconv.Atoi(parts[0])
	if err != nil {
		return SemVer{}, fmt.Errorf("invalid semver major in %q: %w", raw, err)
	}
	min, err := strconv.Atoi(parts[1])
	if err != nil {
		return SemVer{}, fmt.Errorf("invalid semver minor in %q: %w", raw, err)
	}
	var patch int
	if len(parts) >= 3 && parts[2] != "" {
		patch, err = strconv.Atoi(parts[2])
		if err != nil {
			return SemVer{}, fmt.Errorf("invalid semver patch in %q: %w", raw, err)
		}
	}
	return SemVer{Major: maj, Minor: min, Patch: patch}, nil
}

// InstalledPackage mirrors crate::info::plugins::InstalledPackage for Gouri.
type InstalledPackage struct {
	NPMName      string
	NPMVersion   SemVer
	GouriName    string
	GouriVersion SemVer
}

// IsIncompatible reports whether the npm package has a different major version
// or a newer minor version than Gouri's counterpart. Older minor versions are
// allowed and return false.
func (p InstalledPackage) IsIncompatible() bool {
	if p.NPMVersion.Major != p.GouriVersion.Major {
		return true
	}
	return p.NPMVersion.Minor > p.GouriVersion.Minor
}

// CheckOptions configures CheckMismatchedPackages.
type CheckOptions struct {
	IgnoreVersionMismatches bool
	// Counterparts maps npm package name -> Gouri version string.
	// Defaults to DefaultCounterparts().
	Counterparts map[string]string
	// LookupNPMVersions resolves installed npm versions for the given package
	// names inside frontendDir. Defaults to ReadInstalledNPMVersions.
	LookupNPMVersions func(packages []string, frontendDir string) (map[string]string, error)
	// Warn receives the formatted mismatch warning message.
	Warn func(string)
}

// CheckMismatchedPackages reads resolved versions of @tauri-apps/api and known
// @tauri-apps/plugin-<name> packages, compares them against Gouri counterparts,
// and writes a warning if any major differs or npm minor is newer than Gouri's.
// It never fails a build (always returns nil). When IgnoreVersionMismatches is
// true it returns immediately without warning.
func CheckMismatchedPackages(frontendDir string, opts CheckOptions) error {
	if opts.IgnoreVersionMismatches {
		return nil
	}
	counterparts := opts.Counterparts
	if counterparts == nil {
		counterparts = DefaultCounterparts()
	}
	if len(counterparts) == 0 {
		return nil
	}

	npmNames := make([]string, 0, 1+len(KnownPlugins))
	npmNames = append(npmNames, "@tauri-apps/api")
	for _, p := range KnownPlugins {
		npmNames = append(npmNames, "@tauri-apps/plugin-"+p)
	}

	lookup := opts.LookupNPMVersions
	if lookup == nil {
		lookup = ReadInstalledNPMVersions
	}
	installed, err := lookup(npmNames, frontendDir)
	if err != nil || len(installed) == 0 {
		return nil
	}

	var mismatched []InstalledPackage
	for _, npmName := range npmNames {
		gouriRaw, ok := counterparts[npmName]
		if !ok || gouriRaw == "" {
			continue
		}
		npmRaw, ok := installed[npmName]
		if !ok || npmRaw == "" {
			continue
		}
		gouriVer, err := ParseSemVer(gouriRaw)
		if err != nil {
			continue
		}
		npmVer, err := ParseSemVer(npmRaw)
		if err != nil {
			continue
		}
		pkg := InstalledPackage{
			NPMName:      npmName,
			NPMVersion:   npmVer,
			GouriName:    gouriLabel(npmName),
			GouriVersion: gouriVer,
		}
		if pkg.IsIncompatible() {
			mismatched = append(mismatched, pkg)
		}
	}
	if len(mismatched) == 0 {
		return nil
	}
	sort.Slice(mismatched, func(i, j int) bool {
		return mismatched[i].NPMName < mismatched[j].NPMName
	})

	lines := make([]string, 0, len(mismatched))
	for _, p := range mismatched {
		lines = append(lines, fmt.Sprintf(
			"%s (v%d.%d.%d) : %s (v%d.%d.%d)",
			p.GouriName, p.GouriVersion.Major, p.GouriVersion.Minor, p.GouriVersion.Patch,
			p.NPMName, p.NPMVersion.Major, p.NPMVersion.Minor, p.NPMVersion.Patch,
		))
	}
	msg := "Found version mismatched packages. The NPM package has a different major or newer minor version than Gouri:\n" + strings.Join(lines, "\n")
	if opts.Warn != nil {
		opts.Warn(msg)
	}
	return nil
}

func gouriLabel(npmName string) string {
	if npmName == "@tauri-apps/api" {
		return "tauri"
	}
	return "gouri-plugin-" + strings.TrimPrefix(npmName, "@tauri-apps/plugin-")
}

// ReadInstalledNPMVersions queries the project's detected Node package manager
// (npm, pnpm, yarn classic, yarn berry, bun, or deno) matching tauri-cli 2.12.6
// src/helpers/npm.rs::current_package_versions.
func ReadInstalledNPMVersions(packages []string, frontendDir string) (map[string]string, error) {
	if frontendDir == "" || len(packages) == 0 {
		return nil, nil
	}
	// If no package.json exists, skip spawning a package manager.
	if _, err := os.Stat(filepath.Join(frontendDir, "package.json")); err != nil {
		return nil, nil
	}
	pm := detectPackageManager(frontendDir, os.Getenv("npm_config_user_agent"), detectYarnOrBerry)
	switch pm {
	case "pnpm":
		args := append([]string{"list"}, packages...)
		args = append(args, "--json", "--depth=0")
		return runListJSON(frontendDir, "pnpm", args, true)
	case "yarn":
		args := append([]string{"list"}, packages...)
		args = append(args, "--json", "--depth=0")
		cmd := exec.Command("yarn", args...)
		cmd.Dir = frontendDir
		out, err := cmd.Output()
		if err != nil {
			return nil, nil
		}
		return parseYarnClassicListJSON(out), nil
	case "yarn-berry":
		cmd := exec.Command("yarn", "info", "--json")
		cmd.Dir = frontendDir
		out, err := cmd.Output()
		if err != nil {
			return nil, nil
		}
		return parseYarnBerryInfoJSON(out, packages), nil
	default:
		args := append([]string{"list"}, packages...)
		args = append(args, "--json", "--depth=0")
		return runListJSON(frontendDir, "npm", args, false)
	}
}

func detectYarnOrBerry() string {
	cmd := exec.Command("yarn", "--version")
	out, err := cmd.Output()
	if err != nil {
		return "yarn"
	}
	return yarnManagerFromVersion(strings.TrimSpace(string(out)))
}

func yarnManagerFromVersion(version string) string {
	if len(version) > 0 && version[0] > '1' {
		return "yarn-berry"
	}
	return "yarn"
}

// detectPackageManager mirrors PackageManager::from_project (src/helpers/npm.rs:69-113).
func detectPackageManager(frontendDir, userAgent string, yarnFlavor func() string) string {
	if yarnFlavor == nil {
		yarnFlavor = func() string { return "yarn" }
	}
	switch {
	case strings.HasPrefix(userAgent, "pnpm/"):
		return "pnpm"
	case strings.HasPrefix(userAgent, "deno/"):
		return "deno"
	case strings.HasPrefix(userAgent, "bun/"):
		return "bun"
	case strings.HasPrefix(userAgent, "yarn/"):
		return yarnFlavor()
	case strings.HasPrefix(userAgent, "npm/"):
		return "npm"
	}
	entries, err := os.ReadDir(frontendDir)
	if err != nil {
		return "npm"
	}
	for _, entry := range entries {
		switch entry.Name() {
		case "package-lock.json":
			return "npm"
		case "pnpm-lock.yaml":
			return "pnpm"
		case "yarn.lock":
			return yarnFlavor()
		case "bun.lock", "bun.lockb":
			return "bun"
		case "deno.lock":
			return "deno"
		}
	}
	return "npm"
}

// parseYarnClassicListJSON mirrors yarn_package_versions (src/helpers/npm.rs:355-408).
func parseYarnClassicListJSON(stdout []byte) map[string]string {
	type yarnListTree struct {
		Name string `json:"name"`
	}
	type yarnListData struct {
		Trees []yarnListTree `json:"trees"`
	}
	type yarnListOutput struct {
		Data yarnListData `json:"data"`
	}
	versions := make(map[string]string)
	for _, line := range strings.Split(string(stdout), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var out yarnListOutput
		if err := json.Unmarshal([]byte(line), &out); err != nil || out.Data.Trees == nil {
			continue
		}
		for _, tree := range out.Data.Trees {
			idx := strings.LastIndex(tree.Name, "@")
			if idx <= 0 || idx+1 >= len(tree.Name) {
				continue
			}
			name, ver := tree.Name[:idx], tree.Name[idx+1:]
			if _, err := ParseSemVer(ver); err == nil {
				versions[name] = ver
			}
		}
		return versions
	}
	return versions
}

// parseYarnBerryInfoJSON mirrors yarn_berry_package_versions (src/helpers/npm.rs:410-459).
func parseYarnBerryInfoJSON(stdout []byte, packages []string) map[string]string {
	type yarnBerryChildren struct {
		Version string `json:"Version"`
	}
	type yarnBerryInfoOutput struct {
		Value    string            `json:"value"`
		Children yarnBerryChildren `json:"children"`
	}
	wanted := make(map[string]bool, len(packages))
	for _, p := range packages {
		wanted[p] = true
	}
	versions := make(map[string]string)
	for _, line := range strings.Split(string(stdout), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var out yarnBerryInfoOutput
		if err := json.Unmarshal([]byte(line), &out); err != nil || out.Value == "" {
			continue
		}
		idx := strings.LastIndex(out.Value, "@")
		if idx <= 0 {
			continue
		}
		name := out.Value[:idx]
		if !wanted[name] {
			continue
		}
		ver := out.Children.Version
		if _, err := ParseSemVer(ver); err == nil {
			versions[name] = ver
		}
	}
	return versions
}

type listOutput struct {
	Dependencies    map[string]struct{ Version string `json:"version"` } `json:"dependencies"`
	DevDependencies map[string]struct{ Version string `json:"version"` } `json:"devDependencies"`
}

func runListJSON(frontendDir, bin string, args []string, isArray bool) (map[string]string, error) {
	cmd := exec.Command(bin, args...)
	cmd.Dir = frontendDir
	out, err := cmd.Output()
	if err != nil {
		return nil, nil
	}
	var parsed listOutput
	if isArray {
		var arr []listOutput
		if err := json.Unmarshal(out, &arr); err != nil || len(arr) == 0 {
			return nil, nil
		}
		parsed = arr[0]
	} else {
		if err := json.Unmarshal(out, &parsed); err != nil {
			return nil, nil
		}
	}
	versions := make(map[string]string, len(parsed.Dependencies)+len(parsed.DevDependencies))
	for k, v := range parsed.Dependencies {
		if v.Version != "" {
			versions[k] = v.Version
		}
	}
	for k, v := range parsed.DevDependencies {
		if v.Version != "" {
			versions[k] = v.Version
		}
	}
	return versions, nil
}

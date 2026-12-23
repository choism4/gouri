// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/plugin/mod.rs.
// Not connected to cmd/gouri (library entry points only).

package plugin

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/choism4/gouri/internal/port/toml"
)

// PluginIosFramework mirrors tauri_cli::plugin::PluginIosFramework.
type PluginIosFramework int

const (
	// PluginIosFrameworkSpm selects the Swift Package Manager project template (default).
	PluginIosFrameworkSpm PluginIosFramework = iota
	// PluginIosFrameworkXcode selects the Xcode project template.
	PluginIosFrameworkXcode
)

// String mirrors Display for PluginIosFramework.
func (f PluginIosFramework) String() string {
	switch f {
	case PluginIosFrameworkSpm:
		return "spm"
	case PluginIosFrameworkXcode:
		return "xcode"
	default:
		return "spm"
	}
}

// ParsePluginIosFramework parses "spm" or "xcode".
func ParsePluginIosFramework(s string) (PluginIosFramework, error) {
	switch s {
	case "spm":
		return PluginIosFrameworkSpm, nil
	case "xcode":
		return PluginIosFrameworkXcode, nil
	default:
		return PluginIosFrameworkSpm, fmt.Errorf("invalid iOS framework %q (expected \"spm\" or \"xcode\")", s)
	}
}

// InferPluginName mirrors infer_plugin_name in src/plugin/mod.rs.
// If Cargo.toml exists in directory, parses [package].name; otherwise uses
// the directory base name. Strips a leading "tauri-plugin-" prefix if present.
func InferPluginName(directory string) (string, error) {
	resolvedDir, err := resolveDirectory(directory, false)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("failed to resolve directory %s: %w", directory, err)
		}
		return strings.TrimPrefix(rustFileName(directory), "tauri-plugin-"), nil
	}
	return inferPluginName(resolvedDir, directory)
}

func inferPluginName(resolvedDir, directory string) (string, error) {
	cargoTOMLPath := rustPathJoin(resolvedDir, "Cargo.toml")
	var name string
	if _, err := os.Stat(cargoTOMLPath); err == nil {
		contents, err := os.ReadFile(cargoTOMLPath)
		if err != nil {
			return "", fmt.Errorf("failed to read Cargo manifest %s: %w", cargoTOMLPath, err)
		}
		parsed, err := parseCargoPackageName(string(contents))
		if err != nil {
			return "", fmt.Errorf("failed to parse Cargo.toml: %w", err)
		}
		name = parsed
	} else if os.IsNotExist(err) {
		name = rustFileName(directory)
	} else {
		return "", fmt.Errorf("failed to stat Cargo manifest %s: %w", cargoTOMLPath, err)
	}
	return strings.TrimPrefix(name, "tauri-plugin-"), nil
}

// rustFileName mirrors Path::file_name().unwrap_or_default().to_string_lossy().
func rustFileName(p string) string {
	for p != "." {
		parent, name, ok := splitLastComponentNoClean(p)
		if !ok || name == ".." {
			return ""
		}
		if name != "." {
			return name
		}
		p = parent
	}
	return ""
}

// parseCargoPackageName extracts package.name from a Cargo.toml string using
// internal/port/toml, matching toml::from_str::<toml::Value> in src/plugin/mod.rs.
func parseCargoPackageName(src string) (string, error) {
	parsed, err := toml.Parse(src)
	if err != nil {
		return "", err
	}
	pkgVal, ok := parsed.Get("package")
	if !ok {
		return "", nil
	}
	pkgTbl, ok := pkgVal.(*toml.Table)
	if !ok {
		return "", nil
	}
	nameVal, ok := pkgTbl.Get("name")
	if !ok {
		return "", nil
	}
	// Non-string package.name yields "" (matching upstream `.as_str().unwrap_or_default()`).
	if sv, ok := nameVal.(toml.StringValue); ok {
		return string(sv), nil
	}
	return "", nil
}

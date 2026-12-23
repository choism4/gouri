// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/plugin/mod.rs.
// Not connected to cmd/gouri (library entry points only).

package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	cargoTOMLPath := filepath.Join(directory, "Cargo.toml")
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
	cleaned := filepath.Clean(p)
	if cleaned == "." || cleaned == string(filepath.Separator) {
		return ""
	}
	vol := filepath.VolumeName(cleaned)
	if cleaned == vol+string(filepath.Separator) || cleaned == vol {
		return ""
	}
	return filepath.Base(cleaned)
}

// parseCargoPackageName extracts package.name from a Cargo.toml string while
// rejecting malformed TOML table headers and malformed string values.
func parseCargoPackageName(src string) (string, error) {
	// Reject UTF-8/BOM edge? TOML allows valid UTF-8 with optional LF/CRLF.
	var section string
	var name string
	found := false
	inMultiline := false
	multilineDelim := ""

	lines := strings.Split(src, "\n")
	for lineNo, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		if inMultiline {
			if strings.Contains(line, multilineDelim) {
				inMultiline = false
			}
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[[") {
			end := strings.Index(trimmed, "]]")
			if end < 0 {
				return "", fmt.Errorf("line %d: unterminated array table header", lineNo+1)
			}
			rest := stripTOMLComment(trimmed[end+2:])
			if strings.TrimSpace(rest) != "" {
				return "", fmt.Errorf("line %d: unexpected trailing text after table header", lineNo+1)
			}
			section = strings.TrimSpace(trimmed[2:end])
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			end := strings.Index(trimmed, "]")
			if end < 0 {
				return "", fmt.Errorf("line %d: unterminated table header", lineNo+1)
			}
			rest := stripTOMLComment(trimmed[end+1:])
			if strings.TrimSpace(rest) != "" {
				return "", fmt.Errorf("line %d: unexpected trailing text after table header", lineNo+1)
			}
			section = strings.TrimSpace(trimmed[1:end])
			continue
		}
		eq := indexUnquoted(trimmed, '=')
		if eq < 0 {
			return "", fmt.Errorf("line %d: expected '=' in key/value pair", lineNo+1)
		}
		key := strings.TrimSpace(trimmed[:eq])
		valRaw := strings.TrimSpace(trimmed[eq+1:])
		if key == "" {
			return "", fmt.Errorf("line %d: empty key", lineNo+1)
		}
		if strings.HasPrefix(valRaw, `"""`) {
			after := valRaw[3:]
			if !strings.Contains(after, `"""`) {
				inMultiline = true
				multilineDelim = `"""`
			}
			continue
		}
		if strings.HasPrefix(valRaw, "'''") {
			after := valRaw[3:]
			if !strings.Contains(after, "'''") {
				inMultiline = true
				multilineDelim = "'''"
			}
			continue
		}
		val := strings.TrimSpace(stripTOMLComment(valRaw))
		isPackageName := (section == "package" && key == "name") || (section == "" && key == "package.name")
		if !isPackageName {
			continue
		}
		if found {
			return "", fmt.Errorf("line %d: duplicate key package.name", lineNo+1)
		}
		s, ok, err := parseTOMLString(val)
		if err != nil {
			return "", fmt.Errorf("line %d: %w", lineNo+1, err)
		}
		if ok {
			name = s
		}
		found = true
	}
	if inMultiline {
		return "", fmt.Errorf("unterminated multiline string")
	}
	return name, nil
}

func indexUnquoted(s string, target byte) int {
	inBasic := false
	inLiteral := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inBasic {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				inBasic = false
			}
			continue
		}
		if inLiteral {
			if c == '\'' {
				inLiteral = false
			}
			continue
		}
		if c == '"' {
			inBasic = true
		} else if c == '\'' {
			inLiteral = true
		} else if c == '#' {
			return -1
		} else if c == target {
			return i
		}
	}
	return -1
}

func stripTOMLComment(s string) string {
	inBasic := false
	inLiteral := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inBasic {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				inBasic = false
			}
			continue
		}
		if inLiteral {
			if c == '\'' {
				inLiteral = false
			}
			continue
		}
		if c == '"' {
			inBasic = true
		} else if c == '\'' {
			inLiteral = true
		} else if c == '#' {
			return s[:i]
		}
	}
	return s
}

func parseTOMLString(val string) (string, bool, error) {
	if len(val) == 0 {
		return "", false, fmt.Errorf("empty value")
	}
	if val[0] == '"' {
		if len(val) < 2 || val[len(val)-1] != '"' {
			return "", false, fmt.Errorf("unterminated basic string")
		}
		s, err := strconv.Unquote(val)
		if err != nil {
			return "", false, fmt.Errorf("invalid basic string: %w", err)
		}
		return s, true, nil
	}
	if val[0] == '\'' {
		if len(val) < 2 || val[len(val)-1] != '\'' {
			return "", false, fmt.Errorf("unterminated literal string")
		}
		return val[1 : len(val)-1], true, nil
	}
	// Non-string package.name yields "" (matching upstream `.as_str().unwrap_or_default()`).
	return "", false, nil
}

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4 src/config/parse.rs.

package tauriutils

import (
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/toml"
)

// FormatOptions selects which optional configuration formats are enabled for
// discovery and parsing, matching tauri-utils 2.10.4 Cargo features:
//   - tauri-build 2.7.6 defaults to JSON only (DefaultBuildFormats);
//     optional `config-json5` and `config-toml` features enable the others.
//   - tauri-cli 2.12.6 enables both JSON5 and TOML (CLIFormats).
type FormatOptions struct {
	JSON5 bool
	TOML  bool
}

var (
	// DefaultBuildFormats matches tauri-build 2.7.6 default features (JSON only).
	DefaultBuildFormats = FormatOptions{}
	// CLIFormats matches tauri-cli 2.12.6 features (JSON, JSON5, and TOML).
	CLIFormats = FormatOptions{JSON5: true, TOML: true}
)

func (o FormatOptions) enabledFormats() []ConfigFormat {
	out := make([]ConfigFormat, 0, 3)
	out = append(out, ConfigFormatJSON)
	if o.JSON5 {
		out = append(out, ConfigFormatJSON5)
	}
	if o.TOML {
		out = append(out, ConfigFormatTOML)
	}
	return out
}

func currentFormatOptions() FormatOptions {
	var opts FormatOptions
	for _, f := range EnabledFormats {
		switch f {
		case ConfigFormatJSON5:
			opts.JSON5 = true
		case ConfigFormatTOML:
			opts.TOML = true
		}
	}
	return opts
}

// ExtensionsSupported lists all extensions that may be supported.
var ExtensionsSupported = []string{"json", "json5", "toml"}

// SupportedFormats lists all configuration formats that may be supported.
var SupportedFormats = []ConfigFormat{ConfigFormatJSON, ConfigFormatJSON5, ConfigFormatTOML}

// EnabledFormats lists all enabled configuration formats (JSON, JSON5, TOML).
var EnabledFormats = []ConfigFormat{ConfigFormatJSON, ConfigFormatJSON5, ConfigFormatTOML}

// ConfigFormat enumerates the available Tauri configuration file formats.
type ConfigFormat int

const (
	ConfigFormatJSON ConfigFormat = iota
	ConfigFormatJSON5
	ConfigFormatTOML
)

// IntoFileName maps the config format to its base file name.
func (f ConfigFormat) IntoFileName() string {
	switch f {
	case ConfigFormatJSON:
		return "tauri.conf.json"
	case ConfigFormatJSON5:
		return "tauri.conf.json5"
	case ConfigFormatTOML:
		return "Tauri.toml"
	default:
		return ""
	}
}

func (f ConfigFormat) intoPlatformFileName(target Target) string {
	switch f {
	case ConfigFormatJSON:
		switch target {
		case TargetMacOS:
			return "tauri.macos.conf.json"
		case TargetWindows:
			return "tauri.windows.conf.json"
		case TargetLinux:
			return "tauri.linux.conf.json"
		case TargetAndroid:
			return "tauri.android.conf.json"
		case TargetIos:
			return "tauri.ios.conf.json"
		}
	case ConfigFormatJSON5:
		switch target {
		case TargetMacOS:
			return "tauri.macos.conf.json5"
		case TargetWindows:
			return "tauri.windows.conf.json5"
		case TargetLinux:
			return "tauri.linux.conf.json5"
		case TargetAndroid:
			return "tauri.android.conf.json5"
		case TargetIos:
			return "tauri.ios.conf.json5"
		}
	case ConfigFormatTOML:
		switch target {
		case TargetMacOS:
			return "Tauri.macos.toml"
		case TargetWindows:
			return "Tauri.windows.toml"
		case TargetLinux:
			return "Tauri.linux.toml"
		case TargetAndroid:
			return "Tauri.android.toml"
		case TargetIos:
			return "Tauri.ios.toml"
		}
	}
	return ""
}

// ConfigErrorKind identifies the ConfigError variant.
type ConfigErrorKind int

const (
	ConfigErrorFormatJSON ConfigErrorKind = iota
	ConfigErrorFormatJSON5
	ConfigErrorFormatTOML
	ConfigErrorUnsupportedFormat
	ConfigErrorDisabledFormat
	ConfigErrorIO
)

// ConfigError represents errors returned while reading or parsing Tauri config files.
// Mirrors tauri_utils::config::parse::ConfigError.
type ConfigError struct {
	Kind      ConfigErrorKind
	Path      string
	Extension string
	Feature   string
	Err       error
}

// Error implements error with upstream thiserror display strings.
func (e *ConfigError) Error() string {
	switch e.Kind {
	case ConfigErrorFormatJSON:
		return fmt.Sprintf("unable to parse JSON Tauri config file at %s because %s", e.Path, e.Err)
	case ConfigErrorFormatJSON5:
		return fmt.Sprintf("unable to parse JSON5 Tauri config file at %s because %s", e.Path, e.Err)
	case ConfigErrorFormatTOML:
		return fmt.Sprintf("unable to parse toml Tauri config file at %s because %s", e.Path, e.Err)
	case ConfigErrorUnsupportedFormat:
		return fmt.Sprintf("unsupported format encountered %s", e.Extension)
	case ConfigErrorDisabledFormat:
		return fmt.Sprintf("supported (but disabled) format encountered %s - try enabling `%s` ", e.Extension, e.Feature)
	case ConfigErrorIO:
		return fmt.Sprintf("unable to read Tauri config file at %s because %s", e.Path, e.Err)
	default:
		return fmt.Sprint(e.Err)
	}
}

// Unwrap returns the underlying error, if any.
func (e *ConfigError) Unwrap() error { return e.Err }

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func withFileName(path, name string) string {
	return filepath.Join(filepath.Dir(path), name)
}

func pathExtension(path string) string {
	ext := filepath.Ext(path)
	if len(ext) > 0 && ext[0] == '.' {
		return ext[1:]
	}
	return ""
}

// FolderHasConfigurationFile reports whether folder contains any base or target
// platform configuration file (all six file names regardless of enabled formats,
// matching src/config/parse.rs:140-150).
func FolderHasConfigurationFile(target Target, folder string) bool {
	for _, f := range SupportedFormats {
		if pathExists(filepath.Join(folder, f.IntoFileName())) ||
			pathExists(filepath.Join(folder, f.intoPlatformFileName(target))) {
			return true
		}
	}
	return false
}

// FolderHasConfigurationFileWithFormats matches src/config/parse.rs:140-150,
// which recognizes all six configuration file names regardless of opts.
func FolderHasConfigurationFileWithFormats(target Target, folder string, _ FormatOptions) bool {
	return FolderHasConfigurationFile(target, folder)
}

// IsConfigurationFile reports whether path's file name is a Tauri configuration
// file for target (all six file names regardless of enabled formats, matching
// src/config/parse.rs:152-163).
func IsConfigurationFile(target Target, path string) bool {
	base := filepath.Base(path)
	for _, f := range SupportedFormats {
		if base == f.IntoFileName() || base == f.intoPlatformFileName(target) {
			return true
		}
	}
	return false
}

// IsConfigurationFileWithFormats matches src/config/parse.rs:152-163, which
// recognizes all six configuration file names regardless of opts.
func IsConfigurationFileWithFormats(target Target, path string, _ FormatOptions) bool {
	return IsConfigurationFile(target, path)
}

// ReadFrom reads the base configuration and optional platform-specific overlay
// from rootDir using EnabledFormats, merging them with RFC 7396 JSON Merge Patch.
func ReadFrom(target Target, rootDir string) (any, []string, error) {
	return ReadFromWithFormats(target, rootDir, currentFormatOptions())
}

// ReadFromWithFormats reads the base configuration and optional platform-specific
// overlay from rootDir using opts, merging them with RFC 7396 JSON Merge Patch.
func ReadFromWithFormats(target Target, rootDir string, opts FormatOptions) (any, []string, error) {
	cfg, cfgPath, err := ParseValueWithFormats(target, filepath.Join(rootDir, "tauri.conf.json"), opts)
	if err != nil {
		return nil, nil, err
	}
	paths := []string{cfgPath}
	platCfg, platPath, found, err := ReadPlatformWithFormats(target, rootDir, opts)
	if err != nil {
		return nil, nil, err
	}
	if found {
		paths = append(paths, platPath)
		Merge(&cfg, platCfg)
	}
	return cfg, paths, nil
}

// ReadPlatform reads the platform-specific configuration file from rootDir if present,
// using EnabledFormats.
func ReadPlatform(target Target, rootDir string) (any, string, bool, error) {
	return ReadPlatformWithFormats(target, rootDir, currentFormatOptions())
}

// ReadPlatformWithFormats reads the platform-specific configuration file from rootDir
// if present, using opts.
func ReadPlatformWithFormats(target Target, rootDir string, opts FormatOptions) (any, string, bool, error) {
	platPath := filepath.Join(rootDir, ConfigFormatJSON.intoPlatformFileName(target))
	if DoesSupportedFileNameExistWithFormats(target, platPath, opts) {
		val, used, err := ParseValueWithFormats(target, platPath, opts)
		if err != nil {
			return nil, "", false, err
		}
		return val, used, true, nil
	}
	return nil, "", false, nil
}

// DoesSupportedFileNameExist checks whether any format in EnabledFormats exists
// for path (either base or platform-specific, inferred from path's file name).
func DoesSupportedFileNameExist(target Target, path string) bool {
	return DoesSupportedFileNameExistWithFormats(target, path, currentFormatOptions())
}

// DoesSupportedFileNameExistWithFormats checks whether any format enabled in opts
// exists for path (either base or platform-specific, inferred from path's file name).
func DoesSupportedFileNameExistWithFormats(target Target, path string, opts FormatOptions) bool {
	sourceFileName := filepath.Base(path)
	formats := opts.enabledFormats()
	lookupPlatform := false
	for _, f := range formats {
		if sourceFileName == f.intoPlatformFileName(target) {
			lookupPlatform = true
			break
		}
	}
	for _, f := range formats {
		name := f.IntoFileName()
		if lookupPlatform {
			name = f.intoPlatformFileName(target)
		}
		if pathExists(withFileName(path, name)) {
			return true
		}
	}
	return false
}

// Parse parses a configuration file into Config using EnabledFormats, checking
// alternative formats according to upstream's hierarchy.
func Parse(target Target, path string) (Config, string, error) {
	return ParseWithFormats(target, path, currentFormatOptions())
}

// ParseWithFormats parses a configuration file into Config using opts.
// Matches src/config/parse.rs:285-327: when a .json file is present and opts.JSON5
// is true, typed JSON5 is attempted after typed JSON and wins if valid.
func ParseWithFormats(target Target, path string, opts FormatOptions) (Config, string, error) {
	json5Path, tomlPath, ext := resolveAltConfigPaths(target, path, opts)

	if pathExists(path) {
		raw, err := readConfigFile(path)
		if err != nil {
			return Config{}, "", err
		}
		cfg, jsonErr := ParseJSON(raw, path)
		if opts.JSON5 {
			if cfg5, err5 := ParseJSON5(raw, path); err5 == nil {
				return cfg5, path, nil
			}
		}
		if jsonErr != nil {
			return Config{}, "", jsonErr
		}
		return cfg, path, nil
	}
	if pathExists(json5Path) {
		if !opts.JSON5 {
			return Config{}, "", &ConfigError{Kind: ConfigErrorDisabledFormat, Extension: ".json5", Feature: "config-json5"}
		}
		raw, err := readConfigFile(json5Path)
		if err != nil {
			return Config{}, "", err
		}
		cfg, err := ParseJSON5(raw, json5Path)
		if err != nil {
			return Config{}, "", err
		}
		return cfg, json5Path, nil
	}
	if pathExists(tomlPath) {
		if !opts.TOML {
			return Config{}, "", &ConfigError{Kind: ConfigErrorDisabledFormat, Extension: ".toml", Feature: "config-toml"}
		}
		raw, err := readConfigFile(tomlPath)
		if err != nil {
			return Config{}, "", err
		}
		val, err := parseTOMLValue(raw, tomlPath)
		if err != nil {
			return Config{}, "", err
		}
		cfg, decErr := DecodeConfigValue(val)
		if decErr != nil {
			return Config{}, "", &ConfigError{Kind: ConfigErrorFormatTOML, Path: tomlPath, Err: decErr}
		}
		return cfg, tomlPath, nil
	}
	return Config{}, "", missingOrUnsupportedConfigError(path, ext)
}

// ParseValue parses a configuration file into a generic JSON value using EnabledFormats.
func ParseValue(target Target, path string) (any, string, error) {
	return ParseValueWithFormats(target, path, currentFormatOptions())
}

// ParseValueWithFormats parses a configuration file into a generic JSON value using opts.
func ParseValueWithFormats(target Target, path string, opts FormatOptions) (any, string, error) {
	json5Path, tomlPath, ext := resolveAltConfigPaths(target, path, opts)

	if pathExists(path) {
		raw, err := readConfigFile(path)
		if err != nil {
			return nil, "", err
		}
		val, jsonErr := ParseJSONValue(raw, path)
		if opts.JSON5 {
			if v5, err5 := ParseJSON5Value(raw, path); err5 == nil {
				return v5, path, nil
			}
		}
		if jsonErr != nil {
			return nil, "", jsonErr
		}
		return val, path, nil
	}
	if pathExists(json5Path) {
		if !opts.JSON5 {
			return nil, "", &ConfigError{Kind: ConfigErrorDisabledFormat, Extension: ".json5", Feature: "config-json5"}
		}
		raw, err := readConfigFile(json5Path)
		if err != nil {
			return nil, "", err
		}
		val, err := ParseJSON5Value(raw, json5Path)
		if err != nil {
			return nil, "", err
		}
		return val, json5Path, nil
	}
	if pathExists(tomlPath) {
		if !opts.TOML {
			return nil, "", &ConfigError{Kind: ConfigErrorDisabledFormat, Extension: ".toml", Feature: "config-toml"}
		}
		raw, err := readConfigFile(tomlPath)
		if err != nil {
			return nil, "", err
		}
		val, err := parseTOMLValue(raw, tomlPath)
		if err != nil {
			return nil, "", err
		}
		return val, tomlPath, nil
	}
	return nil, "", missingOrUnsupportedConfigError(path, ext)
}

func resolveAltConfigPaths(target Target, path string, opts FormatOptions) (json5Path, tomlPath, ext string) {
	fileName := filepath.Base(path)
	lookupPlatform := false
	for _, f := range opts.enabledFormats() {
		if fileName == f.intoPlatformFileName(target) {
			lookupPlatform = true
			break
		}
	}
	json5Name := ConfigFormatJSON5.IntoFileName()
	tomlName := ConfigFormatTOML.IntoFileName()
	if lookupPlatform {
		json5Name = ConfigFormatJSON5.intoPlatformFileName(target)
		tomlName = ConfigFormatTOML.intoPlatformFileName(target)
	}
	return withFileName(path, json5Name), withFileName(path, tomlName), pathExtension(path)
}

func missingOrUnsupportedConfigError(path, ext string) error {
	for _, s := range ExtensionsSupported {
		if ext == s {
			return &ConfigError{Kind: ConfigErrorIO, Path: path, Err: os.ErrNotExist}
		}
	}
	return &ConfigError{Kind: ConfigErrorUnsupportedFormat, Extension: ext}
}

// ParseJSON parses raw JSON text into a Config using strict serde_json rules
// (lone surrogate rejection, recursion limit 128, and duplicate struct field rejection).
func ParseJSON(raw, path string) (Config, error) {
	rawVal, err := decodeStrictJSONRaw([]byte(raw))
	if err != nil {
		return Config{}, &ConfigError{Kind: ConfigErrorFormatJSON, Path: path, Err: err}
	}
	cfg, err := DecodeConfigValue(rawVal)
	if err != nil {
		return Config{}, &ConfigError{Kind: ConfigErrorFormatJSON, Path: path, Err: err}
	}
	return cfg, nil
}

// ParseJSONValue parses raw JSON text into a generic JSON value (last key wins,
// lone surrogates rejected, recursion limit 128).
func ParseJSONValue(raw, path string) (any, error) {
	rawVal, err := decodeStrictJSONRaw([]byte(raw))
	if err != nil {
		return nil, &ConfigError{Kind: ConfigErrorFormatJSON, Path: path, Err: err}
	}
	return rawToGenericValue(rawVal), nil
}

// ParseJSON5 parses raw JSON5 text into a Config (duplicate struct field rejection
// and json5 0.4.1 float-to-integer deserialization).
func ParseJSON5(raw, path string) (Config, error) {
	rawVal, err := ParseJSON5Raw(raw)
	if err != nil {
		return Config{}, &ConfigError{Kind: ConfigErrorFormatJSON5, Path: path, Err: err}
	}
	cfg, err := DecodeConfigValue(rawVal)
	if err != nil {
		return Config{}, &ConfigError{Kind: ConfigErrorFormatJSON5, Path: path, Err: err}
	}
	return cfg, nil
}

// ParseJSON5Value parses raw JSON5 text into a generic JSON value (last key wins).
func ParseJSON5Value(raw, path string) (any, error) {
	val, err := ParseJSON5Any(raw)
	if err != nil {
		return nil, &ConfigError{Kind: ConfigErrorFormatJSON5, Path: path, Err: err}
	}
	return val, nil
}

// ParseTOMLValue exposes the same untyped TOML conversion to CLI config overlays.
func ParseTOMLValue(raw, path string) (any, error) { return parseTOMLValue(raw, path) }

func parseTOMLValue(raw, path string) (any, error) {
	tbl, err := toml.Parse(raw)
	if err != nil {
		return nil, &ConfigError{Kind: ConfigErrorFormatTOML, Path: path, Err: err}
	}
	val, err := tomlTableToJSONValue(tbl)
	if err != nil {
		return nil, &ConfigError{Kind: ConfigErrorFormatTOML, Path: path, Err: err}
	}
	return val, nil
}

func tomlTableToJSONValue(tbl *toml.Table) (any, error) {
	if tbl == nil {
		return map[string]any{}, nil
	}
	out := make(map[string]any, tbl.Len())
	for _, entry := range tbl.Entries() {
		v, err := tomlValueToJSONValue(entry.Value)
		if err != nil {
			return nil, err
		}
		out[entry.Key] = v
	}
	return out, nil
}

func tomlValueToJSONValue(v toml.Value) (any, error) {
	switch x := v.(type) {
	case toml.StringValue:
		return string(x), nil
	case toml.IntegerValue:
		return int64(x), nil
	case toml.FloatValue:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("cannot serialize non-finite float to JSON")
		}
		return f, nil
	case toml.BooleanValue:
		return bool(x), nil
	case toml.DatetimeValue:
		return map[string]any{"$__toml_private_datetime": toml.Datetime(x).String()}, nil
	case *toml.ArrayValue:
		out := make([]any, len(x.Items))
		for i, item := range x.Items {
			jv, err := tomlValueToJSONValue(item)
			if err != nil {
				return nil, err
			}
			out[i] = jv
		}
		return out, nil
	case *toml.Table:
		return tomlTableToJSONValue(x)
	default:
		return nil, fmt.Errorf("unsupported TOML value type %T", v)
	}
}

func readConfigFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", &ConfigError{Kind: ConfigErrorIO, Path: path, Err: err}
	}
	return string(data), nil
}

func decodeStrictJSONRaw(data []byte) (any, error) { return serdejson.Parse(data) }

func decodeStrictJSONValue(data []byte) (any, error) {
	v, err := serdejson.Parse(data)
	if err != nil {
		return nil, err
	}
	return serdejson.Generic(v), nil
}

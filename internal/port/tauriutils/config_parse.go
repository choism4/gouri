// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4 src/config/parse.rs.

package tauriutils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/toml"
)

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
// platform configuration file.
func FolderHasConfigurationFile(target Target, folder string) bool {
	return pathExists(filepath.Join(folder, ConfigFormatJSON.IntoFileName())) ||
		pathExists(filepath.Join(folder, ConfigFormatJSON5.IntoFileName())) ||
		pathExists(filepath.Join(folder, ConfigFormatTOML.IntoFileName())) ||
		pathExists(filepath.Join(folder, ConfigFormatJSON.intoPlatformFileName(target))) ||
		pathExists(filepath.Join(folder, ConfigFormatJSON5.intoPlatformFileName(target))) ||
		pathExists(filepath.Join(folder, ConfigFormatTOML.intoPlatformFileName(target)))
}

// IsConfigurationFile reports whether path's file name is a Tauri configuration file
// for target.
func IsConfigurationFile(target Target, path string) bool {
	base := filepath.Base(path)
	return base == ConfigFormatJSON.IntoFileName() ||
		base == ConfigFormatJSON5.IntoFileName() ||
		base == ConfigFormatTOML.IntoFileName() ||
		base == ConfigFormatJSON.intoPlatformFileName(target) ||
		base == ConfigFormatJSON5.intoPlatformFileName(target) ||
		base == ConfigFormatTOML.intoPlatformFileName(target)
}

// ReadFrom reads the base configuration and optional platform-specific overlay
// from rootDir, merging them with RFC 7396 JSON Merge Patch.
func ReadFrom(target Target, rootDir string) (any, []string, error) {
	cfg, cfgPath, err := ParseValue(target, filepath.Join(rootDir, "tauri.conf.json"))
	if err != nil {
		return nil, nil, err
	}
	paths := []string{cfgPath}
	platCfg, platPath, found, err := ReadPlatform(target, rootDir)
	if err != nil {
		return nil, nil, err
	}
	if found {
		paths = append(paths, platPath)
		Merge(&cfg, platCfg)
	}
	return cfg, paths, nil
}

// ReadPlatform reads the platform-specific configuration file from rootDir if present.
func ReadPlatform(target Target, rootDir string) (any, string, bool, error) {
	platPath := filepath.Join(rootDir, ConfigFormatJSON.intoPlatformFileName(target))
	if DoesSupportedFileNameExist(target, platPath) {
		val, used, err := ParseValue(target, platPath)
		if err != nil {
			return nil, "", false, err
		}
		return val, used, true, nil
	}
	return nil, "", false, nil
}

// DoesSupportedFileNameExist checks whether any enabled format exists for path
// (either base or platform-specific, inferred from path's file name).
func DoesSupportedFileNameExist(target Target, path string) bool {
	sourceFileName := filepath.Base(path)
	lookupPlatform := false
	for _, f := range EnabledFormats {
		if sourceFileName == f.intoPlatformFileName(target) {
			lookupPlatform = true
			break
		}
	}
	for _, f := range EnabledFormats {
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

// Parse parses a configuration file into Config, checking alternative formats
// according to upstream's hierarchy.
func Parse(target Target, path string) (Config, string, error) {
	val, used, err := doParseValue(target, path)
	if err != nil {
		return Config{}, "", err
	}
	// Match Rust's do_parse::<Config>: if the file was .json and json5 succeeded on it,
	// Config decoding already ran on that format. We decode from the parsed value
	// using strict serde-equivalent rules.
	cfg, decErr := DecodeConfigValue(val)
	if decErr != nil {
		// Re-determine format kind for exact error wrapper.
		kind := ConfigErrorFormatJSON
		ext := pathExtension(used)
		if ext == "json5" {
			kind = ConfigErrorFormatJSON5
		} else if ext == "toml" {
			kind = ConfigErrorFormatTOML
		}
		return Config{}, "", &ConfigError{Kind: kind, Path: used, Err: decErr}
	}
	return cfg, used, nil
}

// ParseValue parses a configuration file into a generic JSON value.
func ParseValue(target Target, path string) (any, string, error) {
	return doParseValue(target, path)
}

func doParseValue(target Target, path string) (any, string, error) {
	fileName := filepath.Base(path)
	lookupPlatform := false
	for _, f := range EnabledFormats {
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
	json5Path := withFileName(path, json5Name)
	tomlPath := withFileName(path, tomlName)
	ext := pathExtension(path)

	if pathExists(path) {
		raw, err := readConfigFile(path)
		if err != nil {
			return nil, "", err
		}
		val, jsonErr := ParseJSONValue(raw, path)
		// Match src/config/parse.rs:285-296: try json5 even if json succeeded;
		// if json5 succeeds, use its result; otherwise keep json's result/error.
		if v5, err5 := ParseJSON5Value(raw, path); err5 == nil {
			return v5, path, nil
		}
		if jsonErr != nil {
			return nil, "", jsonErr
		}
		return val, path, nil
	}
	if pathExists(json5Path) {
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
	supported := false
	for _, s := range ExtensionsSupported {
		if ext == s {
			supported = true
			break
		}
	}
	if !supported {
		return nil, "", &ConfigError{Kind: ConfigErrorUnsupportedFormat, Extension: ext}
	}
	return nil, "", &ConfigError{Kind: ConfigErrorIO, Path: path, Err: os.ErrNotExist}
}

// ParseJSON parses raw JSON text into a Config.
func ParseJSON(raw, path string) (Config, error) {
	val, err := ParseJSONValue(raw, path)
	if err != nil {
		return Config{}, err
	}
	cfg, err := DecodeConfigValue(val)
	if err != nil {
		return Config{}, &ConfigError{Kind: ConfigErrorFormatJSON, Path: path, Err: err}
	}
	return cfg, nil
}

// ParseJSONValue parses raw JSON text into a generic JSON value.
func ParseJSONValue(raw, path string) (any, error) {
	val, err := decodeStrictJSONValue([]byte(raw))
	if err != nil {
		return nil, &ConfigError{Kind: ConfigErrorFormatJSON, Path: path, Err: err}
	}
	return val, nil
}

// ParseJSON5 parses raw JSON5 text into a Config.
func ParseJSON5(raw, path string) (Config, error) {
	val, err := ParseJSON5Value(raw, path)
	if err != nil {
		return Config{}, err
	}
	cfg, err := DecodeConfigValue(val)
	if err != nil {
		return Config{}, &ConfigError{Kind: ConfigErrorFormatJSON5, Path: path, Err: err}
	}
	return cfg, nil
}

// ParseJSON5Value parses raw JSON5 text into a generic JSON value.
func ParseJSON5Value(raw, path string) (any, error) {
	val, err := ParseJSON5Any(raw)
	if err != nil {
		return nil, &ConfigError{Kind: ConfigErrorFormatJSON5, Path: path, Err: err}
	}
	return val, nil
}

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

// decodeStrictJSONValue parses JSON into nil/bool/int64/uint64/float64/string/[]any/map[string]any,
// rejecting trailing garbage.
func decodeStrictJSONValue(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	val, err := decodeStrictJSONToken(dec)
	if err != nil {
		return nil, err
	}
	if tok, err := dec.Token(); err != io.EOF {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("trailing characters: %v", tok)
	}
	return val, nil
}

func decodeStrictJSONToken(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			m := make(map[string]any)
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, ok := kt.(string)
				if !ok {
					return nil, fmt.Errorf("expected string key, got %T", kt)
				}
				v, err := decodeStrictJSONToken(dec)
				if err != nil {
					return nil, err
				}
				m[k] = v
			}
			end, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if end != json.Delim('}') {
				return nil, fmt.Errorf("expected '}', got %v", end)
			}
			return m, nil
		case '[':
			arr := make([]any, 0)
			for dec.More() {
				v, err := decodeStrictJSONToken(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			end, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if end != json.Delim(']') {
				return nil, fmt.Errorf("expected ']', got %v", end)
			}
			return arr, nil
		default:
			return nil, fmt.Errorf("unexpected delimiter %q", t)
		}
	case json.Number:
		return parseJSONNumber(string(t))
	case nil, bool, string:
		return t, nil
	default:
		return nil, fmt.Errorf("unexpected token %T", tok)
	}
}

func parseJSONNumber(s string) (any, error) {
	if !strings.ContainsAny(s, ".eE") {
		if !strings.HasPrefix(s, "-") {
			if u, err := strconv.ParseUint(s, 10, 64); err == nil {
				if u <= math.MaxInt64 {
					return int64(u), nil
				}
				return u, nil
			}
		} else {
			if i, err := strconv.ParseInt(s, 10, 64); err == nil {
				return i, nil
			}
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return nil, fmt.Errorf("number out of range: %s", s)
	}
	return f, nil
}

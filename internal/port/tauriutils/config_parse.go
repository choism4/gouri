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
	"strconv"
	"strings"
	"unicode/utf8"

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
// platform configuration file for EnabledFormats.
func FolderHasConfigurationFile(target Target, folder string) bool {
	return FolderHasConfigurationFileWithFormats(target, folder, currentFormatOptions())
}

// FolderHasConfigurationFileWithFormats reports whether folder contains any base
// or target platform configuration file for the formats enabled in opts.
func FolderHasConfigurationFileWithFormats(target Target, folder string, opts FormatOptions) bool {
	for _, f := range opts.enabledFormats() {
		if pathExists(filepath.Join(folder, f.IntoFileName())) ||
			pathExists(filepath.Join(folder, f.intoPlatformFileName(target))) {
			return true
		}
	}
	return false
}

// IsConfigurationFile reports whether path's file name is a Tauri configuration file
// for target and EnabledFormats.
func IsConfigurationFile(target Target, path string) bool {
	return IsConfigurationFileWithFormats(target, path, currentFormatOptions())
}

// IsConfigurationFileWithFormats reports whether path's file name is a Tauri
// configuration file for target and the formats enabled in opts.
func IsConfigurationFileWithFormats(target Target, path string, opts FormatOptions) bool {
	base := filepath.Base(path)
	for _, f := range opts.enabledFormats() {
		if base == f.IntoFileName() || base == f.intoPlatformFileName(target) {
			return true
		}
	}
	return false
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
	val, err := validateAndConvertTypedConfig(rawVal)
	if err != nil {
		return Config{}, &ConfigError{Kind: ConfigErrorFormatJSON, Path: path, Err: err}
	}
	cfg, err := DecodeConfigValue(val)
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
	val, err := validateAndConvertTypedConfig(rawVal)
	if err != nil {
		return Config{}, &ConfigError{Kind: ConfigErrorFormatJSON5, Path: path, Err: err}
	}
	cfg, err := DecodeConfigValue(val)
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

const serdeJSONRecursionLimit = 128

func decodeStrictJSONValue(data []byte) (any, error) {
	raw, err := decodeStrictJSONRaw(data)
	if err != nil {
		return nil, err
	}
	return rawToGenericValue(raw), nil
}

// decodeStrictJSONRaw parses RFC 8259 JSON matching serde_json's rules:
//   - preserves duplicate object keys in *rawObject for typed struct checks
//   - rejects lone UTF-16 surrogates in \uXXXX escapes
//   - enforces serde_json's recursion limit of 128 nested containers
//   - rejects BOM, unescaped control chars, trailing commas, and trailing tokens
//   - parses "-0" as -0.0 and falls back to float64 for out-of-range integers
func decodeStrictJSONRaw(data []byte) (any, error) {
	p := &strictJSONParser{
		data:  data,
		line:  1,
		col:   1,
		depth: serdeJSONRecursionLimit,
	}
	p.skipWS()
	val, err := p.parseValue()
	if err != nil {
		return nil, err
	}
	p.skipWS()
	if p.pos < len(p.data) {
		return nil, p.errf("trailing characters")
	}
	return val, nil
}

type strictJSONParser struct {
	data  []byte
	pos   int
	line  int
	col   int
	depth int
}

func (p *strictJSONParser) errf(format string, args ...any) error {
	return fmt.Errorf("%s at line %d column %d", fmt.Sprintf(format, args...), p.line, p.col)
}

func (p *strictJSONParser) advance() byte {
	b := p.data[p.pos]
	p.pos++
	if b == '\n' {
		p.line++
		p.col = 1
	} else {
		p.col++
	}
	return b
}

func (p *strictJSONParser) skipWS() {
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ' ', '\t', '\r', '\n':
			p.advance()
		default:
			return
		}
	}
}

func (p *strictJSONParser) parseValue() (any, error) {
	if p.pos >= len(p.data) {
		return nil, p.errf("EOF while parsing a value")
	}
	switch p.data[p.pos] {
	case '{':
		return p.parseObject()
	case '[':
		return p.parseArray()
	case '"':
		return p.parseString()
	case 't':
		return p.parseLiteral("true", true)
	case 'f':
		return p.parseLiteral("false", false)
	case 'n':
		return p.parseLiteral("null", nil)
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return p.parseNumber()
	default:
		p.advance()
		return nil, fmt.Errorf("expected value at line %d column %d", p.line, p.col-1)
	}
}

func (p *strictJSONParser) parseLiteral(lit string, val any) (any, error) {
	if p.pos+len(lit) > len(p.data) || string(p.data[p.pos:p.pos+len(lit)]) != lit {
		return nil, p.errf("expected ident")
	}
	for range lit {
		p.advance()
	}
	return val, nil
}

func (p *strictJSONParser) parseObject() (*rawObject, error) {
	p.advance() // '{'
	p.depth--
	if p.depth == 0 {
		return nil, p.errf("recursion limit exceeded")
	}
	defer func() { p.depth++ }()

	obj := &rawObject{}
	p.skipWS()
	if p.pos < len(p.data) && p.data[p.pos] == '}' {
		p.advance()
		return obj, nil
	}
	for {
		p.skipWS()
		if p.pos >= len(p.data) {
			return nil, p.errf("EOF while parsing an object")
		}
		if p.data[p.pos] != '"' {
			return nil, p.errf("key must be a string")
		}
		k, err := p.parseString()
		if err != nil {
			return nil, err
		}
		p.skipWS()
		if p.pos >= len(p.data) {
			return nil, p.errf("EOF while parsing an object")
		}
		if p.data[p.pos] != ':' {
			return nil, p.errf("expected `:`")
		}
		p.advance()
		p.skipWS()
		v, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		obj.pairs = append(obj.pairs, rawKV{Key: k, Val: v})
		p.skipWS()
		if p.pos >= len(p.data) {
			return nil, p.errf("EOF while parsing an object")
		}
		switch p.data[p.pos] {
		case ',':
			p.advance()
		case '}':
			p.advance()
			return obj, nil
		default:
			return nil, p.errf("expected `,` or `}`")
		}
	}
}

func (p *strictJSONParser) parseArray() ([]any, error) {
	p.advance() // '['
	p.depth--
	if p.depth == 0 {
		return nil, p.errf("recursion limit exceeded")
	}
	defer func() { p.depth++ }()

	arr := make([]any, 0)
	p.skipWS()
	if p.pos < len(p.data) && p.data[p.pos] == ']' {
		p.advance()
		return arr, nil
	}
	for {
		p.skipWS()
		v, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		arr = append(arr, v)
		p.skipWS()
		if p.pos >= len(p.data) {
			return nil, p.errf("EOF while parsing a list")
		}
		switch p.data[p.pos] {
		case ',':
			p.advance()
		case ']':
			p.advance()
			return arr, nil
		default:
			return nil, p.errf("expected `,` or `]`")
		}
	}
}

func (p *strictJSONParser) parseHex4() (uint16, error) {
	if p.pos+4 > len(p.data) {
		return 0, p.errf("EOF while parsing a string")
	}
	var val uint16
	for i := 0; i < 4; i++ {
		b := p.advance()
		val <<= 4
		switch {
		case b >= '0' && b <= '9':
			val |= uint16(b - '0')
		case b >= 'a' && b <= 'f':
			val |= uint16(b-'a') + 10
		case b >= 'A' && b <= 'F':
			val |= uint16(b-'A') + 10
		default:
			return 0, p.errf("invalid escape")
		}
	}
	return val, nil
}

func (p *strictJSONParser) parseString() (string, error) {
	p.advance() // '"'
	var out strings.Builder
	for {
		if p.pos >= len(p.data) {
			return "", p.errf("EOF while parsing a string")
		}
		b := p.data[p.pos]
		if b == '"' {
			p.advance()
			return out.String(), nil
		}
		if b < 0x20 {
			return "", p.errf("control character (\\u0000-\\u001F) found while parsing a string")
		}
		if b == '\\' {
			p.advance()
			if p.pos >= len(p.data) {
				return "", p.errf("EOF while parsing a string")
			}
			esc := p.advance()
			switch esc {
			case '"':
				out.WriteByte('"')
			case '\\':
				out.WriteByte('\\')
			case '/':
				out.WriteByte('/')
			case 'b':
				out.WriteByte('\b')
			case 'f':
				out.WriteByte('\f')
			case 'n':
				out.WriteByte('\n')
			case 'r':
				out.WriteByte('\r')
			case 't':
				out.WriteByte('\t')
			case 'u':
				u1, err := p.parseHex4()
				if err != nil {
					return "", err
				}
				if u1 >= 0xD800 && u1 <= 0xDBFF {
					// Must be followed by \uDC00..\uDFFF.
					if p.pos+6 > len(p.data) || p.data[p.pos] != '\\' || p.data[p.pos+1] != 'u' {
						return "", p.errf("lone leading surrogate in hex escape")
					}
					p.advance() // '\'
					p.advance() // 'u'
					u2, err := p.parseHex4()
					if err != nil {
						return "", err
					}
					if u2 < 0xDC00 || u2 > 0xDFFF {
						return "", p.errf("unexpected end of hex escape")
					}
					r := 0x10000 + ((rune(u1) - 0xD800) << 10) + (rune(u2) - 0xDC00)
					out.WriteRune(r)
				} else if u1 >= 0xDC00 && u1 <= 0xDFFF {
					// Matches serde_json's wording on standalone trailing surrogate.
					return "", p.errf("lone leading surrogate in hex escape")
				} else {
					out.WriteRune(rune(u1))
				}
			default:
				return "", p.errf("invalid escape")
			}
			continue
		}
		if b < 0x80 {
			p.advance()
			out.WriteByte(b)
			continue
		}
		r, sz := utf8.DecodeRune(p.data[p.pos:])
		if r == utf8.RuneError && sz == 1 {
			return "", p.errf("invalid unicode code point")
		}
		for i := 0; i < sz; i++ {
			p.advance()
		}
		out.WriteRune(r)
	}
}

func (p *strictJSONParser) parseNumber() (any, error) {
	start := p.pos
	if p.data[p.pos] == '-' {
		p.advance()
	}
	if p.pos >= len(p.data) {
		return nil, p.errf("EOF while parsing a value")
	}
	if p.data[p.pos] == '0' {
		p.advance()
		if p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			return nil, p.errf("invalid number")
		}
	} else if p.data[p.pos] >= '1' && p.data[p.pos] <= '9' {
		for p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			p.advance()
		}
	} else {
		return nil, p.errf("invalid number")
	}
	isFloat := false
	if p.pos < len(p.data) && p.data[p.pos] == '.' {
		isFloat = true
		p.advance()
		if p.pos >= len(p.data) || p.data[p.pos] < '0' || p.data[p.pos] > '9' {
			return nil, p.errf("invalid number")
		}
		for p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			p.advance()
		}
	}
	if p.pos < len(p.data) && (p.data[p.pos] == 'e' || p.data[p.pos] == 'E') {
		isFloat = true
		p.advance()
		if p.pos < len(p.data) && (p.data[p.pos] == '+' || p.data[p.pos] == '-') {
			p.advance()
		}
		if p.pos >= len(p.data) || p.data[p.pos] < '0' || p.data[p.pos] > '9' {
			return nil, p.errf("invalid number")
		}
		for p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			p.advance()
		}
	}
	s := string(p.data[start:p.pos])
	if !isFloat {
		if s == "-0" {
			return math.Copysign(0, -1), nil
		}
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
	if err != nil {
		if numErr, ok := err.(*strconv.NumError); ok && numErr.Err == strconv.ErrRange {
			// Match serde_json: underflow to 0.0 is ok, overflow to Inf is an error.
			if !math.IsInf(f, 0) {
				return f, nil
			}
		}
		return nil, p.errf("number out of range")
	}
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return nil, p.errf("number out of range")
	}
	return f, nil
}

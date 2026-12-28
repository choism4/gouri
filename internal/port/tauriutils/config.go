// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4 src/config.rs (FrontendDist,
// BeforeDevCommand, HookCommand, RunnerConfig, BuildConfig,
// WindowsBuildConfig, PackageVersion/version_deserializer, Config,
// PluginConfig).

package tauriutils

import (
	"fmt"
	"os"
)

// FrontendDistKind identifies the FrontendDist variant.
type FrontendDistKind int

const (
	FrontendDistURL FrontendDistKind = iota
	FrontendDistDirectory
	FrontendDistFiles
)

// FrontendDist mirrors FrontendDist (#[serde(untagged, deny_unknown_fields)]).
type FrontendDist struct {
	Kind      FrontendDistKind
	URL       string
	Directory string
	Files     []string
}

// String implements fmt.Stringer matching Display for FrontendDist.
func (f FrontendDist) String() string {
	switch f.Kind {
	case FrontendDistURL:
		return f.URL
	case FrontendDistFiles:
		var j jsonBuf
		j.writeStringSlice(f.Files)
		return j.b.String()
	default:
		return f.Directory
	}
}

func decodeFrontendDist(v any) (FrontendDist, error) {
	if s, ok := v.(string); ok {
		if u, err := parseAbsoluteURL(s); err == nil {
			return FrontendDist{Kind: FrontendDistURL, URL: u}, nil
		}
		return FrontendDist{Kind: FrontendDistDirectory, Directory: s}, nil
	}
	if _, ok := v.([]any); ok {
		files, err := serdeExpectStringSlice(v)
		if err == nil {
			return FrontendDist{Kind: FrontendDistFiles, Files: files}, nil
		}
	}
	return FrontendDist{}, fmt.Errorf("data did not match any variant of untagged enum FrontendDist")
}

func (f FrontendDist) writeJSON(j *jsonBuf) {
	switch f.Kind {
	case FrontendDistURL:
		j.writeString(f.URL)
	case FrontendDistFiles:
		j.writeStringSlice(f.Files)
	default:
		j.writeString(f.Directory)
	}
}

// BeforeDevCommand mirrors BeforeDevCommand (#[serde(untagged)]).
type BeforeDevCommand struct {
	IsObject bool
	Script   string
	Cwd      *string
	Wait     bool
}

var beforeDevKeys = map[string]string{
	"script": "script",
	"cwd":    "cwd",
	"wait":   "wait",
}

func decodeBeforeDevCommand(v any) (BeforeDevCommand, error) {
	if s, ok := v.(string); ok {
		return BeforeDevCommand{Script: s}, nil
	}
	if m, ok := asRawObject(v); ok {
		fm, err := serdeMatchFields(m, beforeDevKeys, "`script`, `cwd`, `wait`", false)
		if err == nil {
			sv, okS := fm["script"]
			if okS {
				script, errS := serdeExpectString(sv)
				var cwd *string
				var errC error
				if cv, ok := fm["cwd"]; ok {
					cwd, errC = serdeExpectOptString(cv)
				}
				wait := false
				var errW error
				if wv, ok := fm["wait"]; ok {
					wait, errW = serdeExpectBool(wv)
				}
				if errS == nil && errC == nil && errW == nil {
					return BeforeDevCommand{IsObject: true, Script: script, Cwd: cwd, Wait: wait}, nil
				}
			}
		}
	}
	return BeforeDevCommand{}, fmt.Errorf("data did not match any variant of untagged enum BeforeDevCommand")
}

func (c BeforeDevCommand) writeJSON(j *jsonBuf) {
	if !c.IsObject {
		j.writeString(c.Script)
		return
	}
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "script")
	j.writeString(c.Script)
	j.writeOptString(&first, "cwd", c.Cwd, false)
	j.writeFieldPrefix(&first, "wait")
	j.writeBool(c.Wait)
	j.writeByte('}')
}

// HookCommand mirrors HookCommand (#[serde(untagged)]).
type HookCommand struct {
	IsObject bool
	Script   string
	Cwd      *string
}

var hookCommandKeys = map[string]string{
	"script": "script",
	"cwd":    "cwd",
}

func decodeHookCommand(v any) (HookCommand, error) {
	if s, ok := v.(string); ok {
		return HookCommand{Script: s}, nil
	}
	if m, ok := asRawObject(v); ok {
		fm, err := serdeMatchFields(m, hookCommandKeys, "`script`, `cwd`", false)
		if err == nil {
			sv, okS := fm["script"]
			if okS {
				script, errS := serdeExpectString(sv)
				var cwd *string
				var errC error
				if cv, ok := fm["cwd"]; ok {
					cwd, errC = serdeExpectOptString(cv)
				}
				if errS == nil && errC == nil {
					return HookCommand{IsObject: true, Script: script, Cwd: cwd}, nil
				}
			}
		}
	}
	return HookCommand{}, fmt.Errorf("data did not match any variant of untagged enum HookCommand")
}

func (c HookCommand) writeJSON(j *jsonBuf) {
	if !c.IsObject {
		j.writeString(c.Script)
		return
	}
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "script")
	j.writeString(c.Script)
	j.writeOptString(&first, "cwd", c.Cwd, false)
	j.writeByte('}')
}

// RunnerConfig mirrors RunnerConfig (#[serde(untagged)], #[skip_serializing_none]).
type RunnerConfig struct {
	IsObject bool
	Command  string
	Cmd      string
	Cwd      *string
	Args     *[]string
}

// DefaultRunnerConfig returns RunnerConfig::String("cargo").
func DefaultRunnerConfig() RunnerConfig { return RunnerConfig{Command: "cargo"} }

// GetCmd mirrors RunnerConfig::cmd.
func (r RunnerConfig) GetCmd() string {
	if r.IsObject {
		return r.Cmd
	}
	return r.Command
}

// GetCwd mirrors RunnerConfig::cwd.
func (r RunnerConfig) GetCwd() *string {
	if r.IsObject {
		return r.Cwd
	}
	return nil
}

// GetArgs mirrors RunnerConfig::args.
func (r RunnerConfig) GetArgs() *[]string {
	if r.IsObject {
		return r.Args
	}
	return nil
}

var runnerKeys = map[string]string{
	"cmd":  "cmd",
	"cwd":  "cwd",
	"args": "args",
}

// UnmarshalRunnerConfigJSON accepts the string and object forms of build.runner.
func UnmarshalRunnerConfigJSON(data []byte) (*RunnerConfig, error) {
	return unmarshalOptional(data, DecodeRunnerConfig)
}

// MarshalJSON preserves the runner variant and omits null options like serde.
func (r RunnerConfig) MarshalJSON() ([]byte, error) {
	var j jsonBuf
	r.writeJSON(&j)
	return []byte(j.b.String()), nil
}

// DecodeRunnerConfig reads the string and object variants of a runner.
func DecodeRunnerConfig(v any) (RunnerConfig, error) {
	if s, ok := v.(string); ok {
		return RunnerConfig{Command: s}, nil
	}
	if m, ok := asRawObject(v); ok {
		fm, err := serdeMatchFields(m, runnerKeys, "`cmd`, `cwd`, `args`", false)
		if err == nil {
			cv, okC := fm["cmd"]
			if okC {
				cmd, errC := serdeExpectString(cv)
				var cwd *string
				var errW error
				if wv, ok := fm["cwd"]; ok {
					cwd, errW = serdeExpectOptString(wv)
				}
				var args *[]string
				var errA error
				if av, ok := fm["args"]; ok {
					args, errA = serdeExpectOptStringSlice(av)
				}
				if errC == nil && errW == nil && errA == nil {
					return RunnerConfig{IsObject: true, Cmd: cmd, Cwd: cwd, Args: args}, nil
				}
			}
		}
	}
	return RunnerConfig{}, fmt.Errorf("data did not match any variant of untagged enum RunnerConfig")
}

func (r RunnerConfig) writeJSON(j *jsonBuf) {
	if !r.IsObject {
		j.writeString(r.Command)
		return
	}
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "cmd")
	j.writeString(r.Cmd)
	j.writeOptString(&first, "cwd", r.Cwd, true)
	j.writeOptStringSlice(&first, "args", r.Args, true)
	j.writeByte('}')
}

// WindowsBuildConfig mirrors WindowsBuildConfig.
type WindowsBuildConfig struct {
	StaticVCRuntime bool
}

// DefaultWindowsBuildConfig returns WindowsBuildConfig::default() (staticVCRuntime = true).
func DefaultWindowsBuildConfig() WindowsBuildConfig {
	return WindowsBuildConfig{StaticVCRuntime: true}
}

var windowsBuildKeys = map[string]string{
	"staticVCRuntime":   "staticVCRuntime",
	"static-vc-runtime": "staticVCRuntime",
	"staticVcRuntime":   "staticVCRuntime",
}

// UnmarshalWindowsBuildConfigJSON decodes build.windows using the same defaults
// and aliases as a full Tauri configuration.
func UnmarshalWindowsBuildConfigJSON(data []byte) (WindowsBuildConfig, error) {
	v, err := decodeStrictJSONRaw(data)
	if err != nil {
		return WindowsBuildConfig{}, err
	}
	return decodeWindowsBuildConfig(v)
}

func decodeWindowsBuildConfig(v any) (WindowsBuildConfig, error) {
	// Serde also accepts a positional struct. Its only field has a default.
	if values, ok := v.([]any); ok {
		switch len(values) {
		case 0:
			return DefaultWindowsBuildConfig(), nil
		case 1:
			v = map[string]any{"staticVCRuntime": values[0]}
		}
	}
	m, err := serdeExpectObject(v)
	if err != nil {
		return WindowsBuildConfig{}, err
	}
	fm, err := serdeMatchFields(m, windowsBuildKeys, "`staticVCRuntime`", true)
	if err != nil {
		return WindowsBuildConfig{}, err
	}
	out := DefaultWindowsBuildConfig()
	if val, ok := fm["staticVCRuntime"]; ok {
		if out.StaticVCRuntime, err = serdeExpectBool(val); err != nil {
			return WindowsBuildConfig{}, err
		}
	}
	return out, nil
}

func (c WindowsBuildConfig) writeJSON(j *jsonBuf) {
	j.writeRaw(`{"staticVCRuntime":`)
	j.writeBool(c.StaticVCRuntime)
	j.writeByte('}')
}

// BuildConfig mirrors BuildConfig (#[skip_serializing_none]).
type BuildConfig struct {
	Runner                 *RunnerConfig
	DevURL                 *string
	FrontendDist           *FrontendDist
	BeforeDevCommand       *BeforeDevCommand
	BeforeBuildCommand     *HookCommand
	BeforeBundleCommand    *HookCommand
	Features               *[]string
	RemoveUnusedCommands   bool
	AdditionalWatchFolders []string
	Windows                WindowsBuildConfig
}

// DefaultBuildConfig returns BuildConfig::default().
func DefaultBuildConfig() BuildConfig {
	return BuildConfig{
		AdditionalWatchFolders: []string{},
		Windows:                DefaultWindowsBuildConfig(),
	}
}

var buildKeys = map[string]string{
	"runner":                       "runner",
	"devUrl":                       "devUrl",
	"dev-url":                      "devUrl",
	"frontendDist":                 "frontendDist",
	"frontend-dist":                "frontendDist",
	"beforeDevCommand":             "beforeDevCommand",
	"before-dev-command":           "beforeDevCommand",
	"beforeBuildCommand":           "beforeBuildCommand",
	"before-build-command":         "beforeBuildCommand",
	"beforeBundleCommand":          "beforeBundleCommand",
	"before-bundle-command":        "beforeBundleCommand",
	"features":                     "features",
	"removeUnusedCommands":         "removeUnusedCommands",
	"remove-unused-commands":       "removeUnusedCommands",
	"additionalWatchFolders":       "additionalWatchFolders",
	"additional-watch-folders":     "additionalWatchFolders",
	"additional-watch-directories": "additionalWatchFolders",
	"windows":                      "windows",
}

// DecodeBuildConfig reads a BuildConfig from a parsed configuration value.
func DecodeBuildConfig(v any) (BuildConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return BuildConfig{}, err
	}
	fm, err := serdeMatchFields(m, buildKeys, "`runner`, `devUrl`, `frontendDist`, `beforeDevCommand`, `beforeBuildCommand`, `beforeBundleCommand`, `features`, `removeUnusedCommands`, `additionalWatchFolders`, `windows`", true)
	if err != nil {
		return BuildConfig{}, err
	}
	out := DefaultBuildConfig()
	if val, ok := fm["runner"]; ok && val != nil {
		r, err := DecodeRunnerConfig(val)
		if err != nil {
			return BuildConfig{}, err
		}
		out.Runner = &r
	}
	if val, ok := fm["devUrl"]; ok && val != nil {
		s, err := serdeExpectString(val)
		if err != nil {
			return BuildConfig{}, err
		}
		u, err := parseAbsoluteURL(s)
		if err != nil {
			return BuildConfig{}, err
		}
		out.DevURL = &u
	}
	if val, ok := fm["frontendDist"]; ok && val != nil {
		fd, err := decodeFrontendDist(val)
		if err != nil {
			return BuildConfig{}, err
		}
		out.FrontendDist = &fd
	}
	if val, ok := fm["beforeDevCommand"]; ok && val != nil {
		c, err := decodeBeforeDevCommand(val)
		if err != nil {
			return BuildConfig{}, err
		}
		out.BeforeDevCommand = &c
	}
	if val, ok := fm["beforeBuildCommand"]; ok && val != nil {
		c, err := decodeHookCommand(val)
		if err != nil {
			return BuildConfig{}, err
		}
		out.BeforeBuildCommand = &c
	}
	if val, ok := fm["beforeBundleCommand"]; ok && val != nil {
		c, err := decodeHookCommand(val)
		if err != nil {
			return BuildConfig{}, err
		}
		out.BeforeBundleCommand = &c
	}
	if val, ok := fm["features"]; ok {
		if out.Features, err = serdeExpectOptStringSlice(val); err != nil {
			return BuildConfig{}, err
		}
	}
	if val, ok := fm["removeUnusedCommands"]; ok {
		if out.RemoveUnusedCommands, err = serdeExpectBool(val); err != nil {
			return BuildConfig{}, err
		}
	}
	if val, ok := fm["additionalWatchFolders"]; ok {
		if out.AdditionalWatchFolders, err = serdeExpectStringSlice(val); err != nil {
			return BuildConfig{}, err
		}
	}
	if val, ok := fm["windows"]; ok {
		if out.Windows, err = decodeWindowsBuildConfig(val); err != nil {
			return BuildConfig{}, err
		}
	}
	return out, nil
}

func (c BuildConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	if c.Runner != nil {
		j.writeFieldPrefix(&first, "runner")
		c.Runner.writeJSON(j)
	}
	j.writeOptString(&first, "devUrl", c.DevURL, true)
	if c.FrontendDist != nil {
		j.writeFieldPrefix(&first, "frontendDist")
		c.FrontendDist.writeJSON(j)
	}
	if c.BeforeDevCommand != nil {
		j.writeFieldPrefix(&first, "beforeDevCommand")
		c.BeforeDevCommand.writeJSON(j)
	}
	if c.BeforeBuildCommand != nil {
		j.writeFieldPrefix(&first, "beforeBuildCommand")
		c.BeforeBuildCommand.writeJSON(j)
	}
	if c.BeforeBundleCommand != nil {
		j.writeFieldPrefix(&first, "beforeBundleCommand")
		c.BeforeBundleCommand.writeJSON(j)
	}
	j.writeOptStringSlice(&first, "features", c.Features, true)
	if j.contextSince(3) {
		j.writeFieldPrefix(&first, "removeUnusedCommands")
		j.writeBool(c.RemoveUnusedCommands)
	}
	if j.contextSince(7) {
		j.writeFieldPrefix(&first, "additionalWatchFolders")
		j.writeStringSlice(c.AdditionalWatchFolders)
	}
	if j.contextSince(10) {
		j.writeFieldPrefix(&first, "windows")
		c.Windows.writeJSON(j)
	}
	j.writeByte('}')
}

// PluginConfig mirrors PluginConfig(pub HashMap<String, JsonValue>), serialized
// deterministically through sorted keys (tauri#14978).
type PluginConfig map[string]any

func decodePluginConfig(v any) (PluginConfig, error) {
	obj, err := serdeExpectObject(v)
	if err != nil {
		return nil, err
	}
	return PluginConfig(rawToGenericValue(obj).(map[string]any)), nil
}

func (p PluginConfig) writeJSON(j *jsonBuf) {
	if p == nil {
		j.writeRaw("{}")
		return
	}
	j.writeAny(map[string]any(p), j.pluginOrder)
}

func decodeVersionString(v any) (*string, error) {
	if v == nil {
		return nil, nil
	}
	s, err := serdeExpectString(v)
	if err != nil {
		return nil, err
	}
	// Match PackageVersion::deserialize in src/config.rs:3947-3978:
	// if path exists on disk, read JSON file and extract its `version` field.
	if pathExists(s) {
		data, err := os.ReadFile(s)
		if err != nil {
			return nil, fmt.Errorf("failed to read version JSON file: %s", err)
		}
		parsed, err := decodeStrictJSONValue(data)
		if err != nil {
			return nil, fmt.Errorf("failed to read version JSON file: %s", err)
		}
		obj, ok := parsed.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("`tauri.conf.json > version` value is not a path to a JSON object")
		}
		vv, ok := obj["version"]
		if !ok {
			return nil, fmt.Errorf("JSON must contain a `version` field")
		}
		verStr, ok := vv.(string)
		if !ok {
			return nil, fmt.Errorf("`%s > version` must be a string", s)
		}
		norm, err := parseSemver(verStr)
		if err != nil {
			return nil, fmt.Errorf("`tauri.conf.json > version` must be a semver string")
		}
		return &norm, nil
	}
	return literalVersion(s)
}

// A command value is data. It never selects a file on the host.
func literalVersion(s string) (*string, error) {
	norm, err := parseSemver(s)
	if err != nil {
		return nil, fmt.Errorf("`tauri.conf.json > version` must be a semver string")
	}
	return &norm, nil
}

// Config mirrors tauri_utils::config::Config (#[skip_serializing_none]).
type Config struct {
	Schema         *string
	ProductName    *string
	MainBinaryName *string
	Version        *string
	Identifier     string
	App            AppConfig
	Build          BuildConfig
	Bundle         BundleConfig
	Plugins        PluginConfig
}

// DefaultConfig returns Config::default().
func DefaultConfig() Config {
	return Config{
		App:     DefaultAppConfig(),
		Build:   DefaultBuildConfig(),
		Bundle:  DefaultBundleConfig(),
		Plugins: PluginConfig{},
	}
}

var configKeys = map[string]string{
	"$schema":          "$schema",
	"productName":      "productName",
	"product-name":     "productName",
	"mainBinaryName":   "mainBinaryName",
	"main-binary-name": "mainBinaryName",
	"version":          "version",
	"identifier":       "identifier",
	"app":              "app",
	"build":            "build",
	"bundle":           "bundle",
	"plugins":          "plugins",
}

// DecodeConfigValue decodes a generic JSON value into Config matching serde's rules.
func DecodeConfigValue(v any) (Config, error) {
	return decodeConfigValue(v, decodeVersionString, decodePluginConfig)
}

func decodeConfigValue(v any, version func(any) (*string, error), plugins func(any) (PluginConfig, error)) (Config, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return Config{}, err
	}
	fm, err := serdeMatchFields(m, configKeys, "`$schema`, `productName`, `mainBinaryName`, `version`, `identifier`, `app`, `build`, `bundle`, `plugins`", true)
	if err != nil {
		return Config{}, err
	}
	idv, ok := fm["identifier"]
	if !ok {
		return Config{}, serdeMissingField("identifier")
	}
	id, err := serdeExpectString(idv)
	if err != nil {
		return Config{}, err
	}
	out := DefaultConfig()
	out.Identifier = id
	if val, ok := fm["$schema"]; ok {
		if out.Schema, err = serdeExpectOptString(val); err != nil {
			return Config{}, err
		}
	}
	if val, ok := fm["productName"]; ok {
		if out.ProductName, err = serdeExpectOptString(val); err != nil {
			return Config{}, err
		}
	}
	if val, ok := fm["mainBinaryName"]; ok {
		if out.MainBinaryName, err = serdeExpectOptString(val); err != nil {
			return Config{}, err
		}
	}
	if val, ok := fm["version"]; ok {
		if out.Version, err = version(val); err != nil {
			return Config{}, err
		}
	}
	if val, ok := fm["app"]; ok {
		if out.App, err = DecodeAppConfig(val); err != nil {
			return Config{}, err
		}
	}
	if val, ok := fm["build"]; ok {
		if out.Build, err = DecodeBuildConfig(val); err != nil {
			return Config{}, err
		}
	}
	if val, ok := fm["bundle"]; ok {
		if out.Bundle, err = decodeBundleConfig(val); err != nil {
			return Config{}, err
		}
	}
	if val, ok := fm["plugins"]; ok {
		if out.Plugins, err = plugins(val); err != nil {
			return Config{}, err
		}
	}
	return out, nil
}

// UnmarshalConfigJSON parses raw JSON into Config (rejecting duplicate struct fields).
func UnmarshalConfigJSON(raw string) (Config, error) {
	rawVal, err := decodeStrictJSONRaw([]byte(raw))
	if err != nil {
		return Config{}, err
	}
	return DecodeConfigValue(rawVal)
}

// UnmarshalAppDirectoriesOverrideJSON reads the optional app setting on its
// own, using the same string, directory and variable checks as a full config.
func UnmarshalAppDirectoriesOverrideJSON(data []byte) (*AppDirectoriesOverride, error) {
	return unmarshalOptional(data, decodeAppDirectoriesOverride)
}

// UnmarshalHeadersJSON uses the same header names and sources as SecurityConfig.
func UnmarshalHeadersJSON(data []byte) (*HeaderConfig, error) {
	return unmarshalOptional(data, decodeHeaderConfig)
}

func unmarshalOptional[T any](data []byte, decode func(any) (T, error)) (*T, error) {
	if len(data) == 0 {
		return nil, nil
	}
	v, err := decodeStrictJSONRaw(data)
	if err != nil || v == nil {
		return nil, err
	}
	value, err := decode(v)
	if err != nil {
		return nil, err
	}
	return &value, nil
}

// MarshalConfigJSON serializes Config deterministically matching serde_json::to_string.
func MarshalConfigJSON(c Config) string {
	var j jsonBuf
	c.writeJSON(&j)
	return j.b.String()
}

// MarshalJSON implements json.Marshaler.
func (c Config) MarshalJSON() ([]byte, error) {
	var j jsonBuf
	c.writeJSON(&j)
	return j.b.Bytes(), nil
}

func (c Config) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptString(&first, "$schema", c.Schema, true)
	j.writeOptString(&first, "productName", c.ProductName, true)
	j.writeOptString(&first, "mainBinaryName", c.MainBinaryName, true)
	j.writeOptString(&first, "version", c.Version, true)
	j.writeFieldPrefix(&first, "identifier")
	j.writeString(c.Identifier)
	j.writeFieldPrefix(&first, "app")
	c.App.writeJSON(j)
	j.writeFieldPrefix(&first, "build")
	c.Build.writeJSON(j)
	j.writeFieldPrefix(&first, "bundle")
	c.Bundle.writeJSON(j)
	j.writeFieldPrefix(&first, "plugins")
	c.Plugins.writeJSON(j)
	j.writeByte('}')
}

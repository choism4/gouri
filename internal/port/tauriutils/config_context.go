// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// tauri-utils/src/config.rs: the ToTokens implementations emit the
// configuration seen by Manager::config in a compiled application.

package tauriutils

import (
	"encoding/json"
	"maps"

	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/serdejson"
)

// ContextSource retains values that migration rebases or replaces. Only
// the command result reads them. The native window, capability and file
// loaders always use the validated application configuration.
type ContextSource struct {
	NoProductName bool            `json:"noProductName,omitempty"`
	NoVersion     bool            `json:"noVersion,omitempty"`
	NoWindows     bool            `json:"noWindows,omitempty"`
	FrontendDist  json.RawMessage `json:"frontendDist,omitempty"`
	Icon          []string        `json:"icon,omitempty"`
	LicenseFile   string          `json:"licenseFile,omitempty"`
	ExternalBin   *[]string       `json:"externalBin,omitempty"`
	Csp           json.RawMessage `json:"csp,omitempty"`
	DevCsp        json.RawMessage `json:"devCsp,omitempty"`
	Updater       json.RawMessage `json:"updater,omitempty"`
	PluginOrder   *PluginKeyOrder `json:"pluginOrder,omitempty"`
}

func (s ContextSource) restore(c *Config) error {
	if s.NoProductName {
		c.ProductName = nil
	}
	if s.NoVersion {
		c.Version = nil
	}
	if s.NoWindows {
		c.App.Windows = nil
	}
	c.Build.FrontendDist = nil
	if len(s.FrontendDist) > 0 {
		v, err := decodeStrictJSONRaw(s.FrontendDist)
		if err != nil {
			return err
		}
		if v != nil {
			d, err := decodeFrontendDist(v)
			if err != nil {
				return err
			}
			c.Build.FrontendDist = &d
		}
	}
	c.Bundle.Icon = s.Icon
	c.Bundle.ExternalBin = s.ExternalBin
	c.Bundle.LicenseFile = nil
	if s.LicenseFile != "" {
		c.Bundle.LicenseFile = &s.LicenseFile
	}
	// The native updater consumes typed options. Config::plugins exposes
	// the complete source value, including empty and extension fields.
	if len(s.Updater) > 0 {
		value, err := decodeStrictJSONRaw(s.Updater)
		if err != nil {
			return err
		}
		c.Plugins = maps.Clone(c.Plugins)
		if c.Plugins == nil {
			c.Plugins = PluginConfig{}
		}
		c.Plugins["updater"] = rawToGenericValue(value)
	}
	var err error
	if c.App.Security.Csp, err = contextPolicy(s.Csp); err != nil {
		return err
	}
	c.App.Security.DevCsp, err = contextPolicy(s.DevCsp)
	return err
}

func contextPolicy(raw json.RawMessage) (*Csp, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	v, err := decodeStrictJSONRaw(raw)
	if err != nil || v == nil {
		return nil, err
	}
	policy, err := DecodeCsp(v)
	if err != nil {
		return nil, err
	}
	return &policy, nil
}

// ConfigSchema selects the Serde fields of a tauri-utils release.
type ConfigSchema struct {
	WindowSchema
	patch uint64
}

func (j *jsonBuf) contextSince(minor uint64) bool {
	return j.contextSincePatch(minor, 0)
}

func (j *jsonBuf) contextSincePatch(minor, patch uint64) bool {
	return j.context == nil || j.context.Since(minor, patch)
}

// Since reports whether the release is at least 2.minor.patch.
func (s ConfigSchema) Since(minor, patch uint64) bool {
	return s.Minor > minor || s.Minor == minor && s.patch >= patch
}

// ConfigSchemaForVersion follows the same unlocked fallback as window commands.
func ConfigSchemaForVersion(version string) ConfigSchema {
	v, err := semver.ParseVersion(version)
	if err != nil || v.Major != 2 {
		return ConfigSchema{WindowSchema: WindowSchema{Minor: 10}}
	}
	return ConfigSchema{WindowSchema: windowSchema(v), patch: v.Patch}
}

// DefaultConfig returns the defaults used by a deserialized Config.
func (s ConfigSchema) DefaultConfig() Config {
	c := DefaultConfig()
	s.applyBundleDefaults(&c.Bundle, nil)
	return c
}

// MarshalContextConfig returns the application-visible configuration.
// Build hooks and installer details stay available to the build tools.
// Work on a value copy: the asset server still needs the actual flag.
func MarshalContextConfig(c Config, version string, source []byte, preserveOrder bool) ([]byte, error) {
	var original ContextSource
	if len(source) != 0 {
		if err := json.Unmarshal(source, &original); err != nil {
			return nil, err
		}
		if err := original.restore(&c); err != nil {
			return nil, err
		}
	}
	s := ConfigSchemaForVersion(version)
	c.Schema = nil
	c.App.Security.AssetProtocol.Enable = false
	build := DefaultBuildConfig()
	build.DevURL, build.FrontendDist = c.Build.DevURL, c.Build.FrontendDist
	if s.Minor >= 6 {
		build.Runner = c.Build.Runner
	}
	if s.Minor >= 10 {
		build.Windows = c.Build.Windows
	}
	c.Build = build
	bundle := DefaultBundleConfig()
	bundle.Active = c.Bundle.Active
	bundle.Icon = c.Bundle.Icon
	bundle.UseLocalToolsDir = c.Bundle.UseLocalToolsDir
	bundle.ExternalBin = c.Bundle.ExternalBin
	bundle.License, bundle.LicenseFile = c.Bundle.License, c.Bundle.LicenseFile
	bundle.Windows.WebviewInstallMode = c.Bundle.Windows.WebviewInstallMode
	s.applyBundleDefaults(&bundle, nil)
	c.Bundle = bundle
	j := jsonBuf{context: &s}
	if preserveOrder {
		j.pluginOrder = original.PluginOrder
	}
	c.writeJSON(&j)
	return j.b.Bytes(), nil
}

func configMember(v any, names ...string) any {
	if obj, ok := asRawObject(v); ok {
		for _, p := range obj.Pairs {
			for _, name := range names {
				if p.Key == name {
					return p.Val
				}
			}
		}
	}
	return nil
}

func (s ConfigSchema) applyBundleDefaults(bundle *BundleConfig, raw any) {
	if s.Minor >= 11 {
		if bundle.Linux.Pacman == nil {
			bundle.Linux.Pacman = &PacmanConfig{}
		}
		if n := bundle.Windows.Nsis; n != nil && n.InstallerTarget == "" {
			n.InstallerTarget = "x86-unicode"
		}
	}
	if configMember(configMember(raw, "iOS", "ios"), "minimumSystemVersion", "minimum-system-version") == nil {
		switch {
		case s.Minor < 7:
			bundle.Ios.MinimumSystemVersion = "13.0"
		case s.Minor < 10:
			bundle.Ios.MinimumSystemVersion = "14.0"
		}
	}
}

// DecodeCommandConfig accepts only literal versions. Even a valid version
// that names an existing file must not cause filesystem I/O from IPC.
func (s ConfigSchema) DecodeCommandConfig(v any) (Config, error) {
	c, err := decodeConfigValue(v, func(v any) (*string, error) {
		if v == nil {
			return nil, nil
		}
		text, err := serdeExpectString(v)
		if err != nil {
			return nil, err
		}
		return literalVersion(text)
	}, DecodeCommandPlugins)
	if err != nil {
		return Config{}, err
	}
	s.applyBundleDefaults(&c.Bundle, configMember(v, "bundle"))
	return c, nil
}

// DecodeCommandPlugins keeps each plugin's serde_json::Value intact.
// PluginConfig orders the plugin names, while nested objects retain the
// order selected by the application's serde_json features. The project
// loader still uses generic Go values for native plugin initialization.
func DecodeCommandPlugins(v any) (PluginConfig, error) {
	obj, err := serdeExpectObject(v)
	if err != nil {
		return nil, err
	}
	out := make(PluginConfig, len(obj.Pairs))
	for _, p := range obj.Pairs {
		value, err := serdejson.Marshal(p.Val)
		if err != nil {
			return nil, err
		}
		out[p.Key] = json.RawMessage(value)
	}
	return out, nil
}

// DecodeCommandBundle also applies the defaults specific to this release
// when the command takes BundleConfig without its parent Config.
func (s ConfigSchema) DecodeCommandBundle(v any) (BundleConfig, error) {
	c, err := decodeBundleConfig(v)
	if err != nil {
		return BundleConfig{}, err
	}
	s.applyBundleDefaults(&c, v)
	return c, nil
}

// MarshalConfig retains build settings provided as ordinary command data.
// Only generate_context! resets these fields for a compiled application.
func (s *ConfigSchema) MarshalConfig(c interface{ writeJSON(*jsonBuf) }) ([]byte, error) {
	j := jsonBuf{context: s}
	c.writeJSON(&j)
	return j.b.Bytes(), nil
}

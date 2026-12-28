// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// tauri-utils/src/config.rs: the ToTokens implementations emit the
// configuration seen by Manager::config in a compiled application.

package tauriutils

import (
	"encoding/json"

	"github.com/choism4/gouri/internal/port/semver"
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
	policy, err := decodeCsp(v)
	if err != nil {
		return nil, err
	}
	return &policy, nil
}

type contextSchema struct {
	WindowSchema
	patch uint64
}

func (j *jsonBuf) contextSince(minor uint64) bool {
	return j.contextSincePatch(minor, 0)
}

func (j *jsonBuf) contextSincePatch(minor, patch uint64) bool {
	s := j.context
	return s == nil || s.Minor > minor || s.Minor == minor && s.patch >= patch
}

func configSchema(version string) contextSchema {
	v, err := semver.ParseVersion(version)
	if err != nil || v.Major != 2 {
		return contextSchema{WindowSchema: WindowSchema{Minor: 10}}
	}
	return contextSchema{WindowSchema: windowSchema(v), patch: v.Patch}
}

// MarshalContextConfig returns the application-visible configuration.
// Build hooks and installer details stay available to the build tools.
// Work on a value copy: the asset server still needs the actual flag.
func MarshalContextConfig(c Config, version string, source []byte) ([]byte, error) {
	if len(source) != 0 {
		var original ContextSource
		if err := json.Unmarshal(source, &original); err != nil {
			return nil, err
		}
		if err := original.restore(&c); err != nil {
			return nil, err
		}
	}
	s := configSchema(version)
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
	if s.Minor >= 11 {
		bundle.Linux.Pacman = &PacmanConfig{}
	}
	switch {
	case s.Minor < 7:
		bundle.Ios.MinimumSystemVersion = "13.0"
	case s.Minor < 10:
		bundle.Ios.MinimumSystemVersion = "14.0"
	}
	c.Bundle = bundle
	j := jsonBuf{context: &s}
	c.writeJSON(&j)
	return j.b.Bytes(), nil
}

// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/mod.rs.

package config

import (
	"fmt"
	"path/filepath"
	"runtime"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/android"
	applecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/templating"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// FileName mirrors cargo_mobile2::config::file_name.
func FileName() string {
	return cm.Name + ".toml"
}

// Origin mirrors cargo_mobile2::config::Origin.
type Origin int

const (
	OriginFreshlyMinted Origin = iota
	OriginLoaded
)

func (o Origin) FreshlyMinted() bool { return o == OriginFreshlyMinted }

// Config mirrors cargo_mobile2::config::Config.
type Config struct {
	App     *app.App
	Apple   *applecfg.Config // nil when skipped on non-macOS or not configured
	Android *android.Config
}

// FromRaw mirrors Config::from_raw.
func FromRaw(rootDir string, raw Raw) (*Config, error) {
	return FromRawForOS(rootDir, raw, runtime.GOOS)
}

// FromRawForOS mirrors Config::from_raw for an explicit GOOS: on macOS,
// apple::config::Config::from_raw runs even when raw.Apple is nil (requiring
// `apple.development-team`).
func FromRawForOS(rootDir string, raw Raw, goos string) (*Config, error) {
	a, err := app.FromRaw(rootDir, raw.App)
	if err != nil {
		return nil, err
	}
	var ap *applecfg.Config
	if goos == "darwin" || raw.Apple != nil {
		c, err := applecfg.FromRaw(a, raw.Apple)
		if err != nil {
			return nil, err
		}
		ap = c
	}
	ad, err := android.FromRaw(a, raw.Android)
	if err != nil {
		return nil, err
	}
	return &Config{App: a, Apple: ap, Android: ad}, nil
}

// LoadOrGen mirrors Config::load_or_gen using an explicit generator function
// (so callers inject non-interactive detection or Prompter without touching stdin).
func LoadOrGen(cwd string, generate func() (Raw, error)) (*Config, Origin, error) {
	return LoadOrGenForOS(cwd, generate, runtime.GOOS)
}

// LoadOrGenForOS mirrors Config::load_or_gen for an explicit GOOS.
func LoadOrGenForOS(cwd string, generate func() (Raw, error), goos string) (*Config, Origin, error) {
	root, raw, found, err := LoadRaw(cwd)
	if err != nil {
		return nil, OriginLoaded, fmt.Errorf("Failed to load config: %w", err)
	}
	if found {
		cfg, err := FromRawForOS(root, raw, goos)
		if err != nil {
			return nil, OriginLoaded, fmt.Errorf("Config file at %s invalid: %w", root, err)
		}
		return cfg, OriginLoaded, nil
	}
	genRaw, err := generate()
	if err != nil {
		return nil, OriginFreshlyMinted, err
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return nil, OriginFreshlyMinted, fmt.Errorf("Failed to canonicalize root dir: %w", err)
	}
	if canon, err := filepath.EvalSymlinks(abs); err == nil {
		abs = canon
	}
	cfg, err := FromRawForOS(abs, genRaw, goos)
	if err != nil {
		return nil, OriginFreshlyMinted, err
	}
	if err := genRaw.Write(abs); err != nil {
		return nil, OriginFreshlyMinted, err
	}
	return cfg, OriginFreshlyMinted, nil
}

// Path mirrors Config::path.
func (c *Config) Path() string {
	return filepath.Join(c.App.RootDir(), FileName())
}

// PopulateTemplateData implements templating.TemplateConfig.
func (c *Config) PopulateTemplateData(m *bicycle.JsonMap) {
	m.Insert("app", c.App)
	if c.Apple != nil {
		m.Insert("apple", c.Apple)
	}
	if c.Android != nil {
		m.Insert("android", c.Android)
	}
}

// BuildABike mirrors Config::build_a_bike.
func (c *Config) BuildABike(runner util.Runner) *bicycle.Bicycle {
	return templating.Init(c, runner)
}

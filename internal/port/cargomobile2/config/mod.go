// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/mod.rs.

package config

import (
	"fmt"
	"path/filepath"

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
	a, err := app.FromRaw(rootDir, raw.App)
	if err != nil {
		return nil, fmt.Errorf("app config invalid: %w", err)
	}
	var ap *applecfg.Config
	if raw.Apple != nil {
		c, err := applecfg.FromRaw(a, raw.Apple)
		if err != nil {
			return nil, fmt.Errorf("apple config invalid: %w", err)
		}
		ap = c
	}
	ad, err := android.FromRaw(a, raw.Android)
	if err != nil {
		return nil, fmt.Errorf("android config invalid: %w", err)
	}
	return &Config{App: a, Apple: ap, Android: ad}, nil
}

// LoadOrGen mirrors Config::load_or_gen using an explicit generator function
// (so callers inject non-interactive detection or Prompter without touching stdin).
func LoadOrGen(cwd string, generate func() (Raw, error)) (*Config, Origin, error) {
	root, raw, found, err := LoadRaw(cwd)
	if err != nil {
		return nil, OriginLoaded, err
	}
	if found {
		cfg, err := FromRaw(root, raw)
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
	cfg, err := FromRaw(abs, genRaw)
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

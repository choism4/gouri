// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-plugin-sql 2.6.0, src/lib.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

// Package tauripluginsql translates tauri-plugin-sql 2.6.0. Server drivers are linked only when selected.
package tauripluginsql

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/sqlx"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

//go:embed api-iife.js
var globalAPI string

// Instances is DbInstances: the databases that are loaded. It is the state that the plugin leaves with the application.
type Instances struct {
	app                *tauri.AppHandle
	library            string
	loadWithoutOptions bool

	mu      sync.RWMutex
	pools   map[string]sqlx.Database
	drivers map[string]sqlx.Driver

	migrating  sync.Mutex // Rust holds its lock on the migrations while they run.
	migrations map[string][]sqlx.Migration
}

// Migration is Migration. Tauri does nothing with those that are Down.
type Migration struct {
	Version          int64
	Description, SQL string
	Down             bool
}

// Builder is Builder.
type Builder struct {
	drivers    []sqlx.Driver
	migrations map[string][]sqlx.Migration
	library    string
}

// AddMigrations is add_migrations: these are the migrations of the database with exactly this name.
func (b *Builder) AddMigrations(db string, migrations []Migration) {
	if b.migrations == nil {
		b.migrations = map[string][]sqlx.Migration{}
	}
	list := []sqlx.Migration{}
	for _, m := range migrations {
		if !m.Down {
			list = append(list, sqlx.Migration{Version: m.Version, Description: m.Description, SQL: m.SQL})
		}
	}
	b.migrations[db] = list
}

// Library names a file with another SQLite than that of the system.
func (b *Builder) Library(path string) { b.library = path }

// Drivers chooses the equivalents of the sqlite, mysql and postgres Cargo features.
func (b *Builder) Drivers(drivers ...sqlx.Driver) { b.drivers = slices.Clone(drivers) }

// Build is build.
func (b *Builder) Build() *tauri.Plugin {
	s := &Instances{library: b.library, pools: map[string]sqlx.Database{}, migrations: map[string][]sqlx.Migration{}, drivers: map[string]sqlx.Driver{}}
	if b.drivers == nil {
		s.drivers["sqlite"] = sqlx.Driver{Scheme: "sqlite"}
	}
	for _, driver := range b.drivers {
		s.drivers[driver.Scheme] = driver
	}
	for db, list := range b.migrations {
		s.migrations[db] = slices.Clone(list)
	}
	return &tauri.Plugin{
		Name:      "sql",
		GlobalAPI: globalAPI,
		Initialize: func(app *tauri.AppHandle, raw json.RawMessage) error {
			var config pluginConfig
			if err := ipc.NewInvokeResponseBodyJSON(string(raw)).DeserializeInto(&config); err != nil {
				return fmt.Errorf("Error deserializing 'plugins.sql' within your Tauri configuration: %w", err) //nolint:staticcheck // the text of Tauri
			}
			s.app = app
			version, err := semver.ParseVersion(app.PluginVersion("sql"))
			s.loadWithoutOptions = err == nil && version.Major == 2 && version.Minor < 6
			for _, db := range config.preload {
				if err := s.Load(db, true); err != nil {
					s.closeAll()
					return err
				}
			}
			tauri.Manage(app, s)
			return nil
		},
		OnEvent: func(_ *tauri.AppHandle, e tauri.RunEvent) {
			if _, ok := e.Runtime.(tauriruntime.RunEventExit); ok {
				s.closeAll()
			}
		},
		ExtendAPI: plugincommand.Handler(s.commands()),
	}
}

// pluginConfig is PluginConfig.
type pluginConfig struct{ preload []string }

func (c *pluginConfig) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	return plugincommand.DecodeStruct(data, "PluginConfig", plugincommand.Default("preload", &c.preload))
}

func (s *Instances) closeAll() {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, pool := range s.pools {
		pool.Close()
	}
}

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-plugin-cli 2.5.0, src/lib.rs.

// Package tauriplugincli translates tauri-plugin-cli 2.5.0.
package tauriplugincli

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

//go:embed api-iife.js
var globalAPI string

// CLI is Cli. It is the state that the plugin leaves with the application.
type CLI struct {
	app    *tauri.AppHandle
	config config
}

// Matches reads the arguments that the program was started with.
func (c *CLI) Matches() (Matches, error) { return c.MatchesFrom(os.Args) }

// MatchesFrom is Matches with other arguments. The first is the program.
func (c *CLI) MatchesFrom(args []string) (Matches, error) {
	info := c.app.PackageInfo()
	return getMatches(&c.config, packageInfo{info.Name, info.Description}, args)
}

// Init is init.
func Init() *tauri.Plugin {
	c := &CLI{}
	return &tauri.Plugin{
		Name:      "cli",
		GlobalAPI: globalAPI,
		Initialize: func(app *tauri.AppHandle, raw json.RawMessage) error {
			if err := ipc.NewInvokeResponseBodyJSON(string(raw)).DeserializeInto(&c.config); err != nil {
				return fmt.Errorf("Error deserializing 'plugins.cli' within your Tauri configuration: %w", err) //nolint:staticcheck // the text of Tauri
			}
			c.app = app
			tauri.Manage(app, c)
			return nil
		},
		ExtendAPI: plugincommand.Handler(map[string]plugincommand.Command{
			"cli_matches": func(*plugincommand.Call) (any, error) { return c.Matches() },
		}, "cli_matches"),
	}
}

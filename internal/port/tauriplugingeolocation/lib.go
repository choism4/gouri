// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-geolocation 2.5.0, src/lib.rs.

// Package tauriplugingeolocation translates the desktop commands of tauri-plugin-geolocation.
package tauriplugingeolocation

import (
	_ "embed"
	"encoding/json"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri"
)

//go:embed api-iife.js
var globalAPI string

// Init exposes the commands registered by tauri_plugin_geolocation::init.
func Init() *tauri.Plugin {
	return &tauri.Plugin{
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			tauri.Manage(app, &Geolocation{app: app})
			return nil
		},
		Name:      "geolocation",
		GlobalAPI: globalAPI,
		ExtendAPI: plugincommand.Handler(map[string]plugincommand.Command{
			"get_current_position": getCurrentPosition,
			"watch_position":       watchPosition,
			"clear_watch":          clearWatch,
			"check_permissions":    checkPermissions,
			"request_permissions":  requestPermissions,
		}),
	}
}

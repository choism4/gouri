//go:build linux && !android

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-single-instance 2.5.5, src/platform_impl/linux.rs.
// Note: Go has no zbus/D-Bus dependency in go.mod; until a D-Bus client is
// wired, Linux launches normally with a warning matching upstream's
// unavailable-session-bus fallback.

package tauripluginsingleinstance

import (
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
)

func dbusNameAndPath(identifier string, customID *string) (name, objPath string) {
	base := identifier
	if customID != nil && *customID != "" {
		base = *customID
	}
	name = base + ".SingleInstance"
	objPath = strings.NewReplacer(".", "/", "-", "_").Replace(name)
	if !strings.HasPrefix(objPath, "/") {
		objPath = "/" + objPath
	}
	return name, objPath
}

func platformInit(_ Callback, dbusID *string) *tauri.Plugin {
	return &tauri.Plugin{
		Name: "single-instance",
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			name, _ := dbusNameAndPath(app.Config().Identifier, dbusID)
			slog.Warn("single-instance: D-Bus session bus binding not yet available in Go port; launching normally", "name", name)
			return nil
		},
	}
}

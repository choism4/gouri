// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-haptics 2.4.2, src/lib.rs.

// Package tauripluginhaptics translates the desktop commands of tauri-plugin-haptics.
package tauripluginhaptics

import (
	_ "embed"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri"
)

//go:embed api-iife.js
var globalAPI string

// Init exposes the commands registered by tauri_plugin_haptics::init.
func Init() *tauri.Plugin {
	return &tauri.Plugin{
		Name:      "haptics",
		GlobalAPI: globalAPI,
		ExtendAPI: plugincommand.Handler(map[string]plugincommand.Command{
			"vibrate":               vibrate,
			"impact_feedback":       impactFeedback,
			"notification_feedback": notificationFeedback,
			"selection_feedback":    selectionFeedback,
		}),
	}
}

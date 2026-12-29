// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-biometric 2.5.0, src/lib.rs.

// Package tauripluginbiometric translates the desktop API of tauri-plugin-biometric.
package tauripluginbiometric

import (
	_ "embed"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri"
)

//go:embed api-iife.js
var globalAPI string

// Init registers the two commands in the desktop handler. The crate also
// ships a JavaScript biometricCipher function but only mobile handles it.
func Init() *tauri.Plugin {
	return newPlugin(desktop{})
}

func newPlugin(b biometric) *tauri.Plugin {
	return &tauri.Plugin{
		Name:      "biometric",
		GlobalAPI: globalAPI,
		ExtendAPI: plugincommand.Handler(map[string]plugincommand.Command{
			"status":       func(*plugincommand.Call) (any, error) { return b.status(), nil },
			"authenticate": func(c *plugincommand.Call) (any, error) { return authenticate(c, b) },
		}),
	}
}

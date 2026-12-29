// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-dialog 2.8.4, src/lib.rs and src/init-iife.js.

// Package tauriplugindialog translates the desktop half of tauri-plugin-dialog 2.8.4: the commands open, save
// and message over the port of rfd. Earlier releases also have ask and confirm commands.
//
// Its managed Dialog also serves the backend builders exposed by pkg/tauriplugin.
package tauriplugindialog

import (
	_ "embed"
	"encoding/json"

	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

//go:embed api-iife.js
var globalAPI string

// initIIFE is src/init-iife.js: window.alert and window.confirm show a message of the plugin.
const initIIFE = `!function(){"use strict";async function n(n,e={},i){return window.__TAURI_INTERNALS__.invoke(n,e,i)}"function"==typeof SuppressedError&&SuppressedError,window.alert=function(e){n("plugin:dialog|message",{message:e.toString()})},window.confirm=async function(e){return"Ok"===await n("plugin:dialog|message",{message:e.toString(),buttons:"OkCancel"})}}();`

// From tauri-plugin-dialog 2.0.0 through 2.8.1, src/init-iife.js.
// The built-in window.confirm moved to message later than the guest API.
//
//go:embed init-before-2.8.2.js
var confirmIIFE string

type dialogAPI struct {
	askUsesOK, booleanMessage, questions, confirmScript bool
}

func apiForVersion(version string) dialogAPI {
	v, err := semver.ParseVersion(version)
	if err != nil || v.Major != 2 {
		return dialogAPI{}
	}
	return dialogAPI{
		askUsesOK:      v.Minor == 0 && v.Patch < 2,
		booleanMessage: v.Minor < 4,
		questions:      v.Minor < 7,
		confirmScript:  v.Minor < 8 || (v.Minor == 8 && v.Patch < 2),
	}
}

// Init mirrors tauri_plugin_dialog::init.
func Init() *tauri.Plugin {
	dialog := &Dialog{}
	return &tauri.Plugin{
		Name:                 "dialog",
		GlobalAPI:            globalAPI,
		InitializationScript: &rt.InitializationScript{Script: initIIFE, ForMainFrameOnly: true},
		InitializationScriptForVersion: func(version string) string {
			if apiForVersion(version).confirmScript {
				return confirmIIFE
			}
			return initIIFE
		},
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			*dialog = *newDialog(app)
			tauri.Manage(app, dialog)
			return nil
		},
		ExtendAPI: dialog.extendAPI,
	}
}

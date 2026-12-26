// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-dialog 2.8.4, src/lib.rs and src/init-iife.js.

// Package tauriplugindialog translates the desktop half of tauri-plugin-dialog 2.8.4: the commands open, save
// and message, over the port of rfd. The guest has no other command; its ask and confirm are messages.
//
// What a Rust program calls on the dialog itself is not here, as Go programs have pkg/plugin for that.
package tauriplugindialog

import (
	_ "embed"
	"encoding/json"

	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

//go:embed api-iife.js
var globalAPI string

// initIIFE is src/init-iife.js: window.alert and window.confirm show a message of the plugin.
const initIIFE = `!function(){"use strict";async function n(n,e={},i){return window.__TAURI_INTERNALS__.invoke(n,e,i)}"function"==typeof SuppressedError&&SuppressedError,window.alert=function(e){n("plugin:dialog|message",{message:e.toString()})},window.confirm=async function(e){return"Ok"===await n("plugin:dialog|message",{message:e.toString(),buttons:"OkCancel"})}}();`

// Init mirrors tauri_plugin_dialog::init.
func Init() *tauri.Plugin {
	dialog := &Dialog{}
	return &tauri.Plugin{
		Name:                 "dialog",
		GlobalAPI:            globalAPI,
		InitializationScript: &rt.InitializationScript{Script: initIIFE, ForMainFrameOnly: true},
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			*dialog = *newDialog(app)
			return nil
		},
		ExtendAPI: dialog.extendAPI,
	}
}

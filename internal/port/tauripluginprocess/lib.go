// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-process 2.4.0, src/lib.rs.

// Package tauripluginprocess translates tauri-plugin-process 2.4.0.
package tauripluginprocess

import (
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Init mirrors tauri_plugin_process::init, exposing commands to exit or restart the current process.
func Init() *tauri.Plugin {
	return &tauri.Plugin{
		Name:      "process",
		ExtendAPI: invoke,
	}
}

func appHandleFromInvoke(i ipc.Invoke) *tauri.AppHandle {
	w, ok := i.Message.Webview().(*tauri.Webview)
	if !ok || w == nil {
		return nil
	}
	return w.AppHandle()
}

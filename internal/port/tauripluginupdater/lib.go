// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-updater 2.14.1, src/lib.rs.

// Package tauripluginupdater translates tauri-plugin-updater 2.14.1: the commands check, download, install and
// download_and_install, with the installers for macOS, Windows and Linux.
//
// What a Rust program can change with Builder and UpdaterBuilder is not here, as Go programs have
// pkg/plugin/updater for that. The configuration is plugins.updater of the configuration of Tauri.
package tauripluginupdater

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

//go:embed api-iife.js
var globalAPI string

// updaterState is UpdaterState.
type updaterState struct{ config Config }

// Init mirrors tauri_plugin_updater::Builder::new().build().
func Init() *tauri.Plugin {
	var app *tauri.AppHandle
	return &tauri.Plugin{
		Name:      "updater",
		GlobalAPI: globalAPI,
		Initialize: func(handle *tauri.AppHandle, raw json.RawMessage) error {
			var state updaterState
			if err := state.config.UnmarshalJSON(raw); err != nil {
				return fmt.Errorf("Error deserializing 'plugins.updater' within your Tauri configuration: %w", err)
			}
			app = handle
			tauri.Manage(handle, state)
			return nil
		},
		ExtendAPI: func(i ipc.Invoke) bool {
			return extendAPI(func() *UpdaterBuilder { return updaterBuilder(app) }, i)
		},
	}
}

// updaterBuilder is UpdaterExt::updater_builder.
func updaterBuilder(app *tauri.AppHandle) *UpdaterBuilder {
	config := tauri.ManagedState[updaterState](app).Get().config
	env := app.Env()
	b := &UpdaterBuilder{
		currentVersion: app.PackageInfo().Version,
		headers:        http.Header{},
		context: updaterContext{
			config:              config,
			runOnMainThread:     app.RunOnMainThread,
			appName:             app.PackageInfo().Name,
			currentExeArgs:      env.ArgsOS,
			onBeforeExit:        app.CleanupBeforeExit,
			restartAfterInstall: true,
		},
	}
	if runtime.GOOS == "linux" {
		b.executablePath = env.AppImage
	}
	if config.AllowDowngrades {
		b.versionComparator = func(current Version, release *RemoteRelease) bool { return release.Version != current }
	}
	return b
}

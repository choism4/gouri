// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-updater 2.14.1, src/lib.rs.

// Package tauripluginupdater translates tauri-plugin-updater 2.14.1: the commands check, download, install and
// download_and_install, with the installers for macOS, Windows and Linux. The configuration is plugins.updater of the
// configuration of Tauri.
package tauripluginupdater

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"

	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

//go:embed api-iife.js
var globalAPI string

// updaterAPI records the guest contract of the locked updater. A missing
// or unrecognized version uses the built-in plugin.
type updaterAPI struct {
	textHeaders  porthttp.TextHeaderParser
	version      string
	minor, patch uint64
}

func apiForVersion(version string) updaterAPI {
	v, err := ParseVersion(version)
	if err != nil || v.Major != 2 {
		return updaterAPI{}
	}
	return updaterAPI{version: version, minor: v.Minor, patch: v.Patch}
}

func (a updaterAPI) before(minor uint64) bool {
	return a.version != "" && a.minor < minor
}

// State is UpdaterState, which the plugin leaves with the application.
type State struct {
	api       updaterAPI
	config    Config
	configure func(*UpdaterBuilder) error
}

// Init is Builder::new().build(). What an application gives to the Builder of Tauri, configure gives to the builder of
// each check, and it can give everything else too. An error of it stops the start of the application.
func Init(configure func(*UpdaterBuilder) error) *tauri.Plugin {
	var app *tauri.AppHandle
	var api updaterAPI
	return &tauri.Plugin{
		Name:      "updater",
		GlobalAPI: globalAPI,
		Initialize: func(handle *tauri.AppHandle, raw json.RawMessage) error {
			api = apiForVersion(handle.PluginVersion("updater"))
			api.textHeaders = porthttp.TextHeadersForVersion(handle.PluginDependencyVersion("updater", "http"))
			state := State{api: api, configure: configure}
			if err := state.config.decode(raw, api); err != nil {
				return fmt.Errorf("Error deserializing 'plugins.updater' within your Tauri configuration: %w", err)
			}
			app = handle
			tauri.Manage(handle, state)
			_, err := NewUpdaterBuilder(handle)
			return err
		},
		ExtendAPI: func(i ipc.Invoke) bool {
			return extendAPI(api, func() (*UpdaterBuilder, error) { return NewUpdaterBuilder(app) }, i)
		},
	}
}

// NewUpdaterBuilder is UpdaterExt::updater_builder, for an application that has the plugin.
func NewUpdaterBuilder(app *tauri.AppHandle) (*UpdaterBuilder, error) {
	state := tauri.ManagedState[State](app).Get()
	config, env := state.config, app.Env()
	b := &UpdaterBuilder{
		currentVersion: app.PackageInfo().Version,
		headers:        http.Header{},
		context: updaterContext{
			api:                 state.api,
			fromTauri:           app.HasTauriConfig(),
			config:              config,
			runOnMainThread:     app.RunOnMainThread,
			appName:             app.PackageInfo().Name,
			currentExeArgs:      env.ArgsOS,
			onBeforeExit:        app.CleanupBeforeExit,
			restartAfterInstall: true,
		},
	}
	if w := config.Windows; w != nil {
		b.InstallerArgs(w.InstallerArgs...)
	}
	if runtime.GOOS == "linux" {
		b.executablePath = env.AppImage
	}
	if config.AllowDowngrades {
		b.versionComparator = func(current Version, release *RemoteRelease) bool { return release.Version != current }
	}
	if state.configure != nil {
		if err := state.configure(b); err != nil {
			return nil, err
		}
	}
	return b, nil
}

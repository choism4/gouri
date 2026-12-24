//go:build android && cgo && mobileplugin

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package main

import (
	"github.com/choism4/gouri/internal/port/tauri"
)

type echoPluginConfig struct {
	Greeting string `json:"greeting"`
}

// newEchoAndroidPlugin registers the shared Kotlin EchoPlugin
// (mobile/plugin/android/src/main/java/org/example/echo/EchoPlugin.kt)
// through tauri.PluginAPI.RegisterAndroidPlugin.
//
// Runtime execution against the Android emulator is switched off in
// .github/workflows/mobile.yml until PR #262 (tauriruntimewry Android adapter)
// and PR #279 (gouri android build/run CLI wiring) merge into port-ledger.
func newEchoAndroidPlugin() (*tauri.PluginBuilder, error) {
	return tauri.PluginSetup(tauri.NewPluginBuilder("echo"), func(_ *tauri.AppHandle, api *tauri.PluginAPI[echoPluginConfig]) error {
		_, err := api.RegisterAndroidPlugin("org.example.echo", "EchoPlugin")
		return err
	})
}

//go:build ios && cgo && mobileplugin

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package main

/*
#include <dlfcn.h>
#include <stdint.h>

static uintptr_t gouri_init_echo_plugin(void) {
    typedef void *(*InitPluginFn)(void);
    InitPluginFn fn = (InitPluginFn)dlsym(RTLD_DEFAULT, "init_plugin_echo");
    if (!fn) {
        return 0;
    }
    return (uintptr_t)fn();
}
*/
import "C"

import (
	"github.com/choism4/gouri/internal/port/tauri"
)

type echoPluginConfig struct {
	Greeting string `json:"greeting"`
}

// newEchoIOSPlugin registers the shared Swift EchoPlugin
// (mobile/plugin/ios/Sources/EchoPlugin.swift) through
// tauri.PluginAPI.RegisterIOSPlugin and mobile/plugin_ios.go.
//
// Runtime execution against the iOS simulator is switched off in
// .github/workflows/mobile.yml until PR #268 (tauriruntimewry iOS adapter)
// and PR #279 (gouri ios build/run CLI wiring) merge into port-ledger.
func newEchoIOSPlugin() (*tauri.PluginBuilder, error) {
	return tauri.PluginSetup(tauri.NewPluginBuilder("echo"), func(_ *tauri.AppHandle, api *tauri.PluginAPI[echoPluginConfig]) error {
		_, err := api.RegisterIOSPlugin(func() uintptr {
			return uintptr(C.gouri_init_echo_plugin())
		})
		return err
	})
}

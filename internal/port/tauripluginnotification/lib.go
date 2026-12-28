// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/lib.rs.

// Package tauripluginnotification translates tauri-plugin-notification 2.8.1.
package tauripluginnotification

import (
	_ "embed"
	"encoding/json"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

//go:embed api-iife.js
var globalAPI string

const initIIFETemplate = `!function(){"use strict";async function i(i,n={},t){return window.__TAURI_INTERNALS__.invoke(i,n,t)}"function"==typeof SuppressedError&&SuppressedError,function(){let n=!1,t="default";function o(i){n=!0,window.Notification.permission=i,n=!1}window.Notification=function(n,t){const o=t||{};!async function(n){"object"==typeof n&&Object.freeze(n),await i("plugin:notification|notify",{options:"string"==typeof n?{title:n}:n})}(Object.assign(o,{title:n}))},window.Notification.requestPermission=async function(){return await i("plugin:notification|request_permission").then(i=>(o("prompt"===i||"prompt-with-rationale"===i?"default":i),i))},Object.defineProperty(window.Notification,"permission",{enumerable:!0,get:()=>t,set:i=>{if(!n)throw new Error("Readonly property");t=i}}),async function(){return"default"!==window.Notification.permission?await Promise.resolve("granted"===window.Notification.permission):!!__TEMPLATE_windows__||await i("plugin:notification|is_permission_granted")}().then(function(i){o(null===i?"default":i?"granted":"denied")})}()}();
`

// The notification constructor exposed to the page also comes from the crate.
//
//go:embed init-before-2.4.js
var initialTemplate string

//go:embed init-2.4.js
var template24 string

// notificationAPI records changes to the desktop plugin. The zero
// value is the current API, including when no Cargo.lock was supplied.
type notificationAPI struct {
	basicCommands     bool
	ignoreSound       bool
	beforeChronometer bool
}

func apiForVersion(version string) notificationAPI {
	v, err := semver.ParseVersion(version)
	if err != nil || v.Major != 2 {
		return notificationAPI{}
	}
	return notificationAPI{
		basicCommands:     v.Minor < 6,
		ignoreSound:       v.Minor < 3 || v.Minor == 3 && v.Patch == 0,
		beforeChronometer: v.Minor < 8,
	}
}

func initScript() string { return scriptForVersion("") }

func scriptForVersion(version string) string {
	template := initIIFETemplate
	if v, err := semver.ParseVersion(version); err == nil && v.Major == 2 {
		switch {
		case v.Minor < 4:
			template = initialTemplate
		case v.Minor == 4:
			template = template24
		}
	}
	isWin := "false"
	if runtime.GOOS == "windows" {
		isWin = "true"
	}
	return strings.ReplaceAll(template, "__TEMPLATE_windows__", isWin)
}

// Get mirrors NotificationExt::notification. Like upstream it panics without the plugin.
func Get(m tauri.Manager) *Notification { return *tauri.ManagedState[*Notification](m).Inner() }

// Init mirrors tauri_plugin_notification::init.
func Init() *tauri.Plugin {
	var n *Notification
	return &tauri.Plugin{
		Name:                           "notification",
		GlobalAPI:                      globalAPI,
		InitializationScriptForVersion: scriptForVersion,
		InitializationScript: &rt.InitializationScript{
			Script:           initScript(),
			ForMainFrameOnly: true,
		},
		Initialize: func(app *tauri.AppHandle, config json.RawMessage) error {
			// The configuration of the plugin is the type (), for which only null is a value.
			if text := string(config); text != "" && text != "null" {
				v, err := serdejson.Parse(config)
				if err != nil {
					return err
				}
				return ipc.InvalidType(v, "unit")
			}
			n = initDesktop(app)
			n.notificationAPI = apiForVersion(app.PluginVersion("notification"))
			tauri.Manage(app, n)
			return nil
		},
		OnPageLoad: func(w *tauri.Webview, payload tauri.PageLoadPayload) {
			if payload.Event == rt.PageLoadEventStarted && n != nil && w != nil {
				n.removeWebviewListeners(w.Label())
			}
		},
		OnEvent: func(_ *tauri.AppHandle, event tauri.RunEvent) {
			if ev, ok := event.Runtime.(rt.RunEventWindowEvent); ok && n != nil {
				if _, destroyed := ev.Event.(rt.WindowEventDestroyed); destroyed {
					n.removeWindowListeners(ev.Label)
				}
			}
		},
		ExtendAPI: func(i ipc.Invoke) bool {
			if n == nil {
				return false
			}
			return n.extendAPI()(i)
		},
	}
}

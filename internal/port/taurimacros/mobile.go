// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from tauri-macros 2.7.6, src/mobile.rs (lines 11-36 and 75-90:
// package/app name env validation and symbol names expected for android_binding! and start_app).
// The native entry implementations themselves belong to A1 (PR #148) and I1 (PR #152)
// and are intentionally not duplicated here.

// Package taurimacros translates the mobile entry-point naming rules from
// tauri-macros 2.7.6 src/mobile.rs.
package taurimacros

import "fmt"

// StartAppSymbol is the C entry symbol emitted on non-Android mobile targets
// (tauri-macros 2.7.6 src/mobile.rs:85-90) and checked by the CLI.
const StartAppSymbol = "start_app"

// EntryPackageEnv reads TAURI_ANDROID_PACKAGE_NAME_PREFIX and
// TAURI_ANDROID_PACKAGE_NAME_APP_NAME using lookupEnv, returning the exact
// error wording from tauri-macros 2.7.6 src/mobile.rs:19-23 when unset.
func EntryPackageEnv(lookupEnv func(string) (string, bool)) (prefix, appName string, err error) {
	var ok bool
	prefix, ok = lookupEnv("TAURI_ANDROID_PACKAGE_NAME_PREFIX")
	if !ok {
		return "", "", fmt.Errorf("`TAURI_ANDROID_PACKAGE_NAME_PREFIX` env var not set, do you have a build script with tauri-build?")
	}
	appName, ok = lookupEnv("TAURI_ANDROID_PACKAGE_NAME_APP_NAME")
	if !ok {
		return "", "", fmt.Errorf("`TAURI_ANDROID_PACKAGE_NAME_APP_NAME` env var not set, do you have a build script with tauri-build?")
	}
	return prefix, appName, nil
}

// AndroidBindingExports returns the exact JNI export symbol names produced by
// tauri::android_binding!(prefix, appName, _start_app, ::tauri::wry) as invoked
// by tauri-macros 2.7.6 src/mobile.rs:80 (expanded from tauri 2.12.7 src/lib.rs:141-165,
// wry 0.57.4 src/android/binding.rs:37-93, and tao 0.37.3 android_binding!).
func AndroidBindingExports(prefix, appName string) []string {
	rustClass := fmt.Sprintf("Java_%s_%s_Rust_", prefix, appName)
	chromeClass := fmt.Sprintf("Java_%s_%s_RustWebChromeClient_", prefix, appName)
	return []string{
		// wry 0.57.4 android_binding! (12 exports)
		rustClass + "onFirstActivityCreateWry",
		rustClass + "onWebviewDestroy",
		rustClass + "handleRequest",
		rustClass + "assetLoaderDomain",
		rustClass + "shouldOverride",
		rustClass + "onEval",
		rustClass + "onPageLoading",
		rustClass + "onPageLoaded",
		rustClass + "ipc",
		rustClass + "handleReceivedTitle",
		chromeClass + "onPermissionRequestNative",
		chromeClass + "onGeolocationPermissionRequestNative",
		// tao 0.37.3 android_binding! (10 exports matching wry Rust.kt)
		rustClass + "onFirstActivityCreate",
		rustClass + "onCreate",
		rustClass + "onStart",
		rustClass + "onResume",
		rustClass + "onPause",
		rustClass + "onStop",
		rustClass + "onDestroy",
		rustClass + "onWindowFocusChanged",
		rustClass + "onLowMemory",
		rustClass + "onNewIntent",
		// tauri 2.12.7 PluginManager exports (2 exports)
		"Java_app_tauri_plugin_PluginManager_handlePluginResponse",
		"Java_app_tauri_plugin_PluginManager_sendChannelData",
	}
}

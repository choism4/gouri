// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package taurimacros

import (
	"slices"
	"strings"
	"testing"
)

func TestEntryPackageEnv(t *testing.T) {
	lookup := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	if _, _, err := EntryPackageEnv(lookup(map[string]string{"TAURI_ANDROID_PACKAGE_NAME_APP_NAME": "app"})); err == nil ||
		!strings.Contains(err.Error(), "`TAURI_ANDROID_PACKAGE_NAME_PREFIX` env var not set, do you have a build script with tauri-build?") {
		t.Fatalf("unexpected prefix error: %v", err)
	}
	if _, _, err := EntryPackageEnv(lookup(map[string]string{"TAURI_ANDROID_PACKAGE_NAME_PREFIX": "com_example"})); err == nil ||
		!strings.Contains(err.Error(), "`TAURI_ANDROID_PACKAGE_NAME_APP_NAME` env var not set, do you have a build script with tauri-build?") {
		t.Fatalf("unexpected app name error: %v", err)
	}
	// When BOTH env vars are missing, tauri-macros 2.7.6 src/mobile.rs:11-36 overwrites
	// the error slot and returns the TAURI_ANDROID_PACKAGE_NAME_APP_NAME error.
	if _, _, err := EntryPackageEnv(lookup(map[string]string{})); err == nil ||
		!strings.Contains(err.Error(), "`TAURI_ANDROID_PACKAGE_NAME_APP_NAME` env var not set, do you have a build script with tauri-build?") {
		t.Fatalf("both-missing error = %v, want APP_NAME error", err)
	}
	p, a, err := EntryPackageEnv(lookup(map[string]string{
		"TAURI_ANDROID_PACKAGE_NAME_PREFIX":   "com_example",
		"TAURI_ANDROID_PACKAGE_NAME_APP_NAME": "my_app_1",
	}))
	if err != nil || p != "com_example" || a != "my_app_1" {
		t.Fatalf("got (%q, %q, %v)", p, a, err)
	}
}

func expectedExports(rustClass, chromeClass string) []string {
	return []string{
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
		"Java_app_tauri_plugin_PluginManager_handlePluginResponse",
		"Java_app_tauri_plugin_PluginManager_sendChannelData",
	}
}

func TestAndroidBindingExportsAndStartApp(t *testing.T) {
	if StartAppSymbol != "start_app" {
		t.Fatalf("StartAppSymbol = %q, want start_app", StartAppSymbol)
	}
	// tao-macros 0.1.4 src/lib.rs:204-218 escapes every '_' in appName to "_1" at export time.
	cases := []struct {
		name        string
		prefix      string
		appName     string
		wantRust    string
		wantChrome  string
	}{
		{"hyphen_app", "io_x", "my_app", "Java_io_x_my_1app_Rust_", "Java_io_x_my_1app_RustWebChromeClient_"},
		{"underscore_digit_app", "io_x", "my_app_1", "Java_io_x_my_1app_11_Rust_", "Java_io_x_my_1app_11_RustWebChromeClient_"},
		{"underscore_prefix_plain_app", "io_some_1team", "app2", "Java_io_some_1team_app2_Rust_", "Java_io_some_1team_app2_RustWebChromeClient_"},
		{"multiple_underscores_digit", "io_a_1b", "c_d_2", "Java_io_a_1b_c_1d_12_Rust_", "Java_io_a_1b_c_1d_12_RustWebChromeClient_"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := AndroidBindingExports(tc.prefix, tc.appName)
			want := expectedExports(tc.wantRust, tc.wantChrome)
			if !slices.Equal(got, want) {
				t.Fatalf("AndroidBindingExports(%q, %q) mismatch:\ngot =%v\nwant=%v", tc.prefix, tc.appName, got, want)
			}
		})
	}
}

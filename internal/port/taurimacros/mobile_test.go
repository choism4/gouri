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
	p, a, err := EntryPackageEnv(lookup(map[string]string{
		"TAURI_ANDROID_PACKAGE_NAME_PREFIX":   "com_example",
		"TAURI_ANDROID_PACKAGE_NAME_APP_NAME": "my_app_1",
	}))
	if err != nil || p != "com_example" || a != "my_app_1" {
		t.Fatalf("got (%q, %q, %v)", p, a, err)
	}
}

func TestAndroidBindingExportsAndStartApp(t *testing.T) {
	if StartAppSymbol != "start_app" {
		t.Fatalf("StartAppSymbol = %q, want start_app", StartAppSymbol)
	}
	got := AndroidBindingExports("com_example", "my_app_1")
	if len(got) != 24 {
		t.Fatalf("export count = %d, want 24", len(got))
	}
	for _, want := range []string{
		"Java_com_example_my_app_1_Rust_onFirstActivityCreateWry",
		"Java_com_example_my_app_1_Rust_ipc",
		"Java_com_example_my_app_1_RustWebChromeClient_onPermissionRequestNative",
		"Java_com_example_my_app_1_RustWebChromeClient_onGeolocationPermissionRequestNative",
		"Java_com_example_my_app_1_Rust_onCreate",
		"Java_com_example_my_app_1_Rust_onNewIntent",
		"Java_app_tauri_plugin_PluginManager_handlePluginResponse",
		"Java_app_tauri_plugin_PluginManager_sendChannelData",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("missing export %q in %v", want, got)
		}
	}
}

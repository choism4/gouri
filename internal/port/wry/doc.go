// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Go translation of wry 0.57.4, src/*.rs (shared modules only).

// Package wry is the Go translation of the wry crate's shared modules.
// Files and names follow upstream so the two can be compared side by side.
//
// All files in this package are untagged and do not import any OS-tagged
// package so they remain usable on macOS, Windows, Linux, iOS, and Android.
//
// Platform backends (src/webview2, src/wkwebview, src/webkitgtk, src/android)
// are not implemented here; where lib.rs and web_context.rs forward to a
// platform backend, this package declares interfaces only. *WebView does not
// implement the per-platform extension interfaces (WebViewExtWindows,
// WebViewExtUnix, WebViewExtDarwin, WebViewExtMacOS, WebViewExtIOS,
// WebViewExtAndroid); those extension impl rows belong to platform adapters.
//
// src/inject_initialization_scripts.rs is not translated here: upstream compiles
// it only on Android (and unit tests) and relies on the dom_query HTML5 parser
// crate, which has no Go stdlib equivalent and is not in go.mod. When the Android
// slice translates it, all seven upstream tests are required:
//   - tests::test_no_scripts_returns_original_response
//   - tests::test_non_html_response_not_modified
//   - tests::test_inject_single_script
//   - tests::test_inject_multiple_scripts
//   - tests::test_inject_script_creates_head_if_missing
//   - tests::test_inject_script_creates_html_structure_if_missing
//   - tests::test_csp_header_updated_with_script_hashes
package wry

// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Go translation of wry 0.57.4, src/wkwebview.

// Package wkwebview is the Go translation of wry's WKWebView backend, for macOS and iOS.
//
// Only webkit_darwin.go, appkit_darwin.go and uikit_ios.go call the operating system. Everything else
// goes through the interfaces in webkit.go and has no build tag, so the order of the native
// calls, the retain counts and the threads can be tested on every system without a window.
//
// What macOS and iOS share upstream is shared here. The parts behind
// cfg(target_os = "macos") are in mod_appkit.go and those for iOS in mod_uikit.go, both behind the
// interface in half.go.
//
// Who retains and releases what is written down in OWNERSHIP.md, the origin of the page in
// ORIGIN.md. The runtime does not use this package yet.
package wkwebview

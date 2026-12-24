// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// scripts/bundle.global.js is copied byte-for-byte from tauri 2.12.7
// (dual-licensed Apache-2.0 OR MIT). See bundle_global_test.go for its SHA-256.

package tauri

// GlobalTauriScript returns the unchanged scripts/bundle.global.js from tauri 2.12.7.
func GlobalTauriScript() string {
	return script("bundle.global")
}

// GlobalTauriScriptSHA256 is the pinned SHA-256 of tauri 2.12.7 scripts/bundle.global.js.
const GlobalTauriScriptSHA256 = "9d930033a51fa4880268bbc2504f73e2575e23854537a0f8bbe07d423c35e3e6"

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The two bundle.global.js files are copied byte-for-byte from crates/tauri/scripts
// in tauri-v2.12.7 and tauri-v2.13.1 (the latter is identical in 2.13.0)
// (dual-licensed Apache-2.0 OR MIT). See bundle_global_test.go for its SHA-256.

package tauri

import "github.com/choism4/gouri/internal/port/semver"

func coreAtLeast13Patch1(crateVersion string) bool {
	v, err := semver.ParseVersion(crateVersion)
	return err == nil && v.Major == 2 && v.Compare(semver.Version{Major: 2, Minor: 13, Patch: 1}) >= 0
}

func coreAtLeast13(crateVersion string) bool {
	v, err := semver.ParseVersion(crateVersion)
	return err == nil && v.Major == 2 && v.Minor >= 13
}

// GlobalTauriScriptForVersion selects the upstream global API belonging to
// the imported crate. Keep the legacy bundle for projects without a lock,
// consistent with the fallback for app.tauri_version.
func GlobalTauriScriptForVersion(crateVersion string) string {
	if coreAtLeast13(crateVersion) {
		return script("bundle.global.2.13")
	}
	return GlobalTauriScript()
}

// GlobalTauriScript returns the unchanged scripts/bundle.global.js from tauri 2.12.7.
func GlobalTauriScript() string {
	return script("bundle.global")
}

// GlobalTauriScriptSHA256 is the pinned SHA-256 of tauri 2.12.7 scripts/bundle.global.js.
const GlobalTauriScriptSHA256 = "9d930033a51fa4880268bbc2504f73e2575e23854537a0f8bbe07d423c35e3e6"

func (w *Webview) usesCore13() bool {
	if w == nil {
		return false
	}
	ctx := w.manager().context
	return ctx != nil && coreAtLeast13(ctx.TauriCrateVersion)
}

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/mod.rs, for the systems whose part of muda is not translated.

//go:build !windows && (!darwin || ios) && (!linux || android)

package tauri

func newMenuSystem(*AppHandle) (menuSystem, error) {
	return nil, MissingSliceError{"muda for this system"}
}

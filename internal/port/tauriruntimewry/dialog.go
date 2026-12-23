// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/dialog/mod.rs.
//
// Departure per port/ARCHITECTURE.md (Panics rule):
//   - Returns ErrDialogUnsupported instead of panicking with unimplemented!()
//     on non-Windows platforms.

package tauriruntimewry

import "errors"

// ErrDialogUnsupported is returned by DialogError on non-Windows platforms.
var ErrDialogUnsupported = errors.New("Error dialog is not implemented for this platform")

// DialogError mirrors dialog::error (src/dialog/mod.rs:11-19).
// Only pass trusted strings because Windows task dialogs render hyperlinks.
func DialogError(sys DialogWinSys, isWindows bool, commonControlsV6 bool, errMsg string) error {
	if !isWindows {
		return ErrDialogUnsupported
	}
	DialogErrorWindows(sys, commonControlsV6, errMsg)
	return nil
}

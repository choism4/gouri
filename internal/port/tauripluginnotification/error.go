// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/error.rs.

package tauripluginnotification

// Error mirrors tauri_plugin_notification::Error on desktop.
type Error struct {
	Cause error
}

func (e Error) Error() string {
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return "notification error"
}

func (e Error) Unwrap() error {
	return e.Cause
}

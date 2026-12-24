//go:build darwin && !ios

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/desktop.rs (macOS).

package tauripluginnotification

import "github.com/choism4/gouri/internal/port/notifyrust"

// setApplication is replaced by tests: it can be called once in a process.
var setApplication = notifyrust.SetApplication

func configurePlatformNotification(_ *notifyrust.Notification, identifier string, isDev bool) error {
	if isDev {
		identifier = "com.apple.Terminal"
	}
	_ = setApplication(identifier)
	return nil
}

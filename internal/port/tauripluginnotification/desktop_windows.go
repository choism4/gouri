//go:build windows

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/desktop.rs (Windows).

package tauripluginnotification

import (
	"path/filepath"

	"github.com/choism4/gouri/internal/port/notifyrust"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func configurePlatformNotification(n *notifyrust.Notification, identifier string, _ bool) error {
	exe, err := tauriutils.CurrentExe()
	if err != nil {
		return Error{Cause: err}
	}
	if isInstalled(filepath.Dir(exe)) {
		n.AppID(identifier)
	}
	return nil
}

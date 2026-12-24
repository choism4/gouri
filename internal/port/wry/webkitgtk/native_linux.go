//go:build linux && !android

// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream: the libraries, which upstream links.

package webkitgtk

import native "github.com/choism4/gouri/internal/port/sys/webkitgtk"

var _ webkit = (*native.API)(nil)

// Load loads WebKitGTK 4.1 and what it needs. Call it once GTK is initialized, on the thread of GTK, which
// has to be locked with runtime.LockOSThread. The error names what is missing.
func Load() error {
	api, err := native.Load()
	if err != nil {
		return err
	}
	sys = api
	return nil
}

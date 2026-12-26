// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/open.rs.

package tauripluginopener

import (
	"os"

	"github.com/choism4/gouri/internal/port/open"
)

func openTarget(target string, with *string) error {
	if with != nil {
		return open.WithDetached(target, *with)
	}
	return open.ThatDetached(target)
}

// OpenURL mirrors tauri_plugin_opener::open_url.
func OpenURL(url string, with *string) error {
	return openTarget(url, with)
}

// OpenPath mirrors tauri_plugin_opener::open_path.
func OpenPath(p string, with *string) error {
	if with == nil {
		if _, err := os.Stat(p); err != nil {
			return open.IOError(err)
		}
	}
	return openTarget(p, with)
}

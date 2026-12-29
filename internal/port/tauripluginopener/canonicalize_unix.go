//go:build !windows

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/reveal_item_in_dir.rs, canonicalize.

package tauripluginopener

import (
	"github.com/choism4/gouri/internal/port/open"
	"github.com/choism4/gouri/internal/port/tauri/scope"
)

func canonicalize(p string) (string, error) {
	// Check the original path before resolving it. An empty name must
	// fail instead of resolving to the current directory.
	c, err := scope.Canonicalize(p)
	if err != nil {
		return "", open.IOError(err)
	}
	return c, nil
}

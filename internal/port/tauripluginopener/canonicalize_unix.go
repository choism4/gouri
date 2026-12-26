//go:build !windows

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/reveal_item_in_dir.rs, canonicalize.

package tauripluginopener

import (
	"path/filepath"

	"github.com/choism4/gouri/internal/port/open"
)

func canonicalize(p string) (string, error) {
	c, err := filepath.EvalSymlinks(p)
	if err == nil {
		c, err = filepath.Abs(c)
	}
	if err != nil {
		return "", open.IOError(err)
	}
	return c, nil
}

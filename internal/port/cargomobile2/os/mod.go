// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/os/{linux,macos,windows}/mod.rs
// (replace_path_separator only; editor/tool launching belongs to later slices).

package osutil

import (
	"runtime"
	"strings"
)

// ReplacePathSeparator mirrors cargo_mobile2::os::replace_path_separator.
// On Windows it replaces '\' with '/'; on Unix it returns path unchanged.
func ReplacePathSeparator(path string) string {
	return ReplacePathSeparatorForOS(path, runtime.GOOS)
}

// ReplacePathSeparatorForOS allows deterministic cross-OS testing.
func ReplacePathSeparatorForOS(path, goos string) string {
	if goos == "windows" {
		return strings.ReplaceAll(path, `\`, "/")
	}
	return path
}

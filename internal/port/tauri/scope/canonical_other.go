// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build !darwin && !windows

package scope

import "path/filepath"

func canonicalizeUnixPath(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	// Safe: EvalSymlinks has already resolved symlinks to a real path.
	return filepath.Abs(real)
}

func canonicalizeWindowsPath(path string) (string, error) {
	// Fallback only reached when unit tests exercise Windows-mode paths on non-Windows.
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return ensureWindowsVerbatim(real), nil
}

func tryCanonicalizeIfExistsWindows(p string) (string, error) {
	return p, nil
}

//go:build !windows

// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriutils

import "path/filepath"

func canonicalStartup(path string) (string, error) { return filepath.EvalSymlinks(path) }

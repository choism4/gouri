// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from tauri-utils 2.10.4, src/lib.rs (lines 388-407: display_path, write_if_changed).

package tauriutils

import (
	"bytes"
	"os"
	"strings"
)

// DisplayPath matches tauri_utils::display_path on POSIX targets by normalizing
// duplicate separators and redundant "." segments while preserving "..".
// (dunce::simplified only alters Windows extended-length \\?\ prefixes.)
func DisplayPath(p string) string {
	if p == "" {
		return ""
	}
	isAbs := strings.HasPrefix(p, "/")
	parts := strings.Split(p, "/")
	var kept []string
	for i, part := range parts {
		if part == "" {
			continue
		}
		if part == "." {
			if i == 0 && !isAbs && len(kept) == 0 {
				kept = append(kept, ".")
			}
			continue
		}
		kept = append(kept, part)
	}
	if isAbs {
		return "/" + strings.Join(kept, "/")
	}
	if len(kept) == 0 {
		return "."
	}
	return strings.Join(kept, "/")
}

// WriteIfChanged matches tauri_utils::write_if_changed (tauri-utils 2.10.4 src/lib.rs:397-407):
// compare raw bytes and skip writing only when the existing file matches identically.
func WriteIfChanged(path string, content []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return nil
	}
	return os.WriteFile(path, content, 0o644)
}

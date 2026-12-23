// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from tauri-utils 2.10.4, src/lib.rs (lines 388-407: display_path, write_if_changed).

package tauriutils

import (
	"bytes"
	"os"
	"path/filepath"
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

// writeFileAtomic writes content to a temporary file in the same directory as path,
// preserves existing file permissions (defaulting to 0o644), and renames it into place.
// On any write or close error the temporary file is removed and the original file is
// left intact. This is an intentional safety departure from upstream's truncating
// std::fs::write.
func writeFileAtomic(path string, content []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".gouri-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// WriteIfChanged compares raw bytes against the existing file (matching
// tauri_utils::write_if_changed, tauri-utils 2.10.4 src/lib.rs:397-407) and skips
// writing when identical. When bytes differ it replaces the file atomically via
// writeFileAtomic (safety departure from upstream truncating std::fs::write).
func WriteIfChanged(path string, content []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return nil
	}
	return writeFileAtomic(path, content)
}

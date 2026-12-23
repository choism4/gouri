// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from tauri-utils 2.10.4, src/lib.rs (lines 388-407: display_path, write_if_changed).

package tauriutils

import (
	"bytes"
	"fmt"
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

// writeFileAtomic resolves symlinks first (writing beside the real target so
// links stay intact and dangling links return an error instead of being silently
// replaced), checks that an existing target is writable without truncating it
// (so read-only files are refused as upstream refuses them), writes content to a
// temporary file in the target's directory, preserves existing permissions
// (defaulting to 0o644), and renames it into place.
// On any error the temporary file is removed and the original file is left intact.
func writeFileAtomic(path string, content []byte) error {
	target := path
	if linfo, err := os.Lstat(path); err == nil {
		if linfo.Mode()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return fmt.Errorf("failed to resolve symlink %s: %w", path, err)
			}
			target = resolved
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	mode := os.FileMode(0o644)
	if info, err := os.Stat(target); err == nil {
		mode = info.Mode().Perm()
		// Open O_WRONLY without O_TRUNC so read-only files (e.g. 0444) are
		// refused by the OS without modifying a single byte.
		f, err := os.OpenFile(target, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		_ = f.Close()
	} else if !os.IsNotExist(err) {
		return err
	}

	dir := filepath.Dir(target)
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
	if err := os.Rename(tmpPath, target); err != nil {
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

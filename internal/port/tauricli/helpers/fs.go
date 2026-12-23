// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/helpers/fs.rs.

package helpers

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
)

// CopyFile mirrors crate::helpers::fs::copy_file.
func CopyFile(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return fmt.Errorf("failed to copy file %s: %w", from, err)
	}
	if info.IsDir() {
		return fmt.Errorf("failed to copy file %s: not a file", from)
	}
	destDir := filepath.Dir(to)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", destDir, err)
	}
	in, err := os.Open(from)
	if err != nil {
		return fmt.Errorf("failed to copy file %s: %w", from, err)
	}
	defer in.Close()
	perm := info.Mode().Perm()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return fmt.Errorf("failed to copy file %s: %w", from, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("failed to copy file %s: %w", from, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("failed to copy file %s: %w", from, err)
	}
	// Preserve exact permission bits regardless of umask or pre-existing destination.
	if err := os.Chmod(to, perm); err != nil {
		return fmt.Errorf("failed to copy file %s: %w", from, err)
	}
	return nil
}

// FindInDirectory mirrors crate::helpers::fs::find_in_directory.
// Currently does not traverse subdirectories. Entries are sorted for determinism.
func FindInDirectory(dir, globPattern string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("failed to read directory %s: %w", dir, err)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})
	for _, entry := range entries {
		full := filepath.Join(dir, entry.Name())
		matched, err := path.Match(globPattern, entry.Name())
		if err != nil {
			return "", fmt.Errorf("failed to parse glob pattern %s: %w", globPattern, err)
		}
		if matched {
			return full, nil
		}
	}
	return "", fmt.Errorf("No file found in %s matching %s", dir, globPattern)
}

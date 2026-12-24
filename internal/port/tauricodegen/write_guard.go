// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauricodegen

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ensureWithinRoot verifies that dest stays within root after resolving all
// symlinks along its existing prefix (including dangling final symlinks).
// It is a no-op when root is empty.
func ensureWithinRoot(root, dest string) error {
	if root == "" {
		return nil
	}
	absRoot, err := canonicalizeWithExistingAncestor(root)
	if err != nil {
		return fmt.Errorf("failed to resolve output root %q: %w", root, err)
	}
	absDest, err := canonicalizeWithExistingAncestor(dest)
	if err != nil {
		return fmt.Errorf("failed to resolve destination %q: %w", dest, err)
	}
	if !isWithinRoot(absRoot, absDest) {
		return fmt.Errorf("refusing to write outside output root %q: %q resolves to %q", absRoot, dest, absDest)
	}
	return nil
}

// ensureWritableFileUnderRoot verifies that path stays inside root and is not
// itself a symlink (live or dangling). It is a no-op when root is empty.
func ensureWritableFileUnderRoot(root, path string) error {
	if root == "" {
		return nil
	}
	if err := ensureWithinRoot(root, path); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to write through symlink %q", path)
	}
	return nil
}

// writeIfChangedUnderRoot checks root/symlink containment right before any
// read or write and writes content only when changed.
func writeIfChangedUnderRoot(root, path string, content []byte) error {
	if err := ensureWritableFileUnderRoot(root, path); err != nil {
		return err
	}
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return nil
	}
	return os.WriteFile(path, content, 0o644)
}

func isWithinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	parentPrefix := ".." + string(filepath.Separator)
	return rel != ".." && !strings.HasPrefix(rel, parentPrefix)
}

// canonicalizeWithExistingAncestor resolves symlinks along the deepest existing
// prefix of path (including dangling symlinks) and re-appends non-existent tail
// segments so symlink escapes are caught before creating directories or files.
func canonicalizeWithExistingAncestor(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	cur := abs
	var tail []string
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			res := real
			for i := len(tail) - 1; i >= 0; i-- {
				res = filepath.Join(res, tail[i])
			}
			return filepath.Clean(res), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		if info, lerr := os.Lstat(cur); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			linkTarget, rerr := os.Readlink(cur)
			if rerr != nil {
				return "", rerr
			}
			if !filepath.IsAbs(linkTarget) {
				linkTarget = filepath.Join(filepath.Dir(cur), linkTarget)
			}
			cur = filepath.Clean(linkTarget)
			continue
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs), nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

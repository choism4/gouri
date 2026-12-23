// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4 src/platform/starting_binary.rs.

package tauriutils

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// StartingBinary caches the canonical path of the current executable (or error)
// resolved on first access, mirroring tauri_utils::platform::starting_binary::StartingBinary.
type StartingBinary struct {
	path string
	err  error
}

var (
	startingBinaryOnce sync.Once
	startingBinaryVal  StartingBinary
)

func getStartingBinary() StartingBinary {
	startingBinaryOnce.Do(func() {
		startingBinaryVal = newStartingBinary(runtime.GOOS, false, os.Executable)
	})
	return startingBinaryVal
}

func newStartingBinary(goos string, allowSymlinkMacOS bool, currentExe func() (string, error)) StartingBinary {
	dangerousPath, err := currentExe()
	if err != nil {
		return StartingBinary{err: err}
	}
	if symlink, ok := startingBinaryHasSymlink(dangerousPath, goos, allowSymlinkMacOS); ok {
		return StartingBinary{
			err: fmt.Errorf("StartingBinary found current_exe() that contains a symlink on a non-allowed platform: %s", symlink),
		}
	}
	resolved, err := filepath.EvalSymlinks(dangerousPath)
	if err != nil {
		return StartingBinary{err: err}
	}
	return StartingBinary{path: resolved}
}

// Cloned returns a copy of the cached executable path or a fresh error with the
// same message, matching StartingBinary::cloned.
func (s StartingBinary) Cloned() (string, error) {
	if s.err != nil {
		return "", errors.New(s.err.Error())
	}
	return s.path, nil
}

// startingBinaryHasSymlink checks path and every ancestor for symlinks on macOS
// when allowSymlinkMacOS is false; returns ("", false) on other platforms or
// when symlinks are explicitly allowed.
func startingBinaryHasSymlink(path, goos string, allowSymlinkMacOS bool) (string, bool) {
	if goos != "darwin" || allowSymlinkMacOS {
		return "", false
	}
	cur := path
	for {
		info, err := os.Lstat(cur)
		if err == nil && info.Mode()&fs.ModeSymlink != 0 {
			return cur, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		cur = parent
	}
}

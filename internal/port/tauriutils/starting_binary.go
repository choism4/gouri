// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4 src/platform/starting_binary.rs.
package tauriutils

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/choism4/gouri/internal/port/rustpath"
)

// Cache success and failure at package initialization, before main can
// change directory or an updater can replace the executable.
var startupBinary = newStartingBinary(runtime.GOOS, os.Executable)

type startingBinary struct {
	path string
	err  error
}

type invalidDataError struct{ msg string }

func (e invalidDataError) Error() string { return e.msg }
func (e invalidDataError) Unwrap() error { return os.ErrInvalid }

func newStartingBinary(goos string, executable func() (string, error)) startingBinary {
	path, err := executable()
	if err != nil {
		return startingBinary{err: err}
	}
	if link := symlinkAncestor(goos, path); link != "" {
		return startingBinary{err: invalidDataError{msg: fmt.Sprintf("StartingBinary found current_exe() that contains a symlink on a non-allowed platform: %s", link)}}
	}
	resolved, err := canonicalStartup(path)
	return startingBinary{resolved, err}
}

func (b startingBinary) cloned() (string, error) {
	if b.err == nil {
		return b.path, nil
	}
	// Do not expose a mutable cached PathError to the caller.
	var pe *os.PathError
	if errors.As(b.err, &pe) {
		copyErr := *pe
		return "", &copyErr
	}
	if errors.Is(b.err, os.ErrInvalid) {
		return "", invalidDataError{msg: b.err.Error()}
	}
	return "", errors.New(b.err.Error())
}

// Default feature set, without process-relaunch-dangerous-allow-symlink-macos.
func symlinkAncestor(goos, path string) string {
	if goos != "darwin" {
		return ""
	}
	// Path::ancestors preserves link/.. until link itself has been checked.
	style := rustpath.Unix
	if filepath.Separator == '\\' {
		style = rustpath.Windows
	}
	for _, ancestor := range style.Ancestors(path) {
		if info, err := os.Lstat(ancestor); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return ancestor
		}
	}
	return ""
}

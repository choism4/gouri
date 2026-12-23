// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build darwin

package scope

import (
	"bytes"
	"path/filepath"
	"syscall"
	"unsafe"
)

const darwinPathMax = 1024 // MAXPATHLEN

// canonicalizeUnixPath matches Rust std::fs::canonicalize on Darwin (realpath):
// resolves symlinks AND recovers canonical on-disk casing on case-insensitive APFS/HFS+.
func canonicalizeUnixPath(path string) (string, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err == nil {
		defer syscall.Close(fd)
		var buf [darwinPathMax]byte
		_, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), uintptr(syscall.F_GETPATH), uintptr(unsafe.Pointer(&buf[0])))
		if errno == 0 {
			if end := bytes.IndexByte(buf[:], 0); end >= 0 {
				return string(buf[:end]), nil
			}
		}
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(real)
}

func canonicalizeWindowsPath(path string) (string, error) {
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

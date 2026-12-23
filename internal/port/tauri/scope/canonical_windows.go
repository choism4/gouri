// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build windows

package scope

import (
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathNameByHandleW  = kernel32.NewProc("GetFinalPathNameByHandleW")
)

const (
	winVolumeNameDOS = 0x0
)

func canonicalizeUnixPath(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(real)
}

// canonicalizeWindowsPath matches Rust std::fs::canonicalize on Windows by
// calling CreateFileW + GetFinalPathNameByHandleW (VOLUME_NAME_DOS) directly.
// Unlike filepath.Abs + filepath.EvalSymlinks, this handles verbatim \\?\ paths,
// \\?\UNC\ paths, embedded "..", 8.3 short names, and on-disk casing identically.
func canonicalizeWindowsPath(path string) (string, error) {
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	h, err := syscall.CreateFile(
		ptr,
		0,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(h)

	buf := make([]uint16, 260)
	for {
		r1, _, callErr := procGetFinalPathNameByHandleW.Call(
			uintptr(h),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			winVolumeNameDOS,
		)
		if r1 == 0 {
			return "", callErr
		}
		if int(r1) < len(buf) {
			return syscall.UTF16ToString(buf[:r1]), nil
		}
		buf = make([]uint16, int(r1)+1)
	}
}

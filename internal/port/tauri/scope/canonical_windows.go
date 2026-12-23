// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build windows

package scope

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32                      = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathNameByHandleW = kernel32.NewProc("GetFinalPathNameByHandleW")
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

// normalizeVerbatimDiskDotDot mirrors Rust's Windows path handling: on verbatim
// disk paths (\\?\X:\...), strip the prefix before calling Win32 normalization
// so embedded ".." / "." / "/" behave the same as Rust std::fs::metadata and
// std::fs::canonicalize.
func normalizeVerbatimDiskDotDot(path string) string {
	if len(path) >= 6 && strings.HasPrefix(path, `\\?\`) && isASCIIAlpha(path[4]) && path[5] == ':' {
		rest := path[4:]
		if strings.Contains(rest, `..`) || strings.Contains(rest, `/`) || strings.Contains(rest, `\.\`) || strings.Contains(rest, `\\`) {
			if full, err := syscall.FullPath(rest); err == nil {
				return `\\?\` + full
			}
		}
	}
	return path
}

// canonicalizeWindowsPath matches Rust std::fs::canonicalize on Windows by
// calling CreateFileW + GetFinalPathNameByHandleW (VOLUME_NAME_DOS) directly.
func canonicalizeWindowsPath(path string) (string, error) {
	target := normalizeVerbatimDiskDotDot(path)
	ptr, err := syscall.UTF16PtrFromString(target)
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

// tryCanonicalizeIfExistsWindows matches Rust `if !path.exists() { Ok(path) } else { fs::canonicalize(path) }`
// on Windows, including device paths like \\.\NUL and \\.\COM2 where Rust's
// metadata check returns false (ERROR_INVALID_PARAMETER).
func tryCanonicalizeIfExistsWindows(p string) (string, error) {
	target := normalizeVerbatimDiskDotDot(p)
	ptr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return p, nil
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
		// Does not exist or cannot be opened (matches path.exists() == false).
		return p, nil
	}
	defer syscall.CloseHandle(h)

	// Verify file info can be queried (fails on device handles like \\.\NUL / \\.\COM2,
	// matching Rust std::fs::metadata returning Err -> exists() == false).
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &info); err != nil {
		return p, nil
	}

	buf := make([]uint16, 260)
	for {
		r1, _, _ := procGetFinalPathNameByHandleW.Call(
			uintptr(h),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			winVolumeNameDOS,
		)
		if r1 == 0 {
			// Device path or handle without DOS volume path.
			return p, nil
		}
		if int(r1) < len(buf) {
			return syscall.UTF16ToString(buf[:r1]), nil
		}
		buf = make([]uint16, int(r1)+1)
	}
}

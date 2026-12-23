// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build windows

package scope

import (
	"errors"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32                         = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathNameByHandleW    = kernel32.NewProc("GetFinalPathNameByHandleW")
	procGetFileInformationByHandleEx = kernel32.NewProc("GetFileInformationByHandleEx")
)

const (
	winVolumeNameDOS           = 0x0
	winErrorSharingViolation   = syscall.Errno(32)
	winFileFlagOpenReparsePt   = 0x00200000
	winFileAttributeTagInfoCls = 9
)

type fileAttributeTagInfo struct {
	FileAttributes uint32
	ReparseTag     uint32
}

func canonicalizeUnixPath(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	// Safe: EvalSymlinks has already resolved symlinks and normalized the target.
	return filepath.Abs(real)
}

func getFinalPathNameByHandle(h syscall.Handle) (string, error) {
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

// canonicalizeWindowsPath matches Rust std::fs::canonicalize on Windows by
// calling CreateFileW + GetFinalPathNameByHandleW (VOLUME_NAME_DOS) directly.
// Already-verbatim paths (\\?\...) are passed through unchanged, matching
// Rust library/std/src/sys/path/windows.rs:112-121.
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
	return getFinalPathNameByHandle(h)
}

type realWinFSAPI struct{}

func (realWinFSAPI) Open(path string) (uintptr, error) {
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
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
	return uintptr(h), err
}

func (realWinFSAPI) Close(h uintptr) error {
	return syscall.CloseHandle(syscall.Handle(h))
}

func (realWinFSAPI) GetFileInfo(h uintptr) error {
	var info syscall.ByHandleFileInformation
	return syscall.GetFileInformationByHandle(syscall.Handle(h), &info)
}

func (realWinFSAPI) GetFinalPath(h uintptr) (string, error) {
	return getFinalPathNameByHandle(syscall.Handle(h))
}

func (realWinFSAPI) FindFirstFile(path string) (bool, error) {
	// Never let Win32 wildcard expansion match an unrelated file, while skipping
	// the `?` inside a leading `\\?\` or `\\.\` prefix.
	if hasWildcardOutsideVerbatimPrefix(path) {
		return false, nil
	}
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	var data syscall.Win32finddata
	sh, err := syscall.FindFirstFile(ptr, &data)
	if err != nil {
		return false, err
	}
	_ = syscall.FindClose(sh)
	return true, nil
}

func (realWinFSAPI) IsAccessOrSharingErr(err error) bool {
	return errors.Is(err, syscall.ERROR_ACCESS_DENIED) || errors.Is(err, winErrorSharingViolation)
}

func (realWinFSAPI) Canonicalize(path string) (string, error) {
	return canonicalizeWindowsPath(path)
}

// tryCanonicalizeIfExistsWindows matches Rust `if !path.exists() { Ok(path) } else { fs::canonicalize(path) }`
// on Windows, including FindFirstFile fallback on access/sharing errors and
// propagating GetFinalPathNameByHandleW errors after positive metadata.
func tryCanonicalizeIfExistsWindows(p string) (string, error) {
	return tryResolveWindowsWithAPI(p, realWinFSAPI{})
}

func windowsLongPath(p string) string {
	if strings.HasPrefix(p, `\\?\`) || strings.HasPrefix(p, `\\.\`) || len(p) < 248 {
		return p
	}
	return ensureWindowsVerbatim(p)
}

func isAccessOrSharingErr(err error) bool {
	return errors.Is(err, syscall.ERROR_ACCESS_DENIED) || errors.Is(err, winErrorSharingViolation)
}

func getFileAttrTagInfo(h syscall.Handle) (fileAttributeTagInfo, error) {
	var tagInfo fileAttributeTagInfo
	r1, _, callErr := procGetFileInformationByHandleEx.Call(
		uintptr(h),
		winFileAttributeTagInfoCls,
		uintptr(unsafe.Pointer(&tagInfo)),
		uintptr(unsafe.Sizeof(tagInfo)),
	)
	if r1 == 0 {
		return fileAttributeTagInfo{}, callErr
	}
	return tagInfo, nil
}

// isSymlink matches Rust std::fs::FileType::is_symlink on Windows
// (library/std/src/sys/fs/windows.rs:1181-1188, 1468-1540): open the entry
// itself with access 0 and FILE_FLAG_OPEN_REPARSE_POINT, read its attribute tag
// information, and fall back to FindFirstFile only on ERROR_ACCESS_DENIED or
// ERROR_SHARING_VIOLATION (skipping a leading `\\?\` or `\\.\` prefix before
// checking for Win32 wildcards).
func isSymlink(path string) bool {
	p := strings.TrimRight(path, `\/`)
	if p == "" || (len(p) == 2 && isASCIIAlpha(p[0]) && p[1] == ':') {
		return false
	}
	openPath := windowsLongPath(p)
	ptr, err := syscall.UTF16PtrFromString(openPath)
	if err != nil {
		return false
	}
	h, err := syscall.CreateFile(
		ptr,
		0,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_BACKUP_SEMANTICS|winFileFlagOpenReparsePt,
		0,
	)
	if err == nil {
		defer syscall.CloseHandle(h)
		var info syscall.ByHandleFileInformation
		if err := syscall.GetFileInformationByHandle(h, &info); err != nil {
			return false
		}
		if info.FileAttributes&winFileAttrReparsePoint == 0 {
			return false
		}
		tagInfo, err := getFileAttrTagInfo(h)
		if err != nil {
			return false
		}
		return isNameSurrogateReparsePoint(tagInfo.FileAttributes, tagInfo.ReparseTag)
	}
	if !isAccessOrSharingErr(err) {
		return false
	}
	if hasWildcardOutsideVerbatimPrefix(openPath) {
		return false
	}
	var data syscall.Win32finddata
	sh, findErr := syscall.FindFirstFile(ptr, &data)
	if findErr != nil {
		return false
	}
	_ = syscall.FindClose(sh)
	return isNameSurrogateReparsePoint(data.FileAttributes, data.Reserved0)
}

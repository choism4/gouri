// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriutils

import (
	"os"
	"syscall"
	"unsafe"
)

var startupFinalPath = syscall.NewLazyDLL("kernel32.dll").NewProc("GetFinalPathNameByHandleW")

// Rust std::fs::canonicalize preserves the verbatim DOS or UNC prefix.
func canonicalStartup(path string) (string, error) {
	fail := func(err error) (string, error) { return "", &os.PathError{Op: "canonicalize", Path: path, Err: err} }
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return fail(err)
	}
	h, err := syscall.CreateFile(p, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return fail(err)
	}
	defer syscall.CloseHandle(h)
	for buf := make([]uint16, 260); ; {
		n, _, e := startupFinalPath.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
		if n == 0 {
			return fail(e)
		}
		if n < uintptr(len(buf)) {
			return syscall.UTF16ToString(buf[:n]), nil
		}
		buf = make([]uint16, n+1)
	}
}

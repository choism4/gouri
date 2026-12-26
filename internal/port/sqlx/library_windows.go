// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package sqlx

import (
	"syscall"
	"unsafe"
)

var loadLibraryEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LoadLibraryExW")

const loadLibrarySearchSystem32 = 0x800

func openLibrary(path string) (uintptr, error) {
	flags := uintptr(0)
	if path == "" {
		// Windows has it since 10. A file of this name beside the program is not meant.
		path, flags = "winsqlite3.dll", loadLibrarySearchSystem32
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	h, _, err := loadLibraryEx.Call(uintptr(unsafe.Pointer(name)), 0, flags)
	if h == 0 {
		return 0, err
	}
	return h, nil
}

func symbol(library uintptr, name string) (uintptr, error) {
	return syscall.GetProcAddress(syscall.Handle(library), name)
}

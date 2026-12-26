// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauripluginlog

import (
	"os"
	"syscall"
)

// appendTo opens a file as Rust does: it can be renamed and removed while it is open, which os.OpenFile does not allow.
func appendTo(path string) (*os.File, error) {
	const access = 0x120114 // FILE_GENERIC_WRITE & !FILE_WRITE_DATA: each line goes to the end
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(name, access, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_ALWAYS, 0, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

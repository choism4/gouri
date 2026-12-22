//go:build unix

package plugin

import (
	"io/fs"
	"syscall"
)

// fileInoOf is the device and inode of an lstat FileInfo.
func fileInoOf(fi fs.FileInfo) fsFileIno {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st != nil {
		return fsFileIno{dev: uint64(st.Dev), ino: uint64(st.Ino)} //nolint:unconvert // widths differ by OS
	}
	return fsFileIno{}
}

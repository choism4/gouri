//go:build unix && !linux && !darwin

// Package scopedfile opens previously resolved file names.
package scopedfile

import (
	"os"
	"syscall"
)

// Open refuses a replacement symlink at the last component.
func Open(path string, flags int, mode os.FileMode) (*os.File, error) {
	return os.OpenFile(path, flags|syscall.O_NOFOLLOW, mode)
}

const directoryFlag = syscall.O_DIRECTORY

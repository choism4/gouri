package scopedfile

import (
	"os"
	"syscall"
)

const (
	directoryFlag = syscall.O_DIRECTORY
	searchFlag    = 0x40000000 | directoryFlag // O_SEARCH
)

func Open(path string, flags int, mode os.FileMode) (*os.File, error) {
	const noFollowAny = 0x20000000 // O_NOFOLLOW_ANY
	return os.OpenFile(path, flags|noFollowAny, mode)
}

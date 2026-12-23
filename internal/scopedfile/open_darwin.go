package scopedfile

import (
	"os"
	"runtime"
	"syscall"

	"github.com/ebitengine/purego"
)

func Open(path string, flags int, mode os.FileMode) (*os.File, error) {
	const noFollowAny = 0x20000000 // O_NOFOLLOW_ANY
	return os.OpenFile(path, flags|noFollowAny, mode)
}

var renameat func(int32, string, int32, string) int32

func init() { purego.RegisterLibFunc(&renameat, purego.RTLD_DEFAULT, "renameat") }

func renameBetween(from *os.File, old string, to *os.File, name string) error {
	rc := renameat(int32(from.Fd()), old, int32(to.Fd()), name)
	runtime.KeepAlive(from)
	runtime.KeepAlive(to)
	if rc != 0 {
		return &os.LinkError{Op: "renameat", Old: old, New: name, Err: syscall.EIO}
	}
	return nil
}

const directoryFlag = syscall.O_DIRECTORY

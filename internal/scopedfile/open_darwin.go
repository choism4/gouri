package scopedfile

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	directoryFlag = syscall.O_DIRECTORY
	searchFlag    = 0x40000000 | directoryFlag // O_SEARCH
)

func Open(path string, flags int, mode os.FileMode) (*os.File, error) {
	const noFollowAny = 0x20000000 // O_NOFOLLOW_ANY
	return os.OpenFile(path, flags|noFollowAny, mode)
}

// SyscallN captures errno on the same thread as the libc call.
func libcAt(symbol string, dir *os.File, name string, args ...uintptr) (uintptr, error) {
	fn, err := purego.Dlsym(purego.RTLD_DEFAULT, symbol)
	if err != nil {
		return 0, err
	}
	ptr, err := syscall.BytePtrFromString(name)
	if err != nil {
		return 0, err
	}
	argv := append([]uintptr{dir.Fd(), uintptr(unsafe.Pointer(ptr))}, args...)
	result, _, errno := purego.SyscallN(fn, argv...)
	runtime.KeepAlive(dir)
	runtime.KeepAlive(ptr)
	if int32(result) == -1 {
		return 0, &os.PathError{Op: symbol, Path: name, Err: syscall.Errno(uint32(errno))}
	}
	return result, nil
}

func renameBetween(from *os.File, old string, to *os.File, name string) error {
	ptr, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	_, err = libcAt("renameat", from, old, to.Fd(), uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(to)
	runtime.KeepAlive(ptr)
	return err
}

func (d *searchDir) Mkdir(name string, mode os.FileMode) error {
	_, err := libcAt("mkdirat", d.File, name, uintptr(mode.Perm()))
	return err
}

func (d *searchDir) OpenFile(name string, flags int, mode os.FileMode) (*os.File, error) {
	// Darwin arm64 passes openat's variadic mode on the stack. Supply it
	// there as well as in the fourth argument used by amd64.
	perm := uintptr(mode.Perm())
	fd, err := libcAt("openat", d.File, name, uintptr(flags|syscall.O_CLOEXEC), perm, 0, 0, 0, 0, perm)
	if err != nil {
		return nil, err
	}
	return os.NewFile(fd, name), nil
}

func (d *searchDir) Lstat(name string) (os.FileInfo, error) {
	const symlink = 0x00200000 // O_SYMLINK
	f, err := d.OpenFile(name, syscall.O_EVTONLY|symlink, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

func (d *searchDir) unlink(name string, dir bool) error {
	var flags uintptr
	if dir {
		flags = 0x80
	} // AT_REMOVEDIR
	_, err := libcAt("unlinkat", d.File, name, flags)
	return err
}

package scopedfile

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

func Open(path string, flags int, mode os.FileMode) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, os.ErrInvalid
	}
	fd, err := openNoLinks(path, flags|syscall.O_CLOEXEC, uint32(mode.Perm()))
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}

func openNoLinks(path string, flags int, mode uint32) (int, error) {
	// Linux openat2(2), using the common syscall number except on MIPS.
	const resolveNoSymlinks = 0x04
	const atFDCWD = ^uintptr(99)
	const openat2 = 437
	if !strings.HasPrefix(runtime.GOARCH, "mips") {
		p, err := syscall.BytePtrFromString(path)
		if err != nil {
			return -1, err
		}
		how := struct{ Flags, Mode, Resolve uint64 }{Flags: uint64(flags), Resolve: resolveNoSymlinks}
		if flags&os.O_CREATE != 0 {
			how.Mode = uint64(mode)
		}
		fd, _, errno := syscall.Syscall6(openat2, atFDCWD, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&how)), unsafe.Sizeof(how), 0, 0)
		switch errno {
		case 0:
			return int(fd), nil
		case syscall.ENOSYS, syscall.EPERM, syscall.EACCES, syscall.EINVAL:
		default:
			return -1, errno
		}
	}
	return openByComponent(path, flags, mode)
}

func openByComponent(path string, flags int, mode uint32) (int, error) {
	const pathOnly = 0x200000 // O_PATH
	const dirFlags = pathOnly | syscall.O_DIRECTORY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
	dir, err := syscall.Open("/", dirFlags, 0)
	if err != nil {
		return -1, err
	}
	defer func() { syscall.Close(dir) }()
	rest := strings.TrimPrefix(path, "/")
	for {
		part, tail, more := strings.Cut(rest, "/")
		if !more {
			if part == "" {
				part = "."
			}
			return syscall.Openat(dir, part, flags|syscall.O_NOFOLLOW, mode)
		}
		next, err := syscall.Openat(dir, part, dirFlags, 0)
		if err != nil {
			return -1, err
		}
		syscall.Close(dir)
		dir, rest = next, tail
	}
}

func renameBetween(from *os.File, old string, to *os.File, name string) error {
	err := syscall.Renameat(int(from.Fd()), old, int(to.Fd()), name)
	runtime.KeepAlive(from)
	runtime.KeepAlive(to)
	return err
}

const directoryFlag = syscall.O_DIRECTORY

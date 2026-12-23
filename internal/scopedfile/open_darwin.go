package scopedfile

import (
	"os"
	"runtime"
	"syscall"
	"time"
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

// Search-only parents cannot be passed to os.OpenRoot. Read metadata
// relative to the descriptor without opening the entry, including FIFOs.
func (d *searchDir) Lstat(name string) (os.FileInfo, error) {
	const noFollow = 0x0020 // AT_SYMLINK_NOFOLLOW
	symbol := "fstatat"
	if runtime.GOARCH == "amd64" {
		symbol = "fstatat64"
	}
	info := &entryInfo{name: name}
	var pin runtime.Pinner
	pin.Pin(&info.stat)
	defer pin.Unpin()
	_, err := libcAt(symbol, d.File, name, uintptr(unsafe.Pointer(&info.stat)), noFollow)
	if err != nil {
		return nil, err
	}
	return info, nil
}

type entryInfo struct {
	name string
	stat syscall.Stat_t
}

func (i *entryInfo) Name() string       { return i.name }
func (i *entryInfo) Size() int64        { return i.stat.Size }
func (i *entryInfo) IsDir() bool        { return i.Mode().IsDir() }
func (i *entryInfo) ModTime() time.Time { return time.Unix(i.stat.Mtimespec.Unix()) }
func (i *entryInfo) Sys() any           { return &i.stat }
func (i *entryInfo) Mode() os.FileMode {
	m := os.FileMode(i.stat.Mode & 0777)
	switch i.stat.Mode & syscall.S_IFMT {
	case syscall.S_IFBLK, syscall.S_IFWHT:
		m |= os.ModeDevice
	case syscall.S_IFCHR:
		m |= os.ModeDevice | os.ModeCharDevice
	case syscall.S_IFDIR:
		m |= os.ModeDir
	case syscall.S_IFIFO:
		m |= os.ModeNamedPipe
	case syscall.S_IFLNK:
		m |= os.ModeSymlink
	case syscall.S_IFSOCK:
		m |= os.ModeSocket
	}
	if i.stat.Mode&syscall.S_ISUID != 0 {
		m |= os.ModeSetuid
	}
	if i.stat.Mode&syscall.S_ISGID != 0 {
		m |= os.ModeSetgid
	}
	if i.stat.Mode&syscall.S_ISVTX != 0 {
		m |= os.ModeSticky
	}
	return m
}

func (d *searchDir) unlink(name string, dir bool) error {
	var flags uintptr
	if dir {
		flags = 0x80
	} // AT_REMOVEDIR
	_, err := libcAt("unlinkat", d.File, name, flags)
	return err
}

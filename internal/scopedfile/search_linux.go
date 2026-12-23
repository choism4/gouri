package scopedfile

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

const searchFlag = 0x200000 | directoryFlag // O_PATH

func (d *searchDir) Mkdir(name string, mode os.FileMode) error {
	defer runtime.KeepAlive(d)
	return syscall.Mkdirat(int(d.Fd()), name, uint32(mode.Perm()))
}
func (d *searchDir) OpenFile(name string, flags int, mode os.FileMode) (*os.File, error) {
	defer runtime.KeepAlive(d)
	fd, err := syscall.Openat(int(d.Fd()), name, flags|syscall.O_CLOEXEC, uint32(mode.Perm()))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}
func (d *searchDir) Lstat(name string) (os.FileInfo, error) {
	f, err := d.OpenFile(name, 0x200000|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}
func (d *searchDir) unlink(name string, dir bool) error {
	defer runtime.KeepAlive(d)
	if !dir {
		return syscall.Unlinkat(int(d.Fd()), name)
	}
	ptr, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	const atRemovedir = 0x200
	_, _, errno := syscall.Syscall(syscall.SYS_UNLINKAT, d.Fd(), uintptr(unsafe.Pointer(ptr)), atRemovedir)
	if errno != 0 {
		return errno
	}
	return nil
}

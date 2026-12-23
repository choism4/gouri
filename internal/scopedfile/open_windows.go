package scopedfile

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var finalPath = syscall.NewLazyDLL("kernel32.dll").NewProc("GetFinalPathNameByHandleW")

func verifyName(f *os.File, path string) error {
	buf := make([]uint16, 32768)
	n, _, err := finalPath.Call(f.Fd(), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
	runtime.KeepAlive(f)
	if n == 0 {
		return err
	}
	if n >= uintptr(len(buf)) {
		return os.ErrInvalid
	}
	name := syscall.UTF16ToString(buf[:n])
	if strings.HasPrefix(name, `\\?\UNC\`) {
		name = `\\` + name[8:]
	} else {
		name = strings.TrimPrefix(name, `\\?\`)
	}
	// Preserve case in the path, including on case-sensitive NTFS directories.
	if len(name) >= 2 && name[1] == ':' && strings.EqualFold(name[:2], filepath.VolumeName(path)) {
		name = path[:2] + name[2:]
	}
	if name != path {
		return os.ErrPermission
	}
	return nil
}

func Open(path string, flags int, mode os.FileMode) (*os.File, error) {
	// Defer truncation until the handle has been checked. Creation is relative
	// to a verified directory, including when the last name does not exist.
	var f *os.File
	var err error
	if flags&os.O_CREATE != 0 {
		root, e := parentRoot(filepath.Dir(path))
		if e != nil {
			return nil, e
		}
		defer root.Close()
		f, err = root.OpenFile(filepath.Base(path), flags&^os.O_TRUNC, mode)
	} else {
		f, err = os.OpenFile(path, flags&^os.O_TRUNC, mode)
	}
	if err != nil {
		return nil, err
	}
	err = verifyName(f, path)
	if err == nil && flags&os.O_TRUNC != 0 {
		err = f.Truncate(0)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

const directoryFlag = 0

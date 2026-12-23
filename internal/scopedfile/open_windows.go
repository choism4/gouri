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

func handleName(handle syscall.Handle) (string, error) {
	var buf [32768]uint16
	n, _, err := finalPath.Call(uintptr(handle), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
	// A mounted volume without a DOS drive letter only has a volume GUID.
	if n == 0 && err == syscall.ERROR_PATH_NOT_FOUND {
		const volumeNameGUID = 1
		n, _, err = finalPath.Call(uintptr(handle), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), volumeNameGUID)
	}
	if n == 0 {
		return "", err
	}
	if n >= uintptr(len(buf)) {
		return "", os.ErrInvalid
	}
	name := syscall.UTF16ToString(buf[:n])
	switch {
	case strings.HasPrefix(name, `\\?\UNC\`):
		name = `\\` + name[8:]
	case !strings.HasPrefix(name, `\\?\Volume{`):
		name = strings.TrimPrefix(name, `\\?\`)
	}
	return filepath.Clean(name), nil
}

// FinalDirectory resolves a drive root or mounted volume before matching
// scopes. Open only for metadata, including on network shares.
func FinalDirectory(path string) (string, error) {
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	const readAttributes = 0x80
	h, err := syscall.CreateFile(ptr, readAttributes, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(h)
	return handleName(h)
}

func verifyName(f *os.File, path string) error {
	name, err := handleName(syscall.Handle(f.Fd()))
	runtime.KeepAlive(f)
	if err != nil {
		return err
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

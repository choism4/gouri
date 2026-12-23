//go:build linux && (amd64 || arm64)

package plugin

import (
	"io/fs"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// statxBuf is struct statx of the kernel, up to the fields used here.
type statxBuf struct {
	mask  uint32
	_     [28]byte
	ino   uint64
	_     [40]byte
	btime struct {
		sec  int64
		nsec uint32
		_    int32
	}
	_ [160]byte
}

// fileIdentifier reads the identities for one scan.
type fileIdentifier struct{}

// identify reads the identity of the file info describes. The error is
// fs.ErrNotExist if the file is not at path anymore. The creation time comes from statx
// only, and not on every file system.
func (*fileIdentifier) identify(path string, info os.FileInfo, _ fsSnapshotEntry) (fileIdentity, error) {
	const (
		atFDCWD           = -100
		atSymlinkNofollow = 0x100
		statxIno          = 0x100
		statxBtime        = 0x800
	)
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileIdentity{}, nil
	}
	id := fileIdentity{volume: uint64(st.Dev), file: st.Ino}
	nr := uintptr(332) // amd64
	if runtime.GOARCH == "arm64" {
		nr = 291
	}
	name, err := syscall.BytePtrFromString(path)
	if err != nil {
		return id, nil
	}
	cwd := atFDCWD
	var x statxBuf
	_, _, errno := syscall.Syscall6(nr, uintptr(cwd), uintptr(unsafe.Pointer(name)), atSymlinkNofollow, statxIno|statxBtime, uintptr(unsafe.Pointer(&x)), 0)
	if errno == syscall.ENOENT || errno == 0 && x.ino != st.Ino {
		return fileIdentity{}, fs.ErrNotExist // gone, or another file by now
	}
	id.failed = errno != 0 && errno != syscall.ENOSYS
	if errno == 0 && x.mask&statxBtime != 0 {
		id.born = x.btime.sec*1e9 + int64(x.btime.nsec)
	}
	return id, nil
}

//go:build linux && (amd64 || arm64)

package plugin

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// statxBuf is struct statx of the kernel, up to the field used here.
type statxBuf struct {
	mask  uint32
	_     [76]byte
	btime struct {
		sec  int64
		nsec uint32
		_    int32
	}
	_ [160]byte
}

// birthTime returns when the file was created, or 0 if that is not known. Only statx
// tells it, and not on every file system.
func birthTime(path string, _ os.FileInfo) int64 {
	const (
		atFDCWD           = -100
		atSymlinkNofollow = 0x100
		statxBtime        = 0x800
	)
	nr := uintptr(332) // amd64
	if runtime.GOARCH == "arm64" {
		nr = 291
	}
	name, err := syscall.BytePtrFromString(path)
	if err != nil {
		return 0
	}
	cwd := atFDCWD
	var st statxBuf
	_, _, errno := syscall.Syscall6(nr, uintptr(cwd), uintptr(unsafe.Pointer(name)), atSymlinkNofollow, statxBtime, uintptr(unsafe.Pointer(&st)), 0)
	if errno != 0 || st.mask&statxBtime == 0 {
		return 0
	}
	return st.btime.sec*1e9 + int64(st.btime.nsec)
}

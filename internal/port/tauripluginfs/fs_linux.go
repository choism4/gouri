// SPDX-License-Identifier: MIT OR Apache-2.0

package tauripluginfs

import (
	"io"
	"runtime"
	"syscall"
	"unsafe"
)

func times(st *syscall.Stat_t) (at, mt syscall.Timespec) { return st.Atim, st.Mtim }

// birthtime asks statx, as fstat of Linux does not have the time.
func birthtime(_ *syscall.Stat_t, fd int, name string, follow bool) *uint64 {
	number, ok := map[string]uintptr{"386": 383, "amd64": 332, "arm": 397, "arm64": 291, "loong64": 291, "riscv64": 291, "ppc64le": 383, "s390x": 379}[runtime.GOARCH]
	if !ok {
		return nil
	}
	const (
		fdcwd           = -100
		symlinkNofollow = 0x100
		emptyPath       = 0x1000
		btime           = 0x800
	)
	flags := uintptr(0)
	if fd >= 0 {
		flags = emptyPath
	} else if fd = fdcwd; !follow {
		flags = symlinkNofollow
	}
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return nil
	}
	var x struct { // struct statx
		mask uint32
		_    [76]byte
		sec  int64 // stx_btime, at 80
		nsec uint32
		_    [164]byte
	}
	if _, _, e := syscall.Syscall6(number, uintptr(fd), uintptr(unsafe.Pointer(p)), flags, btime, uintptr(unsafe.Pointer(&x)), 0); e != 0 || x.mask&btime == 0 { //nolint:gosec // is a descriptor or AT_FDCWD
		return nil
	}
	return msec(x.sec*1e9 + int64(x.nsec))
}

func copyFile(from, to string) error {
	r, mode, err := openSource(from)
	if err != nil {
		return err
	}
	defer r.Close()
	w, _, err := openTarget(to, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	if e := w.Close(); err == nil {
		err = e
	}
	return err
}

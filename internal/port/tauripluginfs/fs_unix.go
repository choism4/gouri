//go:build unix

// SPDX-License-Identifier: MIT OR Apache-2.0
//
// What std::fs of Rust 1.100 does on Unix, as package os has other rules in places.

package tauripluginfs

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"

	"github.com/choism4/gouri/internal/port/rustio"
)

func openFile(name string, o openOptions) (*os.File, error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	flags := os.O_RDONLY
	switch write := o.write || o.append; {
	case o.read && write:
		flags = os.O_RDWR
	case write:
		flags = os.O_WRONLY
	}
	if o.append {
		flags |= os.O_APPEND
	}
	switch {
	case o.createNew:
		flags |= os.O_CREATE | os.O_EXCL
	default:
		if o.create {
			flags |= os.O_CREATE
		}
		if o.truncate {
			flags |= os.O_TRUNC
		}
	}
	mode := uint32(0o666)
	if o.mode != nil {
		mode = *o.mode
	}
	// OpenOptionsExt cannot override the access mode.
	flags |= o.customFlags &^ syscall.O_ACCMODE
	return open(name, flags, mode)
}

func open(name string, flags int, mode uint32) (*os.File, error) {
	if strings.IndexByte(name, 0) >= 0 {
		return nil, rustio.ErrNUL
	}
	m := os.FileMode(mode & 0o777)
	for bit, with := range map[uint32]os.FileMode{syscall.S_ISUID: os.ModeSetuid, syscall.S_ISGID: os.ModeSetgid, syscall.S_ISVTX: os.ModeSticky} {
		if mode&bit != 0 {
			m |= with
		}
	}
	return os.OpenFile(name, flags, m) //nolint:gosec // the scope has allowed the path
}

func mkdir(name string, mode uint32) error {
	if strings.IndexByte(name, 0) >= 0 {
		return rustio.ErrNUL
	}
	return syscall.Mkdir(name, mode)
}

func removeFile(name string) error { return syscall.Unlink(name) }
func removeDir(name string) error  { return syscall.Rmdir(name) }

// removeDirAll removes a link itself.
func removeDirAll(name string, info *fileInfo) error {
	if !info.IsDirectory && !info.IsSymlink {
		return syscall.ENOTDIR
	}
	return os.RemoveAll(name)
}

// rename can put a folder in the place of an empty one, which os.Rename refuses.
func rename(from, to string) error { return syscall.Rename(from, to) }

func isLink(_ string, e fs.DirEntry) bool { return e.Type()&fs.ModeSymlink != 0 }

func metadata(name string, follow bool) (*fileInfo, error) {
	var st syscall.Stat_t
	stat := syscall.Lstat
	if follow {
		stat = syscall.Stat
	}
	if err := again(func() error { return stat(name, &st) }); err != nil {
		return nil, err
	}
	info := infoOf(&st)
	info.Birthtime = birthtime(&st, -1, name, follow)
	return info, nil
}

func fileMetadata(f *os.File) (*fileInfo, error) {
	c, err := f.SyscallConn()
	if err != nil {
		return nil, err
	}
	var info *fileInfo
	if e := c.Control(func(fd uintptr) {
		var st syscall.Stat_t
		if err = again(func() error { return syscall.Fstat(int(fd), &st) }); err == nil { //nolint:gosec // is a descriptor
			info = infoOf(&st)
			info.Birthtime = birthtime(&st, int(fd), "", true) //nolint:gosec // is a descriptor
		}
	}); e != nil {
		return nil, e
	}
	return info, err
}

func again(run func() error) error {
	for {
		if err := run(); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

func ptr[T any](v T) *T { return &v }

func infoOf(st *syscall.Stat_t) *fileInfo {
	mode := uint32(st.Mode)
	kind := mode & syscall.S_IFMT
	at, mt := times(st)
	return &fileInfo{ //nolint:gosec // the numbers keep their bits, as in Rust
		IsFile: kind == syscall.S_IFREG, IsDirectory: kind == syscall.S_IFDIR, IsSymlink: kind == syscall.S_IFLNK,
		Size: uint64(st.Size), Mtime: msec(mt.Nano()), Atime: msec(at.Nano()), Readonly: mode&0o222 == 0,
		Dev: ptr(uint64(st.Dev)), Ino: ptr(uint64(st.Ino)), Mode: ptr(mode), Nlink: ptr(uint64(st.Nlink)), UID: ptr(st.Uid), GID: ptr(st.Gid),
		Rdev: ptr(uint64(st.Rdev)), Blksize: ptr(uint64(st.Blksize)), Blocks: ptr(uint64(st.Blocks)),
	}
}

// openSource opens the source of a copy and returns its mode.
func openSource(name string) (*os.File, uint32, error) {
	f, err := openFile(name, openOptions{read: true})
	if err != nil {
		return nil, 0, err
	}
	info, err := fileMetadata(f)
	if err == nil && !info.IsFile {
		err = errNotFile
	}
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, *info.Mode, nil
}

func openTarget(name string, mode uint32) (f *os.File, regular bool, err error) {
	if f, err = openFile(name, openOptions{write: true, create: true, truncate: true, mode: ptr(mode & 0o7777)}); err != nil {
		return nil, false, err
	}
	info, err := fileMetadata(f)
	if err == nil && info.IsFile {
		regular = true
		err = control(f, func(fd int) error { return syscall.Fchmod(fd, mode&0o7777) })
	}
	if err != nil {
		f.Close()
		return nil, false, err
	}
	return f, regular, nil
}

func control(f *os.File, run func(fd int) error) error {
	c, err := f.SyscallConn()
	if err != nil {
		return err
	}
	if e := c.Control(func(fd uintptr) { err = again(func() error { return run(int(fd)) }) }); e != nil { //nolint:gosec // is a descriptor
		return e
	}
	return err
}

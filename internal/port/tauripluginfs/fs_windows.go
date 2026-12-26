// SPDX-License-Identifier: MIT OR Apache-2.0
//
// What std::fs of Rust 1.100 does on Windows, as package os has other rules in places.

package tauripluginfs

import (
	"io/fs"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/tauri/scope"
)

var procCopyFileExW = syscall.NewLazyDLL("kernel32.dll").NewProc("CopyFileExW")

func wide(name string) (*uint16, error) {
	if strings.IndexByte(name, 0) >= 0 {
		return nil, rustio.ErrNUL
	}
	return syscall.UTF16PtrFromString(name)
}

// openFile shares the file with all, also with those who rename or remove it, which os.OpenFile does not.
func openFile(name string, o openOptions) (*os.File, error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	const (
		appendOnly  = 0x120114 // FILE_GENERIC_WRITE & !FILE_WRITE_DATA
		openReparse = 0x200000 // FILE_FLAG_OPEN_REPARSE_POINT
		share       = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	)
	access, how, flags := uint32(0), uint32(syscall.OPEN_EXISTING), uint32(0)
	if o.read {
		access = syscall.GENERIC_READ
	}
	if o.append {
		access |= appendOnly
	} else if o.write {
		access |= syscall.GENERIC_WRITE
	}
	switch {
	case o.createNew:
		how, flags = syscall.CREATE_NEW, openReparse
	case o.create:
		how = syscall.OPEN_ALWAYS // CREATE_ALWAYS refuses hidden files
	case o.truncate:
		how = syscall.TRUNCATE_EXISTING
	}
	p, err := wide(name)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, access, share, nil, how, flags, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(h), name)
	if o.truncate && how == syscall.OPEN_ALWAYS {
		if err := f.Truncate(0); err != nil {
			f.Close()
			return nil, err
		}
	}
	return f, nil
}

func mkdir(name string, _ uint32) error {
	p, err := wide(name)
	if err != nil {
		return err
	}
	return syscall.CreateDirectory(p, nil)
}

func removeFile(name string) error { return os.Remove(name) }

func removeDir(name string) error {
	p, err := wide(name)
	if err != nil {
		return err
	}
	return syscall.RemoveDirectory(p)
}

func removeDirAll(name string, info *fileInfo) error {
	if *info.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return syscall.Errno(267) // ERROR_DIRECTORY
	}
	return os.RemoveAll(name)
}

func rename(from, to string) error { return os.Rename(from, to) }

func copyFile(from, to string) error {
	a, err := wide(from)
	if err != nil {
		return err
	}
	b, err := wide(to)
	if err != nil {
		return err
	}
	if ok, _, e := procCopyFileExW.Call(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), 0, 0, 0, 0); ok == 0 {
		return e
	}
	return nil
}

// isLink is also true for a junction.
func isLink(folder string, e fs.DirEntry) bool {
	return e.Type()&fs.ModeSymlink != 0 || e.Type()&fs.ModeIrregular != 0 && scope.IsSymlink(folder+`\`+e.Name())
}

func metadata(name string, follow bool) (*fileInfo, error) {
	if follow {
		info, err := os.Stat(name)
		return infoOf(info, false), err
	}
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	return infoOf(info, info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 && scope.IsSymlink(name)), nil
}

func fileMetadata(f *os.File) (*fileInfo, error) {
	info, err := f.Stat()
	return infoOf(info, false), err
}

func infoOf(info os.FileInfo, link bool) *fileInfo {
	if info == nil {
		return nil
	}
	out := &fileInfo{Size: uint64(info.Size()), IsSymlink: link, Mtime: msec(info.ModTime().UnixNano())} //nolint:gosec // is not negative
	attributes := uint32(0)
	if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		attributes = d.FileAttributes
		out.Mtime, out.Atime, out.Birthtime = msec(d.LastWriteTime.Nanoseconds()), msec(d.LastAccessTime.Nanoseconds()), msec(d.CreationTime.Nanoseconds())
	}
	out.FileAttributes = &attributes
	out.Readonly = attributes&syscall.FILE_ATTRIBUTE_READONLY != 0
	out.IsDirectory = !link && attributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0
	out.IsFile = !link && !out.IsDirectory
	return out
}

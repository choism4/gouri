package plugin

import (
	"io/fs"
	"os"
	"syscall"
	"unsafe"
)

var procGetVolumeInformationByHandleW = syscall.NewLazyDLL("kernel32.dll").NewProc("GetVolumeInformationByHandleW")

// identifyFile reads the identity of the file at path. The error is fs.ErrNotExist if
// there is none anymore. A volume without object IDs, such as FAT, has no file numbers
// that survive a rename, so files on it stay unknown.
//
// To open a file costs much more than to list it. The listing that info comes from has the
// file number and the creation time, so if they are those of prev, its identity still holds.
func identifyFile(path string, info os.FileInfo, prev fsSnapshotEntry) (fileIdentity, error) {
	const (
		fileFlagOpenReparsePoint = 0x00200000
		fileSupportsObjectIDs    = 0x00010000
	)
	if prev.id.known() && os.SameFile(prev.info, info) && creationTime(prev.info) == creationTime(info) {
		return prev.id, nil
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return fileIdentity{}, nil
	}
	// No access is asked for and everything is shared, so nobody is kept from using,
	// renaming or deleting the file.
	h, err := syscall.CreateFile(name, 0,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil,
		syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|fileFlagOpenReparsePoint, 0)
	if err != nil {
		if os.IsNotExist(err) {
			return fileIdentity{}, err
		}
		return fileIdentity{}, nil
	}
	defer func() { _ = syscall.CloseHandle(h) }()

	var flags uint32
	if ok, _, _ := procGetVolumeInformationByHandleW.Call(uintptr(h), 0, 0, 0, 0, uintptr(unsafe.Pointer(&flags)), 0, 0); ok == 0 || flags&fileSupportsObjectIDs == 0 {
		return fileIdentity{}, nil
	}
	var d syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &d); err != nil {
		return fileIdentity{}, nil
	}
	// Where the listing has no file numbers, os.SameFile opens the file when it is first asked
	// about it. That has to happen now, not in the next scan, when it may be another file.
	if !os.SameFile(info, info) {
		return fileIdentity{}, fs.ErrNotExist
	}
	return fileIdentity{
		volume: uint64(d.VolumeSerialNumber),
		file:   uint64(d.FileIndexHigh)<<32 | uint64(d.FileIndexLow),
		born:   d.CreationTime.Nanoseconds(),
	}, nil
}

func creationTime(info os.FileInfo) syscall.Filetime {
	if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.CreationTime
	}
	return syscall.Filetime{}
}

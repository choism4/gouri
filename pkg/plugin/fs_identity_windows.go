package plugin

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32                         = syscall.NewLazyDLL("kernel32.dll")
	procGetVolumeInformationByHandle = kernel32.NewProc("GetVolumeInformationByHandleW")
	procGetFinalPathNameByHandle     = kernel32.NewProc("GetFinalPathNameByHandleW")
)

// watchVolume is what the identities on one volume are worth.
type watchVolume struct {
	serial uint32
	// A volume without object IDs, such as FAT, exFAT and ReFS, has no file numbers that
	// survive a rename.
	identifies bool
	// NTFS counts in the file number how often it was given out, so it stands for one file only.
	// That is known of a disk of this computer. A server can call anything NTFS.
	unique bool
}

// fileIdentifier reads the identities for one scan.
type fileIdentifier struct {
	// To open a file costs much more than to list it. All files of a folder are on its volume, so
	// if that has no identities, one look at the folder saves opening them.
	volumes map[string]watchVolume
}

// identify reads the identity of the file at path. The error is fs.ErrNotExist if the file that
// info describes is not there anymore.
//
// The listing that info comes from has the file number and the creation time, so if they are
// those of prev, its identity still holds and the file is not opened.
func (f *fileIdentifier) identify(path string, info os.FileInfo, prev fsSnapshotEntry) (fileIdentity, error) {
	if prev.id.known() && os.SameFile(prev.info, info) && (prev.id.unique || creationTime(prev.info) == creationTime(info)) {
		return prev.id, nil
	}
	volume, ok := f.volume(filepath.Dir(path))
	if ok && !volume.identifies {
		return fileIdentity{}, nil
	}
	h, err := openForInfo(path, syscall.FILE_FLAG_OPEN_REPARSE_POINT)
	if err != nil {
		if os.IsNotExist(err) {
			return fileIdentity{}, err
		}
		return fileIdentity{}, nil
	}
	file := os.NewFile(uintptr(h), path)
	defer func() { _ = file.Close() }()
	if !ok {
		if volume = volumeOf(h); !volume.identifies {
			return fileIdentity{}, nil
		}
	}
	var d syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &d); err != nil {
		return fileIdentity{}, nil
	}
	// Only the identity of the listed file belongs to its size and time. Where the listing has no
	// file numbers, os.SameFile opens the file when it is first asked about it. That has to happen
	// now, not in the next scan, when it may be another file.
	if opened, err := file.Stat(); err != nil || d.VolumeSerialNumber == volume.serial && !os.SameFile(info, opened) {
		return fileIdentity{}, fs.ErrNotExist
	}
	return identityOf(d, volume), nil
}

// identityOf leaves out what does not tell files apart on volume.
func identityOf(d syscall.ByHandleFileInformation, volume watchVolume) fileIdentity {
	id := fileIdentity{
		volume: uint64(d.VolumeSerialNumber),
		file:   uint64(d.FileIndexHigh)<<32 | uint64(d.FileIndexLow),
		unique: volume.unique,
	}
	// A file that gets a name freed in the last 15 seconds also gets the creation time of the file
	// that had it, so the time is part of the identity only where the number is not enough. Zero
	// means that a server does not know it.
	if !id.unique && d.CreationTime != (syscall.Filetime{}) {
		id.born, id.bornMoves = d.CreationTime.Nanoseconds(), true
	}
	return id
}

// volume looks at the volume of a folder once. It is false if the folder cannot be opened.
func (f *fileIdentifier) volume(folder string) (watchVolume, bool) {
	if v, ok := f.volumes[folder]; ok {
		return v, true
	}
	h, err := openForInfo(folder, 0)
	if err != nil {
		return watchVolume{}, false
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	v := volumeOf(h)
	if f.volumes == nil {
		f.volumes = make(map[string]watchVolume)
	}
	f.volumes[folder] = v
	return v, true
}

// openForInfo asks for no access and shares everything, so nobody is kept from using, renaming or
// deleting the file.
func openForInfo(path string, flags uint32) (syscall.Handle, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return syscall.CreateFile(name, 0,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil,
		syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|flags, 0)
}

func volumeOf(h syscall.Handle) (v watchVolume) {
	const fileSupportsObjectIDs = 0x00010000
	var flags uint32
	var system [syscall.MAX_PATH + 1]uint16
	ok, _, _ := procGetVolumeInformationByHandle.Call(uintptr(h), 0, 0, uintptr(unsafe.Pointer(&v.serial)), 0,
		uintptr(unsafe.Pointer(&flags)), uintptr(unsafe.Pointer(&system[0])), uintptr(len(system)))
	if ok == 0 || flags&fileSupportsObjectIDs == 0 {
		return v
	}
	v.identifies = true
	if syscall.UTF16ToString(system[:]) == "NTFS" {
		v.unique = isLocal(h)
	}
	return v
}

// isLocal reports whether h is surely not on a network drive.
func isLocal(h syscall.Handle) bool {
	path := make([]uint16, 1024)
	for range 2 {
		n, _, _ := procGetFinalPathNameByHandle.Call(uintptr(h), uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)), 0)
		if n == 0 {
			return false
		}
		if int(n) < len(path) {
			return !strings.HasPrefix(syscall.UTF16ToString(path), `\\?\UNC\`)
		}
		path = make([]uint16, n+1)
	}
	return false
}

func creationTime(info os.FileInfo) syscall.Filetime {
	if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.CreationTime
	}
	return syscall.Filetime{}
}

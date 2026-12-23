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

// fileIdentifier reads the identities for one scan.
type fileIdentifier struct {
	// To open a file costs much more than to list it, above all on a server. All files of a folder
	// are on its volume, so one look at the folder tells whether they have an identity.
	identifies map[string]bool
}

// identify reads the identity of the file at path. The error is fs.ErrNotExist if the file that
// info describes is not there anymore.
//
// On a volume with identities the listing that info comes from has the file number, so if it is
// that of prev, the file is not opened.
func (f *fileIdentifier) identify(path string, info os.FileInfo, prev fsSnapshotEntry) (fileIdentity, error) {
	if ok, err := f.folderIdentifies(filepath.Dir(path)); !ok {
		return fileIdentity{}, err
	}
	if prev.id.known() && os.SameFile(prev.info, info) {
		return prev.id, nil
	}
	h, err := openForInfo(path, syscall.FILE_FLAG_OPEN_REPARSE_POINT)
	if err != nil {
		return fileIdentity{}, onlyNotExist(err)
	}
	file := os.NewFile(uintptr(h), path)
	defer func() { _ = file.Close() }()
	var d syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &d); err != nil {
		return fileIdentity{}, nil
	}
	// Only the identity of the listed file belongs to its size and time.
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		return fileIdentity{}, fs.ErrNotExist
	}
	// A file that gets a name freed in the last 15 seconds also gets the creation time of the file
	// that had it, so the time says nothing about the file. The number is enough: NTFS counts in it
	// how often it was given out.
	return fileIdentity{
		volume: uint64(d.VolumeSerialNumber),
		file:   uint64(d.FileIndexHigh)<<32 | uint64(d.FileIndexLow),
		unique: true,
	}, nil
}

// folderIdentifies looks at the volume of a folder once.
func (f *fileIdentifier) folderIdentifies(folder string) (bool, error) {
	if ok, seen := f.identifies[folder]; seen {
		return ok, nil
	}
	h, err := openForInfo(folder, 0)
	if err != nil {
		return false, onlyNotExist(err)
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	if f.identifies == nil {
		f.identifies = make(map[string]bool)
	}
	f.identifies[folder] = isLocalNTFS(h)
	return f.identifies[folder], nil
}

// onlyNotExist drops every other error: the identity is then unknown.
func onlyNotExist(err error) error {
	if os.IsNotExist(err) {
		return err
	}
	return nil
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

// isLocalNTFS reports whether h is surely on an NTFS volume of this computer. FAT, exFAT and ReFS
// have no file numbers that survive a rename and are never given out again, and a server can call
// anything NTFS.
func isLocalNTFS(h syscall.Handle) bool {
	var system [syscall.MAX_PATH + 1]uint16
	ok, _, _ := procGetVolumeInformationByHandle.Call(uintptr(h), 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&system[0])), uintptr(len(system)))
	if ok == 0 || syscall.UTF16ToString(system[:]) != "NTFS" {
		return false
	}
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

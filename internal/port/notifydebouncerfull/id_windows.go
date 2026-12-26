package notifydebouncerfull

import (
	"os"
	"syscall"
	"unsafe"
)

var procGetFileInformationByHandleEx = syscall.NewLazyDLL("kernel32.dll").NewProc("GetFileInformationByHandleEx")

// fileID opens the file without any right, so nobody is in the way.
func fileID(path string, _ os.FileInfo) any {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	h, err := syscall.CreateFile(name, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	const fileIDInfo = 18
	var high struct { // FILE_ID_INFO
		volume uint64
		id     [16]byte
	}
	if ok, _, _ := procGetFileInformationByHandleEx.Call(uintptr(h), fileIDInfo, uintptr(unsafe.Pointer(&high)), unsafe.Sizeof(high)); ok != 0 {
		return high
	}
	var low syscall.ByHandleFileInformation
	if syscall.GetFileInformationByHandle(h, &low) != nil {
		return nil
	}
	return [2]uint64{uint64(low.VolumeSerialNumber), uint64(low.FileIndexHigh)<<32 | uint64(low.FileIndexLow)}
}

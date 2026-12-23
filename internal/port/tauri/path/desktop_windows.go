//go:build windows

package path

import "github.com/choism4/gouri/internal/port/sys/win32"

func platformKnownFolder(folderID [16]byte) (string, bool) {
	g := win32.GUID{
		Data1: uint32(folderID[0]) | uint32(folderID[1])<<8 | uint32(folderID[2])<<16 | uint32(folderID[3])<<24,
		Data2: uint16(folderID[4]) | uint16(folderID[5])<<8,
		Data3: uint16(folderID[6]) | uint16(folderID[7])<<8,
	}
	copy(g.Data4[:], folderID[8:16])
	return win32.SHGetKnownFolderPath(g)
}

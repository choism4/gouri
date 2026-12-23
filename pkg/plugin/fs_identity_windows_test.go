package plugin

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"
)

// onLocalNTFS asks in another way than the watcher: by drive letter.
func onLocalNTFS(t *testing.T, dir string) bool {
	root, err := syscall.UTF16PtrFromString(filepath.VolumeName(dir) + `\`)
	if err != nil {
		t.Fatal(err)
	}
	const driveFixed = 3
	if kind, _, _ := kernel32.NewProc("GetDriveTypeW").Call(uintptr(unsafe.Pointer(root))); kind != driveFixed {
		return false
	}
	var system [syscall.MAX_PATH + 1]uint16
	ok, _, err := kernel32.NewProc("GetVolumeInformationW").Call(uintptr(unsafe.Pointer(root)), 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&system[0])), uintptr(len(system)))
	if ok == 0 {
		t.Fatal(err)
	}
	return syscall.UTF16ToString(system[:]) == "NTFS"
}

func TestFileIdentityDependsOnTheVolume(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	var f fileIdentifier
	here, ok := f.volume(dir)
	if !onLocalNTFS(t, dir) {
		t.Skipf("the folder for temporary files is not on a local NTFS volume: %+v", here)
	}
	if !ok || !here.identifies || !here.unique {
		t.Fatalf("local NTFS volume: %+v, want unique numbers", here)
	}
	identify := func(change func(*watchVolume)) fileIdentity {
		t.Helper()
		v := here
		change(&v)
		id, err := (&fileIdentifier{volumes: map[string]watchVolume{dir: v}}).identify(path, info, fsSnapshotEntry{})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	local := identify(func(*watchVolume) {})
	if !local.known() || !local.unique || local.born != 0 {
		t.Errorf("local NTFS: %+v, want the number alone", local)
	}
	remote := identify(func(v *watchVolume) { v.unique = false })
	if !remote.known() || remote.unique || remote.born == 0 || !remote.bornMoves || remote.file != local.file {
		t.Errorf("elsewhere: %+v, want number and creation time", remote)
	}
	// The file could be opened, so an empty identity shows that nobody tried.
	if id := identify(func(v *watchVolume) { v.identifies = false }); id != (fileIdentity{}) {
		t.Errorf("volume without identities: %+v, want nothing", id)
	}

	// A server that does not know the creation time sends zero. The number alone is then not enough.
	if id := identityOf(syscall.ByHandleFileInformation{FileIndexLow: 1}, watchVolume{identifies: true}); id.known() {
		t.Errorf("number without a creation time: %+v is known", id)
	}

	// The same folder through the network. Not every computer has this share.
	if len(dir) > 2 && dir[1] == ':' {
		if share, ok := f.volume(`\\localhost\` + dir[:1] + "$" + dir[2:]); !ok {
			t.Log("no administrative share")
		} else if share.unique {
			t.Errorf("network share: %+v, want no unique numbers", share)
		}
	}

	// A known identity is used again if number and time are equal, and an NTFS number alone is enough.
	prev := fsSnapshotEntry{id: fileIdentity{volume: 1, file: 2, born: 3}, info: info}
	if id, _ := f.identify(path, info, prev); id != prev.id {
		t.Errorf("nothing changed: %+v, want %+v", id, prev.id)
	}
}

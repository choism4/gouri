package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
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
	id, err := new(fileIdentifier).identify(path, info, fsSnapshotEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if want := onLocalNTFS(t, dir); id.known() != want || !want && id != (fileIdentity{}) {
		t.Errorf("identity %+v, known: want %v", id, want)
	}
	// The file could be opened, so an empty identity shows that nobody tried.
	without := fileIdentifier{identifies: map[string]bool{dir: false}}
	if id, err := without.identify(path, info, fsSnapshotEntry{}); id != (fileIdentity{}) || err != nil {
		t.Errorf("volume without identities: %+v, %v, want nothing", id, err)
	}
}

// serverOpens is how many files the file server of this computer has opened since it started, and
// false if this computer does not count them.
func serverOpens(t *testing.T) (uint64, bool) {
	t.Helper()
	pdh := syscall.NewLazyDLL("pdh.dll")
	call := func(name string, args ...uintptr) bool {
		status, _, _ := pdh.NewProc(name).Call(args...)
		if status != 0 {
			t.Logf("%s: error %#x", name, status)
		}
		return status == 0
	}
	var query, counter uintptr
	if !call("PdhOpenQueryW", 0, 0, uintptr(unsafe.Pointer(&query))) {
		return 0, false
	}
	defer call("PdhCloseQuery", query)
	path, _ := syscall.UTF16PtrFromString(`\Server\Files Opened Total`)
	var raw struct { // PDH_RAW_COUNTER
		status        uint32
		time          syscall.Filetime
		first, second int64
		multi         uint32
	}
	if !call("PdhAddEnglishCounterW", query, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&counter))) ||
		!call("PdhCollectQueryData", query) ||
		!call("PdhGetRawCounterValue", counter, 0, uintptr(unsafe.Pointer(&raw))) {
		return 0, false
	}
	return uint64(raw.first), raw.status <= 1 // valid data or new data
}

// Every opened file is at least one question to the server and its answer.
func TestFSWatchOpensNoFilesOnAShare(t *testing.T) {
	dir := t.TempDir()
	if len(dir) < 3 || dir[1] != ':' {
		t.Skip("the folder for temporary files has no drive letter")
	}
	share := `\\localhost\` + dir[:1] + "$" + dir[2:]
	if _, err := os.Stat(share); err != nil {
		t.Skipf("no administrative share: %v", err)
	}
	const files = 200
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	put := func(name, text string, at time.Time) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	for i := range files {
		put(fmt.Sprintf("file-%03d", i), "1", at.Add(time.Duration(i)*time.Second))
	}
	p := NewFSPlugin()
	defer p.Close()
	if _, ok := serverOpens(t); !ok {
		t.Skip("this computer does not count the opened files")
	}
	opens := func() uint64 {
		n, _ := serverOpens(t)
		return n
	}
	for _, recursive := range []bool{true, false} {
		before := opens()
		snap := p.takeWatchSnapshot([]string{share}, recursive, nil)
		snap = p.takeWatchSnapshot([]string{share}, recursive, snap)
		opened := opens() - before
		t.Logf("recursive=%v: two scans of %d files made the server open %d", recursive, files, opened)
		if len(snap) != files || opened >= files/2 {
			t.Errorf("recursive=%v: %d files, %d opened", recursive, len(snap), opened)
		}
	}
	before := opens()
	for i := range files {
		f, err := os.Open(filepath.Join(share, fmt.Sprintf("file-%03d", i)))
		if err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	if opened := opens() - before; opened < files {
		t.Errorf("the server counted %d of %d opened files, so its count proves nothing", opened, files)
	}

	// Without identities, size and time decide.
	snap := p.takeWatchSnapshot([]string{share}, false, nil)
	rename := func(from, to string) {
		t.Helper()
		if err := os.Rename(filepath.Join(dir, from), filepath.Join(dir, to)); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"renamed", func() { rename("file-000", "b") }, []string{"modify name [file-000 b]"}},
		{"renamed to a freed name", func() { rename("file-001", "file-000") }, []string{"modify name [file-001 file-000]"}},
		{"renamed and changed", func() {
			rename("file-002", "c")
			put("c", "22", at)
		}, []string{"create file [c]", "remove file [file-002]"}},
		{"replaced by a file of equal size and time", func() {
			put("d", "3", at.Add(3*time.Second))
			rename("d", "file-003")
		}, nil},
		{"replaced by another file", func() {
			put("d", "4", at)
			rename("d", "file-004")
		}, []string{"modify data [file-004]"}},
	} {
		step.do()
		next := p.takeWatchSnapshot([]string{share}, false, snap)
		if got := describeEvents(diffWatchSnapshots(snap, next)); !reflect.DeepEqual(got, step.want) {
			t.Errorf("%s: events = %q, want %q", step.name, got, step.want)
		}
		snap = next
	}
}

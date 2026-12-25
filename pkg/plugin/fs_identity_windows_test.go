package plugin

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// onLocalNTFS asks in another way than the watcher: by the folder where the volume is mounted, which
// is not always the root of a drive.
func onLocalNTFS(t *testing.T, dir string) bool {
	path, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	mounted := make([]uint16, 1024)
	root := &mounted[0]
	if ok, _, err := kernel32.NewProc("GetVolumePathNameW").Call(uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(root)), uintptr(len(mounted))); ok == 0 {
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
	without := fileIdentifier{volumes: map[string]volumeAnswer{dir: hasNoIdentities}}
	if id, err := without.identify(path, info, fsSnapshotEntry{}); id != (fileIdentity{}) || err != nil {
		t.Errorf("volume without identities: %+v, %v, want nothing", id, err)
	}
}

// The system does not answer in one of two scans, and a file is renamed in between.
func TestFSWatchSeesRenameWhenAVolumeDoesNotAnswer(t *testing.T) {
	real := askVolume
	t.Cleanup(func() { askVolume = real })
	for _, c := range []struct {
		name          string
		before, after int // how many answers are missing in each scan
	}{
		{"known to unknown", 0, 2},
		{"unknown to known", 2, 0},
		{"unknown twice", 2, 2},
		{"answers when asked again", 1, 1},
	} {
		for _, recursive := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/recursive=%v", c.name, recursive), func(t *testing.T) {
				dir := t.TempDir()
				p := NewFSPlugin(WithFSAllowedDirs(dir))
				defer p.Close()
				root := resolveWatchDir(t, p, dir)
				a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
				if err := os.WriteFile(a, []byte("1"), 0o600); err != nil {
					t.Fatal(err)
				}
				scan := func(missing int, prev map[string]fsSnapshotEntry) map[string]fsSnapshotEntry {
					t.Helper()
					askVolume = func(h syscall.Handle) volumeAnswer {
						if missing > 0 {
							missing--
							return noAnswer
						}
						return real(h)
					}
					snap := p.takeWatchSnapshot([]string{root}, recursive, prev)
					if missing != 0 {
						t.Errorf("%d answers were not asked for", missing)
					}
					return snap
				}
				before := scan(c.before, nil)
				if err := os.Rename(a, b); err != nil {
					t.Fatal(err)
				}
				after := scan(c.after, before)
				if got, want := after[b].id.known(), c.after < 2 && onLocalNTFS(t, dir); got != want {
					t.Errorf("identity after the rename known: %v, want %v", got, want)
				}
				if got, want := describeEvents(diffWatchSnapshots(before, after)), []string{"modify name [a b]"}; !reflect.DeepEqual(got, want) {
					t.Errorf("events = %q, want %q", got, want)
				}
			})
		}
	}
}

// serverOpens is how many files the file server of this computer has opened since it started, and
// false if this computer does not count them.
func serverOpens(t *testing.T) (uint64, bool) {
	t.Helper()
	var query, counter uintptr
	if !pdhCall(t, "PdhOpenQueryW", 0, 0, uintptr(unsafe.Pointer(&query))) {
		return 0, false
	}
	defer pdhCall(t, "PdhCloseQuery", query)
	path, _ := syscall.UTF16PtrFromString(`\Server\Files Opened Total`)
	var raw struct { // PDH_RAW_COUNTER
		status        uint32
		time          syscall.Filetime
		first, second int64
		multi         uint32
	}
	if !pdhCall(t, "PdhAddEnglishCounterW", query, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&counter))) ||
		!pdhCall(t, "PdhCollectQueryData", query) ||
		!pdhCall(t, "PdhGetRawCounterValue", counter, 0, uintptr(unsafe.Pointer(&raw))) {
		return 0, false
	}
	return uint64(raw.first), raw.status <= 1 // valid data or new data
}

// pdhCall gets addresses of variables, which must not move with the stack meanwhile.
//
//go:uintptrescapes
func pdhCall(t *testing.T, name string, args ...uintptr) bool {
	t.Helper()
	status, _, _ := syscall.NewLazyDLL("pdh.dll").NewProc(name).Call(args...)
	if status != 0 {
		t.Logf("%s: error %#x", name, status)
	}
	return status == 0
}

// Every opened file is at least one question to the server and its answer.
func TestFSWatchOpensNoFilesOnAShare(t *testing.T) {
	t.Run("share", func(t *testing.T) { testFSWatchOnAShare(t, func(share string) string { return share }) })
	t.Run("drive letter", func(t *testing.T) {
		if os.Getenv("GITHUB_ACTIONS") == "" {
			t.Skip("connects a drive letter, so it runs on a disposable computer only")
		}
		testFSWatchOnAShare(t, func(share string) string {
			for letter := 'Z'; letter > 'D'; letter-- {
				drive := string(letter) + ":"
				if _, err := os.Stat(drive + `\`); err == nil {
					continue
				}
				if out, err := exec.Command("net", "use", drive, share, "/persistent:no").CombinedOutput(); err != nil {
					t.Fatalf("net use: %v\n%s", err, out)
				}
				t.Cleanup(func() { _ = exec.Command("net", "use", drive, "/delete", "/y").Run() })
				return drive + `\`
			}
			t.Fatal("no free drive letter")
			return ""
		})
	})
}

func testFSWatchOnAShare(t *testing.T, connect func(share string) string) {
	dir := t.TempDir()
	if len(dir) < 3 || dir[1] != ':' {
		t.Skip("the folder for temporary files has no drive letter")
	}
	share := `\\localhost\` + dir[:1] + "$" + dir[2:]
	if _, err := os.Stat(share); err != nil {
		t.Skipf("no administrative share: %v", err)
	}
	share = connect(share)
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
	resolvedShare := resolveWatchDir(t, p, share)
	if _, ok := serverOpens(t); !ok {
		t.Skip("this computer does not count the opened files")
	}
	// The count is for the whole computer, and Windows sometimes takes something off it. A count that
	// went back says nothing about what happened meanwhile.
	opensOf := func(do func()) uint64 {
		t.Helper()
		for range 5 {
			before, ok := serverOpens(t)
			do()
			after, still := serverOpens(t)
			if !ok || !still {
				t.Fatal("the server no longer says how many files it opened")
			}
			if after >= before {
				return after - before
			}
			t.Logf("the count of the server went back from %d to %d", before, after)
		}
		t.Fatal("the count of the server went back each time")
		return 0
	}
	for _, recursive := range []bool{true, false} {
		var snap map[string]fsSnapshotEntry
		opened := opensOf(func() {
			snap = p.takeWatchSnapshot([]string{resolvedShare}, recursive, nil)
			snap = p.takeWatchSnapshot([]string{resolvedShare}, recursive, snap)
		})
		t.Logf("recursive=%v: two scans of %d files made the server open %d", recursive, files, opened)
		if len(snap) != files || opened >= files/2 {
			t.Errorf("recursive=%v: %d files, %d opened", recursive, len(snap), opened)
		}
	}
	opened := opensOf(func() {
		for i := range files {
			f, err := os.Open(filepath.Join(share, fmt.Sprintf("file-%03d", i)))
			if err != nil {
				t.Fatal(err)
			}
			_ = f.Close()
		}
	})
	if opened < files {
		t.Errorf("the server counted %d of %d opened files, so its count proves nothing", opened, files)
	}

	// Without identities, size and time decide.
	snap := p.takeWatchSnapshot([]string{resolvedShare}, false, nil)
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
		next := p.takeWatchSnapshot([]string{resolvedShare}, false, snap)
		if got := describeEvents(diffWatchSnapshots(snap, next)); !reflect.DeepEqual(got, step.want) {
			t.Errorf("%s: events = %q, want %q", step.name, got, step.want)
		}
		snap = next
	}
}

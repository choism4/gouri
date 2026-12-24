//go:build darwin || linux

package scopedfile

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSearchOnlyParent(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "inbox")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0311); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	file := filepath.Join(dir, "note")
	if err := WriteAtomic(file, []byte("value"), 0600); err != nil {
		t.Fatal(err)
	}
	if info, err := Lstat(file); err != nil || info.Size() != 5 {
		t.Fatalf("metadata: %v %v", info, err)
	}
	child := filepath.Join(dir, "sub")
	if err := Mkdir(child, 0700, false); err != nil {
		t.Fatal(err)
	}
	renamed := filepath.Join(dir, "other")
	if err := Rename(file, renamed); err != nil {
		t.Fatal(err)
	}
	if err := Rename(renamed, filepath.Join(child, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := Remove(child, true); err != nil {
		t.Fatal(err)
	}
	if err := Rename(renamed, filepath.Join(root, "out")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
}

func TestSearchMetadata(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "search")
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(os.Mkdir(dir, 0700))
	join := func(name string) string { return filepath.Join(dir, name) }
	must(os.WriteFile(join("file"), []byte("text"), 0))
	must(os.Mkdir(join("empty"), 0))
	must(os.Symlink("file", join("link")))
	must(syscall.Mkfifo(join("pipe"), 0600))
	// Unix socket names have a small fixed limit. Use a relative name.
	t.Chdir(dir)
	socket, err := net.Listen("unix", "socket")
	must(err)
	defer socket.Close()
	must(os.Chmod(dir, 0311))
	defer os.Chmod(dir, 0700)
	for _, name := range []string{"file", "empty", "link", "socket", "pipe"} {
		t.Run(name, func(t *testing.T) {
			expected, err := os.Lstat(join(name))
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			var info os.FileInfo
			go func() { info, err = Lstat(join(name)); close(done) }()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				if name == "pipe" {
					if f, e := os.OpenFile(join(name), os.O_RDWR|syscall.O_NONBLOCK, 0); e == nil {
						defer f.Close()
					}
				}
				t.Fatal("metadata lookup blocked")
			}
			if err != nil || info.Name() != name || info.Mode() != expected.Mode() || info.Size() != expected.Size() || !info.ModTime().Equal(expected.ModTime()) || info.IsDir() != expected.IsDir() || info.Sys() == nil {
				t.Fatalf("metadata %v %v, want %v", info, err, expected)
			}
		})
	}
	must(Remove(join("empty"), true))
}

func TestSearchDescriptorOperations(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	f, err := Open(root, searchFlag, 0)
	must(err)
	if got, e := searchParent(f, os.ErrInvalid); got != nil || !errors.Is(e, os.ErrInvalid) {
		f.Close()
		t.Fatal("unexpected fallback", got, e)
	}
	dir := filepath.Join(root, "parent")
	must(os.Mkdir(dir, 0700))
	f, err = Open(dir, searchFlag, 0)
	must(err)
	defer f.Close()
	d := &searchDir{f}
	held := filepath.Join(root, "held")
	must(os.Rename(dir, held))
	must(os.Mkdir(dir, 0700))
	file, err := d.OpenFile("file", os.O_CREATE|os.O_WRONLY, 0600)
	must(err)
	must(file.Close())
	must(d.Mkdir("tree", 0700))
	for name, mode := range map[string]os.FileMode{"file": 0600, "tree": 0700} {
		info, e := os.Lstat(filepath.Join(held, name))
		must(e)
		if info.Mode().Perm() != mode {
			t.Errorf("%s mode %o, want %o", name, info.Mode().Perm(), mode)
		}
		got, e := d.Lstat(name)
		must(e)
		if got.Mode() != info.Mode() {
			t.Fatal(got.Mode())
		}
	}
	dest, err := Open(dir, searchFlag, 0)
	must(err)
	defer dest.Close()
	must(renameBetween(f, "file", dest, "moved"))
	_, err = os.Stat(filepath.Join(dir, "moved"))
	must(err)
	must(os.Symlink(dir, filepath.Join(held, "link")))
	info, err := d.Lstat("link")
	must(err)
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected link")
	}
	if child, e := d.openChild("link"); e == nil {
		child.Close()
		t.Fatal("opened link as directory")
	}
	must(d.RemoveAll("link"))
	must(d.RemoveAll("link"))
	_, err = os.Stat(filepath.Join(dir, "moved"))
	must(err)
	must(os.Remove(filepath.Join(dir, "moved")))
	must(os.Remove(dir))
	must(os.Rename(held, dir))
	must(os.Symlink(root, filepath.Join(dir, "tree", "link")))
	must(d.RemoveAll("tree"))
	if _, err := os.Stat(filepath.Join(dir, "tree")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("empty tree remains", err)
	}
	if os.Geteuid() != 0 {
		must(os.WriteFile(filepath.Join(dir, "keep"), nil, 0600))
		must(os.Chmod(dir, 0500))
		defer os.Chmod(dir, 0700)
		if err := d.Remove("keep"); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("file removal error %v", err)
		}
	}
}

// Each parent fits in one pathname, but the final entry does not. This
// distinguishes descriptor-relative operations from a second full lookup
// without depending on timing or on the scheduler.
func TestOperationsUseHeldParent(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := root
	limit := 4096
	if runtime.GOOS == "darwin" {
		limit = 1024
	}
	for len(dir)+201 < limit {
		dir = filepath.Join(dir, strings.Repeat("d", 200))
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := strings.Repeat("x", 210)
	child := filepath.Join(dir, name)
	if _, e := os.Lstat(child); !errors.Is(e, syscall.ENAMETOOLONG) {
		t.Skipf("full lookup is available: %v", e)
	}
	if err := Mkdir(child, 0700, false); err != nil {
		t.Fatal(err)
	}
	if i, e := Lstat(child); e != nil || !i.IsDir() {
		t.Fatalf("stat %v %v", i, e)
	}
	short := filepath.Join(root, "moved")
	if err := Rename(child, short); err != nil {
		t.Fatal(err)
	}
	if err := Rename(short, child); err != nil {
		t.Fatal(err)
	}
	if err := Remove(child, false); err != nil {
		t.Fatal(err)
	}
}

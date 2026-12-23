//go:build darwin || linux

package scopedfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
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

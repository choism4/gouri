package scopedfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirectoryOperations(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "one", "two")
	if err := Mkdir(src, 0700, true); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(src, "note")
	for _, s := range []string{"draft", "done"} {
		if err := WriteAtomic(file, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dst := filepath.Join(root, "final")
	if err := Rename(file, dst); err != nil {
		t.Fatal(err)
	}
	if err := Remove(filepath.Join(root, "one"), true); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadFile(dst); err != nil || string(got) != "done" {
		t.Fatalf("got %q, %v", got, err)
	}
	if err := Remove(dst, false); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRequiresResolvedName(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "documents")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "note")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(root, "folder")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(root, "shortcut")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(root, "shortcut"), filepath.Join(root, "folder", "note")} {
		if f, err := Open(path, os.O_RDONLY, 0); err == nil {
			f.Close()
			t.Errorf("accepted unresolved name %q", path)
		}
	}
}

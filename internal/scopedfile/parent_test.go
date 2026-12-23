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

func TestDirectoryOperationsRequireResolvedParents(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, alias := filepath.Join(root, "dir"), filepath.Join(root, "alias")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(dir, "note")
	if err := os.WriteFile(original, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	path, other := filepath.Join(alias, "note"), filepath.Join(alias, "other")
	for _, tc := range []struct {
		name string
		run  func() error
	}{
		{"metadata", func() error { _, err := Lstat(path); return err }},
		{"readDir", func() error { _, err := ReadDir(alias); return err }},
		{"mkdir", func() error { return Mkdir(other, 0700, false) }},
		{"atomic", func() error { return WriteAtomic(path, nil, 0600) }},
		{"rename", func() error { return Rename(path, other) }},
		{"moveFrom", func() error { return Rename(path, filepath.Join(root, "moved")) }},
		{"moveTo", func() error { return Rename(original, other) }},
		{"remove", func() error { return Remove(path, false) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); err == nil {
				t.Fatal("expected unresolved parent to be refused")
			}
		})
	}
	if b, err := os.ReadFile(original); err != nil || string(b) != "ok" {
		t.Fatalf("original changed: %q %v", b, err)
	}
}

func TestParentIdentityAndCleanup(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(root, "other")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if r, err := checkedRoot(other, f); err == nil {
		r.Close()
		t.Fatal("expected directory mismatch")
	}
	if err := WriteAtomic(other, []byte("text"), 0600); err == nil {
		t.Fatal("replaced a directory")
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 || entries[0].Name() != "other" {
		t.Fatalf("cleanup: %v %v", entries, err)
	}
	if err := Remove(filepath.Join(root, "missing", "file"), true); err != nil {
		t.Fatal(err)
	}
}

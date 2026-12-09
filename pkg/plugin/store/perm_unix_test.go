//go:build !windows

package store

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A new store file gets what os.WriteFile(path, data, 0o644) would give it,
// 0644 masked by the process umask; an existing file keeps its exact mode.
func TestSaveFileModeHonoursUmask(t *testing.T) {
	old := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(old) })
	dir := t.TempDir()
	p := New(WithAppDataDir(dir))
	s, err := p.Builder("new.json").DisableAutoSave().Build()
	if err != nil {
		t.Fatal(err)
	}
	s.Set("k", 1)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "new.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("new store under umask 077 = %v, %v; want 0600", fi.Mode().Perm(), err)
	}

	existing := filepath.Join(dir, "existing.json")
	if err := os.WriteFile(existing, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(existing, 0o664); err != nil {
		t.Fatal(err)
	}
	s, err = p.Builder("existing.json").DisableAutoSave().Build()
	if err != nil {
		t.Fatal(err)
	}
	s.Set("k", 2)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(existing); fi.Mode().Perm() != 0o664 {
		t.Fatalf("existing store mode = %v, want 0664 kept", fi.Mode().Perm())
	}
}

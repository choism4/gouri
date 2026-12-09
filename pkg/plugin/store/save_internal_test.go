package store

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// A debounced auto-save that is already writing must finish before Save
// writes, and Save must not return while it is still writing: two
// concurrent truncate-and-write calls on one file can leave a mix of both.
func TestSaveWaitsForInFlightAutoSave(t *testing.T) {
	var active, maxActive atomic.Int32
	first := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	orig := writeFile
	writeFile = func(name string, data []byte, perm os.FileMode) error {
		n := active.Add(1)
		defer active.Add(-1)
		for {
			m := maxActive.Load()
			if n <= m || maxActive.CompareAndSwap(m, n) {
				break
			}
		}
		if calls.Add(1) == 1 {
			close(first)
			<-release
		}
		return orig(name, data, perm)
	}
	t.Cleanup(func() { writeFile = orig })

	s, err := New(WithAppDataDir(t.TempDir())).Builder("s.json").AutoSave(time.Millisecond).Build()
	if err != nil {
		t.Fatal(err)
	}
	s.Set("k", 1)
	<-first // the auto-save is inside writeFile

	saved := make(chan error, 1)
	go func() { saved <- s.Save() }()
	select {
	case err := <-saved:
		t.Fatalf("Save returned (%v) while an auto-save was still writing", err)
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if m := maxActive.Load(); m != 1 {
		t.Fatalf("%d writes of one store ran at once", m)
	}
}

// After SaveAll returns nothing writes the store again: a pending debounce
// is flushed, not left to fire later (it used to recreate the file and its
// directory after the app data dir was removed).
func TestSaveAllLeavesNoPendingWrite(t *testing.T) {
	dir := t.TempDir()
	p := New(WithAppDataDir(dir))
	s, err := p.Builder("sub/s.json").AutoSave(50 * time.Millisecond).Build()
	if err != nil {
		t.Fatal(err)
	}
	s.Set("k", 1)
	if err := p.SaveAll(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "sub")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "sub")); !os.IsNotExist(err) {
		t.Fatalf("a write after SaveAll recreated the store: %v", err)
	}
}

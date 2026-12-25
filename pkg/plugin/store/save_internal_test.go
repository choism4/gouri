package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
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

// createNew replaces the store at a path. Like upstream (resources.take
// drops the old Store, whose Drop applies the pending auto-save), the old
// store's pending debounce is flushed then and there, and its timer can no
// longer fire and rewrite the file later.
func TestCreateNewFlushesAndCancelsOldStore(t *testing.T) {
	dir := t.TempDir()
	p := New(WithAppDataDir(dir))
	old, err := p.Builder("s.json").AutoSave(50 * time.Millisecond).Build()
	if err != nil {
		t.Fatal(err)
	}
	old.Set("old", 1)
	fresh, err := p.Builder("s.json").AutoSave(50 * time.Millisecond).CreateNew().Build()
	if err != nil {
		t.Fatal(err)
	}
	if fresh == old || p.Store("s.json") != fresh {
		t.Fatal("createNew did not replace the store")
	}
	data, err := os.ReadFile(filepath.Join(dir, "s.json"))
	if err != nil || !strings.Contains(string(data), `"old"`) {
		t.Fatalf("the old store's pending save was not flushed by createNew: %q, %v", data, err)
	}
	if err := os.Remove(filepath.Join(dir, "s.json")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "s.json")); !os.IsNotExist(err) {
		t.Fatalf("an orphaned auto-save of the replaced store rewrote the file: %v", err)
	}
}

// A save replaces the file in one step: a reader sees the old or the new
// contents, never an empty or half-written file, and a failed write leaves
// the previous file and no temp file behind.
func TestSaveIsAtomic(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a reader holding the file open blocks the rename on Windows; covered by the failure case below")
	}
	dir := t.TempDir()
	s, err := New(WithAppDataDir(dir)).Builder("big.json").DisableAutoSave().Build()
	if err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", 256<<10)
	path := filepath.Join(dir, "big.json")
	s.Set("v", big+"0")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	torn := make(chan string, 1)
	go func() {
		for {
			select {
			case <-stop:
				close(torn)
				return
			default:
			}
			data, err := os.ReadFile(path)
			if err != nil || !json.Valid(data) {
				torn <- fmt.Sprintf("%d bytes, %v", len(data), err)
				close(torn)
				return
			}
		}
	}()
	for i := 1; i < 20; i++ {
		s.Set("v", big+strconv.Itoa(i))
		if err := s.Save(); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	if msg, ok := <-torn; ok {
		t.Fatalf("a reader saw a torn store file: %s", msg)
	}
}

func TestFailedSaveKeepsPreviousFile(t *testing.T) {
	dir := t.TempDir()
	s, err := New(WithAppDataDir(dir)).Builder("s.json").DisableAutoSave().Build()
	if err != nil {
		t.Fatal(err)
	}
	s.Set("k", "first")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	orig := syncFile
	syncFile = func(*os.File) error { return errors.New("disk full") }
	t.Cleanup(func() { syncFile = orig })
	s.Set("k", "second")
	if err := s.Save(); err == nil {
		t.Fatal("Save succeeded although the write failed")
	}
	data, _ := os.ReadFile(filepath.Join(dir, "s.json"))
	if !strings.Contains(string(data), "first") {
		t.Fatalf("a failed save damaged the previous file: %q", data)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

// Like upstream fs::write, saving over a read-only store file fails and
// leaves it alone instead of replacing it.
func TestSaveRefusesReadOnlyFile(t *testing.T) {
	if runtime.GOOS != "windows" && os.Geteuid() == 0 {
		t.Skip("root writes read-only files")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "ro.json")
	if err := os.WriteFile(path, []byte(`{"k":"keep"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	s, err := New(WithAppDataDir(dir)).Builder("ro.json").DisableAutoSave().Build()
	if err != nil {
		t.Fatal(err)
	}
	s.Set("k", "new")
	if err := s.Save(); err == nil || !os.IsPermission(err) {
		t.Fatalf("Save over a read-only file = %v, want a permission error", err)
	}
	if got, _ := os.ReadFile(path); string(got) != `{"k":"keep"}` {
		t.Fatalf("read-only store replaced: %q", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestCreateNewWaitsForClaimedAutoSave(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	p := New(WithAppDataDir(t.TempDir()))
	old, err := p.Builder("s.json").AutoSave(time.Millisecond).Serialize(func(m map[string]any) ([]byte, error) {
		close(entered)
		<-release
		return DefaultSerialize(m)
	}).Build()
	if err != nil {
		t.Fatal(err)
	}
	old.Set("old", true)
	<-entered
	done := make(chan error, 1)
	go func() {
		_, err := p.Builder("s.json").CreateNew().Build()
		done <- err
	}()
	select {
	case err := <-done:
		close(release)
		old.writeMu.Lock()
		old.writeMu.Unlock()
		t.Fatalf("replacement returned while old write was active: %v", err)
	case <-time.After(150 * time.Millisecond):
		if p.Store("s.json") != old {
			t.Error("replacement published while old write was active")
		}
		close(release)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

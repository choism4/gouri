package plugin

import (
	"os"
	"path/filepath"
	"testing"
)

// Deleting a file and creating an unrelated one within one poll is a remove
// and a create, as the native watchers report it, not a rename (ext4 and
// overlayfs hand the freed inode to the new file at once, so identity by
// inode cannot tell them apart; the poll watcher pairs only equal size and
// modTime).
func TestDiffWatchSnapshotsDeleteThenCreateIsNotARename(t *testing.T) {
	dir := t.TempDir()
	p := &FSPlugin{}
	for i := 0; i < 50; i++ {
		a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
		if err := os.WriteFile(a, []byte("old file"), 0o644); err != nil {
			t.Fatal(err)
		}
		before := p.takeWatchSnapshot([]string{dir}, true)
		if err := os.Remove(a); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(b, []byte("a new, longer file"), 0o644); err != nil {
			t.Fatal(err)
		}
		events := diffWatchSnapshots(before, p.takeWatchSnapshot([]string{dir}, true))
		if len(events) != 2 || len(events[0].Paths) != 1 || len(events[1].Paths) != 1 {
			t.Fatalf("cycle %d: events = %+v, want a create and a remove", i, events)
		}
		if err := os.Remove(b); err != nil {
			t.Fatal(err)
		}
	}
}

// A file replaced by another of the same size within one timestamp tick
// changes neither size nor modTime; its new inode shows the change.
func TestDiffWatchSnapshotsDetectsEqualSizeReplacement(t *testing.T) {
	if fileInoOf(lstatTempDir(t)) == (fsFileIno{}) {
		t.Skip("no inode in FileInfo here")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(target, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &FSPlugin{}
	before := p.takeWatchSnapshot([]string{dir}, true)
	// Atomic save: write a sibling, then rename it over the target.
	tmp := filepath.Join(t.TempDir(), "a.tmp")
	if err := os.WriteFile(tmp, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, target); err != nil {
		t.Fatal(err)
	}
	after := p.takeWatchSnapshot([]string{dir}, true)
	// Pin the case being tested: same size and modTime, other inode.
	b, a := before[target], after[target]
	a.modTime = b.modTime
	after[target] = a
	events := diffWatchSnapshots(before, after)
	if len(events) != 1 || len(events[0].Paths) != 1 || events[0].Paths[0] != target {
		t.Fatalf("events = %+v, want one modify of %s", events, target)
	}
	if kind, _ := events[0].Type.(map[string]any)["modify"].(map[string]any); kind["kind"] != "data" {
		t.Fatalf("event type = %v, want modify/data", events[0].Type)
	}
}

func lstatTempDir(t *testing.T) os.FileInfo {
	t.Helper()
	fi, err := os.Lstat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return fi
}

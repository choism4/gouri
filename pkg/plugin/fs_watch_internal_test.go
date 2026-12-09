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

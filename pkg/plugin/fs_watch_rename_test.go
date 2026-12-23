package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// Everything that happens between two scans is seen as one step. The first case is the
// one that made TestFSWatchImmediateLifecycleEvents fail now and then: a scan right
// between the truncation and the write of os.WriteFile.
func TestFSWatchSeesRenamesBetweenScans(t *testing.T) {
	put := func(t *testing.T, path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rename := func(t *testing.T, from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name string
		step func(t *testing.T, a, b string)
		want []string
	}{
		{"changed and renamed", func(t *testing.T, a, b string) {
			put(t, a, "hello")
			rename(t, a, b)
		}, []string{"modify name [a b]", "modify data [b]"}},
		{"renamed and changed", func(t *testing.T, a, b string) {
			rename(t, a, b)
			put(t, b, "hello")
		}, []string{"modify name [a b]", "modify data [b]"}},
		{"renamed", rename, []string{"modify name [a b]"}},
		{"replaced by another file", func(t *testing.T, a, b string) {
			time.Sleep(20 * time.Millisecond) // b may get the inode of a, but not its age
			if err := os.Remove(a); err != nil {
				t.Fatal(err)
			}
			put(t, b, "hello")
		}, []string{"create file [b]", "remove file [a]"}},
		{"replaced by another file with the same size and time", func(t *testing.T, a, b string) {
			info, err := os.Stat(a)
			if err != nil {
				t.Fatal(err)
			}
			put(t, b, "") // both exist for a moment, so they cannot share a number
			if err := os.Chtimes(b, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(a); err != nil {
				t.Fatal(err)
			}
		}, []string{"create file [b]", "remove file [a]"}},
	} {
		for _, recursive := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/recursive=%v", c.name, recursive), func(t *testing.T) {
				dir := t.TempDir()
				p := NewFSPlugin(WithFSAllowedDirs(dir))
				defer p.Close()
				a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
				put(t, a, "")
				before := p.takeWatchSnapshot([]string{dir}, recursive, nil)
				if !before[a].id.known() && len(c.want) == 2 && c.name != "replaced by another file" {
					t.Skip("this file system does not identify files")
				}
				c.step(t, a, b)
				got := describeEvents(diffWatchSnapshots(before, p.takeWatchSnapshot([]string{dir}, recursive, before)))
				if !reflect.DeepEqual(got, c.want) {
					t.Errorf("events = %q, want %q", got, c.want)
				}
			})
		}
	}
}

// The file gets its new name after the scan has listed the old one.
func TestFSWatchSeesRenameDuringAScan(t *testing.T) {
	for _, recursive := range []bool{true, false} {
		dir := t.TempDir()
		a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
		if err := os.WriteFile(a, []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}
		p := NewFSPlugin(WithFSAllowedDirs(dir))
		defer p.Close()
		first := p.takeWatchSnapshot([]string{dir}, recursive, nil)
		renamed := false
		p.beforeWatchStat = func(path string) {
			if !renamed {
				renamed = true
				if err := os.Rename(a, b); err != nil {
					t.Error(err)
				}
			}
		}
		var got []FSWatchEvent
		for range 2 { // one is enough, unless the scan was done before the rename
			next := p.takeWatchSnapshot([]string{dir}, recursive, first)
			got = append(got, diffWatchSnapshots(first, next)...)
			first = next
		}
		want := []FSWatchEvent{{Type: map[string]any{"modify": map[string]any{"kind": "name"}}, Paths: []string{a, b}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("recursive=%v: events = %v, want %v", recursive, got, want)
		}
	}
}

func describeEvents(events []FSWatchEvent) (out []string) {
	for _, ev := range events {
		var names []string
		for _, path := range ev.Paths {
			names = append(names, filepath.Base(path))
		}
		for what, detail := range ev.Type.(map[string]any) {
			out = append(out, fmt.Sprintf("%s %v %v", what, detail.(map[string]any)["kind"], names))
		}
	}
	return out
}

// What a file system tells about its files differs, so the entries are made up here.
func TestFSWatchPairsRenamesByIdentity(t *testing.T) {
	file := func(size int, volume, number uint64, born int64) fsSnapshotEntry {
		return fsSnapshotEntry{size: int64(size), modTime: 7, id: fileIdentity{volume: volume, file: number, born: born}}
	}
	later := func(e fsSnapshotEntry) fsSnapshotEntry {
		e.modTime++
		return e
	}
	replaced := []string{"create file [b]", "remove file [a]"}
	renamed := []string{"modify name [a b]"}
	type snap = map[string]fsSnapshotEntry
	for _, c := range []struct {
		name          string
		before, after snap
		want          []string
	}{
		{"same file", snap{"a": file(1, 1, 2, 3)}, snap{"b": file(1, 1, 2, 3)}, renamed},
		{"same file, other size", snap{"a": file(1, 1, 2, 3)}, snap{"b": file(9, 1, 2, 3)}, append(renamed, "modify data [b]")},
		{"same file, other time", snap{"a": file(1, 1, 2, 3)}, snap{"b": later(file(1, 1, 2, 3))}, append(renamed, "modify data [b]")},
		{"not renamed, other time", snap{"a": file(1, 1, 2, 3)}, snap{"a": later(file(1, 1, 2, 3))}, []string{"modify data [a]"}},
		{"not renamed, other file", snap{"a": file(1, 1, 2, 3)}, snap{"a": file(1, 1, 4, 3)}, []string{"modify data [a]"}},
		{"not renamed, identity not known anymore", snap{"a": file(1, 1, 2, 3)}, snap{"a": file(1, 0, 0, 0)}, nil},
		{"no identities, other time", snap{"a": file(1, 0, 0, 0)}, snap{"b": later(file(1, 0, 0, 0))}, replaced},
		{"other number", snap{"a": file(1, 1, 2, 3)}, snap{"b": file(1, 1, 4, 3)}, replaced},
		{"other volume", snap{"a": file(1, 1, 2, 3)}, snap{"b": file(1, 5, 2, 3)}, replaced},
		{"number given to a new file", snap{"a": file(1, 1, 2, 3)}, snap{"b": file(1, 1, 2, 4)}, replaced},
		{"no identities", snap{"a": file(1, 0, 0, 0)}, snap{"b": file(1, 0, 0, 0)}, renamed},
		{"no identities, other content", snap{"a": file(1, 0, 0, 0)}, snap{"b": file(9, 0, 0, 0)}, replaced},
		{"no numbers, created at the same time", snap{"a": file(1, 1, 0, 3)}, snap{"b": file(9, 1, 0, 3)}, replaced},
		{"no identities, two new files fit", snap{"a": file(1, 0, 0, 0)}, snap{"b": file(1, 0, 0, 0), "c": file(1, 0, 0, 0)},
			[]string{"create file [b]", "create file [c]", "remove file [a]"}},
		{"no identities, two old files fit", snap{"a": file(1, 0, 0, 0), "b": file(1, 0, 0, 0)}, snap{"c": file(1, 0, 0, 0)},
			[]string{"create file [c]", "remove file [a]", "remove file [b]"}},
		{"only one identity", snap{"a": file(1, 1, 2, 3)}, snap{"b": file(1, 0, 0, 0)}, replaced},
		{"other number, no creation times", snap{"a": file(1, 1, 2, 0)}, snap{"b": file(1, 1, 4, 0)}, replaced},
		{"same number, no creation times", snap{"a": file(1, 1, 2, 0)}, snap{"b": file(1, 1, 2, 0)}, renamed},
	} {
		if got := describeEvents(diffWatchSnapshots(c.before, c.after)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: events = %q, want %q", c.name, got, c.want)
		}
	}
}

// A file replaced under its own name has a new identity, which the next rename needs. An
// atomic save can keep the size and the time.
func TestFSWatchSeesRenameAfterReplacement(t *testing.T) {
	for _, recursive := range []bool{true, false} {
		dir, other := t.TempDir(), t.TempDir()
		a, b, saved := filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(other, "saved")
		p := NewFSPlugin(WithFSAllowedDirs(dir))
		defer p.Close()
		at := time.Now().Add(-time.Hour).Truncate(time.Second)
		for path, text := range map[string]string{a: "1", saved: "2"} {
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
		}
		snap := p.takeWatchSnapshot([]string{dir}, recursive, nil)
		if !snap[a].id.known() {
			t.Skip("this file system does not identify files")
		}
		for _, step := range []struct {
			from, to string
			want     []string
		}{
			{saved, a, []string{"modify data [a]"}},
			{a, b, []string{"modify name [a b]"}},
		} {
			if err := os.Rename(step.from, step.to); err != nil {
				t.Fatal(err)
			}
			next := p.takeWatchSnapshot([]string{dir}, recursive, snap)
			if got := describeEvents(diffWatchSnapshots(snap, next)); !reflect.DeepEqual(got, step.want) {
				t.Errorf("recursive=%v, %s to %s: events = %q, want %q", recursive, filepath.Base(step.from), filepath.Base(step.to), got, step.want)
			}
			snap = next
		}
	}
}

// The cost of one scan of a folder of 10,000 files in which nothing changes.
func BenchmarkFSWatchScan(b *testing.B) {
	dir := b.TempDir()
	const files = 10000
	for i := range files {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file-%05d", i)), nil, 0o600); err != nil {
			b.Fatal(err)
		}
	}
	for _, scoped := range []bool{true, false} {
		b.Run(fmt.Sprintf("scoped=%v", scoped), func(b *testing.B) {
			p := NewFSPlugin()
			if scoped {
				p = NewFSPlugin(WithFSAllowedDirs(dir))
			}
			defer p.Close()
			snap := p.takeWatchSnapshot([]string{dir}, false, nil)
			for b.Loop() {
				if snap = p.takeWatchSnapshot([]string{dir}, false, snap); len(snap) != files {
					b.Fatalf("%d files", len(snap))
				}
			}
		})
	}
}

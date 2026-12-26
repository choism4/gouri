package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// resolveWatchDir resolves dir the same way Watch does before scanning.
func resolveWatchDir(t testing.TB, p *FSPlugin, dir string) string {
	t.Helper()
	resolved, err := p.resolveAndValidatePath(context.Background(), dir, nil)
	if err != nil {
		t.Fatalf("resolveWatchDir(%q): %v", dir, err)
	}
	return resolved
}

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
				root := resolveWatchDir(t, p, dir)
				a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
				put(t, a, "")
				before := p.takeWatchSnapshot([]string{root}, recursive, nil)
				if !before[a].id.known() && len(c.want) == 2 && c.name != "replaced by another file" {
					if before[a].id.file == 0 && supportsFileIdentity() {
						t.Fatalf("directory watch did not read file identity for %s", a)
					}
					t.Skip("this file system does not identify files")
				}
				c.step(t, a, b)
				got := describeEvents(diffWatchSnapshots(before, p.takeWatchSnapshot([]string{root}, recursive, before)))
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
		p := NewFSPlugin(WithFSAllowedDirs(dir))
		defer p.Close()
		root := resolveWatchDir(t, p, dir)
		a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
		if err := os.WriteFile(a, []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}
		first := p.takeWatchSnapshot([]string{root}, recursive, nil)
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
			next := p.takeWatchSnapshot([]string{root}, recursive, first)
			got = append(got, diffWatchSnapshots(first, next)...)
			first = next
		}
		want := []FSWatchEvent{{Type: map[string]any{"modify": map[string]any{"kind": "name"}}, Paths: []string{a, b}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("recursive=%v: events = %v, want %v", recursive, got, want)
		}
	}
}

// The file changes after the scan has looked at it and before its identity is read. The scan
// then has to start again, or the entry gets the size and time of one file and the identity of
// another, or is missing.
func TestFSWatchSeesChangeBeforeIdentity(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("size, time and identity are read in one call")
	}
	for _, c := range []struct {
		name string
		step func(a, b, other string) error
		want []string
	}{
		{"renamed", func(a, b, _ string) error { return os.Rename(a, b) }, []string{"create file [b]"}},
		{"replaced", func(a, _, other string) error { return os.Rename(other, a) }, []string{"create file [a]"}},
	} {
		for _, recursive := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/recursive=%v", c.name, recursive), func(t *testing.T) {
				dir, outside := t.TempDir(), t.TempDir()
				p := NewFSPlugin(WithFSAllowedDirs(dir))
				defer p.Close()
				root := resolveWatchDir(t, p, dir)
				a, b, other := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(outside, "other")
				at := time.Now().Add(-time.Hour).Truncate(time.Second)
				for _, path := range []string{a, other} {
					if err := os.WriteFile(path, nil, 0o600); err != nil {
						t.Fatal(err)
					}
					if err := os.Chtimes(path, at, at); err != nil {
						t.Fatal(err)
					}
				}
				if !p.takeWatchSnapshot([]string{root}, recursive, nil)[a].id.known() {
					t.Skip("this file system does not identify files")
				}
				done := false
				p.beforeWatchIdentify = func(string) {
					if !done {
						done = true
						if err := c.step(a, b, other); err != nil {
							t.Error(err)
						}
					}
				}
				snap := p.takeWatchSnapshot([]string{root}, recursive, nil)
				if got := describeEvents(diffWatchSnapshots(nil, snap)); !reflect.DeepEqual(got, c.want) {
					t.Errorf("events = %q, want %q", got, c.want)
				}
				for path, e := range snap {
					if now, err := os.Lstat(path); err != nil || !os.SameFile(e.info, now) {
						t.Errorf("%s: size and time are those of another file (%v)", filepath.Base(path), err)
					}
				}
				again := p.takeWatchSnapshot([]string{root}, recursive, snap)
				if got := describeEvents(diffWatchSnapshots(snap, again)); got != nil {
					t.Errorf("events without a change: %q", got)
				}
			})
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
	once := func(size int, number uint64) fsSnapshotEntry {
		e := file(size, 1, number, 0)
		e.id.unique = true
		return e
	}
	failed := func(size int, number uint64) fsSnapshotEntry {
		e := file(size, 1, number, 0)
		e.id.failed = true
		return e
	}
	folder := file(1, 0, 0, 0) // with the size and time of the file
	folder.isDir = true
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
		{"not renamed, other number, no creation times", snap{"a": file(1, 1, 2, 0)}, snap{"a": file(1, 1, 4, 0)}, nil},
		{"folder replaced by a file", snap{"a": folder}, snap{"a": file(1, 1, 2, 3)}, []string{"modify data [a]"}},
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
		{"same number, no creation times, other content", snap{"a": file(1, 1, 2, 0)}, snap{"b": file(9, 1, 2, 0)}, replaced},
		{"same number, given out once", snap{"a": once(1, 2)}, snap{"b": once(9, 2)}, append(renamed, "modify data [b]")},
		{"known, then not read", snap{"a": once(1, 2)}, snap{"b": failed(1, 0)}, renamed},
		{"not read, then known", snap{"a": failed(1, 0)}, snap{"b": once(1, 2)}, renamed},
		{"not read twice", snap{"a": failed(1, 0)}, snap{"b": failed(1, 0)}, renamed},
		{"known, then not read, other content", snap{"a": once(1, 2)}, snap{"b": failed(9, 0)}, replaced},
		{"not read, then known, other content", snap{"a": failed(1, 0)}, snap{"b": once(9, 2)}, replaced},
		{"known, then not read, two files fit", snap{"a": once(1, 2)}, snap{"b": failed(1, 0), "c": failed(1, 0)},
			[]string{"create file [b]", "create file [c]", "remove file [a]"}},
		{"not read, two known files fit", snap{"a": failed(1, 0)}, snap{"b": once(1, 2), "c": once(1, 4)},
			[]string{"create file [b]", "create file [c]", "remove file [a]"}},
		{"not read, but one of two is known to be another", snap{"a": failed(1, 0), "b": once(1, 2)}, snap{"c": once(1, 2), "d": once(1, 4)},
			[]string{"modify name [b c]", "modify name [a d]"}},
		{"only the number read, the same", snap{"a": file(1, 1, 2, 3)}, snap{"b": failed(1, 2)}, renamed},
		{"only the number read, another", snap{"a": file(1, 1, 2, 3)}, snap{"b": failed(1, 4)}, replaced},
		{"not renamed, then not read", snap{"a": once(1, 2)}, snap{"a": failed(1, 0)}, nil},
		{"known, then on a volume without identities", snap{"a": once(1, 2)}, snap{"b": file(1, 0, 0, 0)}, replaced},
		{"other number, given out once", snap{"a": once(1, 2)}, snap{"b": once(1, 4)}, replaced},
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
		p := NewFSPlugin(WithFSAllowedDirs(dir))
		defer p.Close()
		root := resolveWatchDir(t, p, dir)
		a, b, saved := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(other, "saved")
		at := time.Now().Add(-time.Hour).Truncate(time.Second)
		for path, text := range map[string]string{a: "1", saved: "2"} {
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
		}
		snap := p.takeWatchSnapshot([]string{root}, recursive, nil)
		if !snap[a].id.known() {
			if snap[a].id.file == 0 && supportsFileIdentity() {
				t.Fatalf("directory watch did not read file identity for %s", a)
			}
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
			next := p.takeWatchSnapshot([]string{root}, recursive, snap)
			if got := describeEvents(diffWatchSnapshots(snap, next)); !reflect.DeepEqual(got, step.want) {
				t.Errorf("recursive=%v, %s to %s: events = %q, want %q", recursive, filepath.Base(step.from), filepath.Base(step.to), got, step.want)
			}
			snap = next
		}
	}
}

// NTFS gives a file that takes a name freed in the last 15 seconds the creation time of the file
// that had it before. It is still the file it was.
func supportsFileIdentity() bool {
	return runtime.GOOS == "darwin" || runtime.GOOS == "windows" || (runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"))
}

func TestFSWatchSeesRenameToAFreedName(t *testing.T) {
	for _, recursive := range []bool{true, false} {
		dir := t.TempDir()
		p := NewFSPlugin(WithFSAllowedDirs(dir))
		defer p.Close()
		root := resolveWatchDir(t, p, dir)
		a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
		for _, path := range []string{a, b} {
			if err := os.WriteFile(path, []byte(path), 0o600); err != nil {
				t.Fatal(err)
			}
			time.Sleep(50 * time.Millisecond) // two creation times
		}
		snap := p.takeWatchSnapshot([]string{root}, recursive, nil)
		for _, step := range []struct {
			name string
			do   func() error
			want []string
		}{
			{"remove a", func() error { return os.Remove(a) }, []string{"remove file [a]"}},
			{"rename b to a", func() error { return os.Rename(b, a) }, []string{"modify name [b a]"}},
		} {
			if err := step.do(); err != nil {
				t.Fatal(err)
			}
			next := p.takeWatchSnapshot([]string{root}, recursive, snap)
			if got := describeEvents(diffWatchSnapshots(snap, next)); !reflect.DeepEqual(got, step.want) {
				t.Errorf("recursive=%v, %s: events = %q, want %q (identities before: %v, after: %v)", recursive, step.name, got, step.want, snap[b].id, next[a].id)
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
			root := resolveWatchDir(b, p, dir)
			snap := p.takeWatchSnapshot([]string{root}, false, nil)
			for b.Loop() {
				if snap = p.takeWatchSnapshot([]string{root}, false, snap); len(snap) != files {
					b.Fatalf("%d files", len(snap))
				}
			}
		})
	}
}

// TestFSWatchPublicCommandLinkedFolder verifies that the public watch command
// resolves a linked folder to its final path and delivers events for mutations.
func TestFSWatchPublicCommandLinkedFolder(t *testing.T) {
	realDir := t.TempDir()
	linkParent := t.TempDir()
	linkDir := filepath.Join(linkParent, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	events := make(chan FSWatchEvent, 16)
	p := NewFSPlugin(
		WithFSAllowedDirs(realDir),
		WithFSWatchPollInterval(15*time.Millisecond),
		WithFSEventEmitter(func(event string, payload any) error {
			if event == EventFSWatch {
				if ev, ok := payload.(FSWatchEvent); ok {
					events <- ev
				}
			}
			return nil
		}),
	)
	defer p.Close()

	payload, _ := json.Marshal(map[string]any{
		"paths":   []string{linkDir},
		"delayMs": 0,
	})
	id, err := p.handleWatchImmediate(context.Background(), payload)
	if err != nil {
		t.Fatalf("handleWatchImmediate(linked folder): %v", err)
	}
	defer func() {
		u, _ := json.Marshal(map[string]any{"id": id})
		_, _ = p.handleUnwatch(context.Background(), u)
	}()

	target := filepath.Join(realDir, "hello.txt")
	if err := os.WriteFile(target, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-events:
			for _, path := range ev.Paths {
				if filepath.Base(path) == "hello.txt" {
					return
				}
			}
		case <-deadline:
			t.Fatal("watcher did not deliver event for hello.txt through linked folder")
		}
	}
}

// Exchanging a watched subfolder for a symlink to an outside directory between
// listing and stat must not expose metadata from outside the watched root.
func TestFSWatchDoesNotFollowExchangedSubdir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("entry.Info() reuses listing metadata on Windows")
	}
	dir, outside := t.TempDir(), t.TempDir()
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "sub")
	backup := filepath.Join(root, "sub-old")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(sub, "item.txt")
	if err := os.WriteFile(inside, []byte("in"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideContent := make([]byte, 999)
	if err := os.WriteFile(filepath.Join(outside, "item.txt"), outsideContent, 0o600); err != nil {
		t.Fatal(err)
	}

	// Empty allowed dirs isolates watchEntryInfo itself from isWithinAllowedDirs.
	p := NewFSPlugin()
	defer p.Close()
	swapped := false
	p.beforeWatchStat = func(path string) {
		if swapped || path != inside {
			return
		}
		swapped = true
		if err := os.Rename(sub, backup); err != nil {
			t.Error(err)
			return
		}
		if err := os.Symlink(outside, sub); err != nil {
			t.Error(err)
		}
	}
	snap, _ := p.scanWatchRoots([]string{root}, true, nil)
	if !swapped {
		t.Fatal("beforeWatchStat did not fire for watched file")
	}
	if entry, ok := snap[inside]; ok && entry.size == int64(len(outsideContent)) {
		t.Fatalf("snapshot leaked outside metadata for %s: size=%d", inside, entry.size)
	}
}

func TestBusyWatchDeliversQuietFile(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		seen := make(chan struct{}, 1)
		p := NewFSPlugin(WithFSAllowedDirs(dir), WithFSEventEmitter(func(_ string, value any) error {
			for _, path := range value.(FSWatchEvent).Paths {
				if filepath.Base(path) == "quiet" {
					select {
					case seen <- struct{}{}:
					default:
					}
				}
			}
			return nil
		}))
		defer p.Close()
		raw, err := json.Marshal(fsWatchArgs{Path: dir})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.handleWatch(context.Background(), raw); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if err := os.WriteFile(filepath.Join(dir, "quiet"), []byte("once"), 0600); err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= 30; i++ {
			if err := os.WriteFile(filepath.Join(dir, "busy"), make([]byte, i), 0600); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond)
			synctest.Wait()
		}
		select {
		case <-seen:
		default:
			t.Fatal("quiet file starved by unrelated writes")
		}
	})
}

func TestWatchDebouncesAcrossAnotherFilesDeadline(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		put := func(name, data string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		put("config", "old")
		var mu sync.Mutex
		var events []FSWatchEvent
		got := func() []string {
			mu.Lock()
			defer mu.Unlock()
			return describeEvents(events)
		}
		p := NewFSPlugin(WithFSAllowedDirs(dir), WithFSEventEmitter(func(_ string, value any) error {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, value.(FSWatchEvent))
			return nil
		}))
		defer p.Close()
		raw, err := json.Marshal(fsWatchArgs{Path: dir})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.handleWatch(context.Background(), raw); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		put("other", "once")
		time.Sleep(410 * time.Millisecond)
		put("config", "part")
		time.Sleep(200 * time.Millisecond)
		put("config", "complete")
		time.Sleep(440 * time.Millisecond)
		synctest.Wait()
		if got := got(); !reflect.DeepEqual(got, []string{"create file [other]"}) {
			t.Errorf("before config settled: %v", got)
		}
		time.Sleep(200 * time.Millisecond)
		synctest.Wait()
		if got := got(); !reflect.DeepEqual(got, []string{"create file [other]", "modify data [config]"}) {
			t.Errorf("after config settled: %v", got)
		}
	})
}

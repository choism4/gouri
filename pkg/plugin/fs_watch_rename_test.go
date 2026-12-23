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
	} {
		for _, recursive := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/recursive=%v", c.name, recursive), func(t *testing.T) {
				dir := t.TempDir()
				p := NewFSPlugin(WithFSAllowedDirs(dir))
				defer p.Close()
				a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
				put(t, a, "")
				before := p.takeWatchSnapshot([]string{dir}, recursive, nil)
				if before[a].born == 0 && len(c.want) == 2 && c.name != "replaced by another file" {
					t.Skip("this file system does not tell when a file was created")
				}
				c.step(t, a, b)
				var got []string
				for _, ev := range diffWatchSnapshots(before, p.takeWatchSnapshot([]string{dir}, recursive, before)) {
					var names []string
					for _, path := range ev.Paths {
						names = append(names, filepath.Base(path))
					}
					for what, detail := range ev.Type.(map[string]any) {
						got = append(got, fmt.Sprintf("%s %v %v", what, detail.(map[string]any)["kind"], names))
					}
				}
				if !reflect.DeepEqual(got, c.want) {
					t.Errorf("events = %q, want %q", got, c.want)
				}
			})
		}
	}
}

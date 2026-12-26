package notify

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestJSON(t *testing.T) {
	tracker := uint32(7)
	for want, e := range map[string]Event{
		`{"type":"any","paths":[],"attrs":{}}`:                                                          {Kind: Any},
		`{"type":"other","paths":[],"attrs":{"flag":"Rescan","info":"rescan: user dropped"}}`:           {Kind: Other, Rescan: true, Info: "rescan: user dropped"},
		`{"type":{"create":{"kind":"file"}},"paths":["/a"],"attrs":{}}`:                                 {Kind: CreateFile, Paths: []string{"/a"}},
		`{"type":{"modify":{"kind":"any"}},"paths":["/a"],"attrs":{}}`:                                  {Kind: ModifyAny, Paths: []string{"/a"}},
		`{"type":{"modify":{"kind":"rename","mode":"both"}},"paths":["/a","/b"],"attrs":{"tracker":7}}`: {Kind: RenameBoth, Paths: []string{"/a", "/b"}, Tracker: &tracker},
		`{"type":{"access":{"kind":"close","mode":"write"}},"paths":["/a"],"attrs":{}}`:                 {Kind: CloseWrite, Paths: []string{"/a"}},
	} {
		if got, err := json.Marshal(e); err != nil || string(got) != want {
			t.Errorf("%s, want %s (%v)", got, want, err)
		}
	}
}

func TestErrorText(t *testing.T) {
	if got := (&Error{ErrPathNotFound, []string{"/a b", `/"`}}).Error(); got != `No path was found. about ["/a b", "/\""]` {
		t.Error(got)
	}
	if got := (&Error{Err: ErrMaxFilesWatch}).Error(); got != "OS file watch limit reached." {
		t.Error(got)
	}
}

func TestWalk(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"root/a/b", "other/deep"} {
		if err := os.MkdirAll(filepath.Join(dir, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, to := range map[string]string{"root/a/up": "..", "root/a/outside": "../..", "root/side": "../other", "root/gone": "nothing"} {
		if err := os.Symlink(filepath.FromSlash(to), filepath.Join(dir, name)); err != nil {
			t.Skip(err)
		}
	}
	walk := func(depth int, visit func() error) (got []string) {
		_ = Walk(filepath.Join(dir, "root"), depth, func(path string, _ os.FileInfo) error {
			p, _ := filepath.Rel(dir, path)
			got = append(got, filepath.ToSlash(p))
			return visit()
		})
		return got
	}
	all := func() error { return nil }
	if got, want := walk(-1, all), []string{"root", "root/a", "root/a/b", "root/side", "root/side/deep"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got, want := walk(1, all), []string{"root", "root/a", "root/side"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := walk(-1, func() error { return errors.New("no") }); len(got) != 1 {
		t.Errorf("%q", got)
	}
}

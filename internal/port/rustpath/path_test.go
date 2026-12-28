// SPDX-License-Identifier: MIT
package rustpath

import (
	"errors"
	"strings"
	"testing"
)

func TestComponentKey(t *testing.T) {
	paths := []string{"", ".", "..", "/", "//", "./a", "a", "a/", "/a", "/./a", "a/./b", "a/b", "a//b/", "a/../b", "b", "ab", "a\x00b", "ä", "あ",
		`C:\a`, `c:/a`, `C:a`, `C:\A`, `C:\.\a`, `\\server\share\a`, `//server/share/a`, `\\?\C:\a`, `\\?\C:\.\a`, `\\?\UNC\server\share\a`}
	for _, system := range []System{Windows, Unix} {
		for _, a := range paths {
			for _, b := range paths {
				if (system.ComponentKey(a) == system.ComponentKey(b)) != system.Equal(a, b) {
					t.Fatalf("key differs from equality: %v %q %q", system, a, b)
				}
			}
		}
	}
}

func TestReports(t *testing.T) {
	for _, p := range []string{`..\secret`, `a\..\b`} {
		for _, s := range []System{Windows, Unix} {
			found := false
			for _, c := range s.Components(p).parts {
				if c.Kind == ParentDir {
					found = true
				}
			}
			if found != (s == Windows) {
				t.Fatal(p, s)
			}
		}
	}
	for p, k := range map[string]PrefixKind{`\\server\share\app`: UNC, `\\server\profiles\app`: UNC, `\\.\`: DeviceNS, `\\?\UNC\server\share`: VerbatimUNC, `\\?\Volume\file`: Verbatim, `\\?\C:\x\con`: VerbatimDisk, `c:/`: Disk} {
		if Windows.Prefix(p).Kind != k || !Windows.IsAbsolute(p) {
			t.Fatal(p)
		}
	}
	if Windows.Join(`\\server\share\app`, "f.txt") != `\\server\share\app\f.txt` || Windows.Join(`C:\one`, `\two`) != `C:\two` || Windows.Join(`\\?\C:\one`, `..\two`) != `\\?\C:\two` {
		t.Fatal("push")
	}
	if !Windows.Equal(`c:\a\.\\b`, "C:/a/b") || Windows.Equal("C:/A", "c:/a") || Windows.IsAbsolute(`\x`) || Windows.IsAbsolute("C:x") {
		t.Fatal("root or equality")
	}
	if opt(Windows.Parent(`C:.\a`)) != "+C:." || opt(Windows.StripPrefix(`C:.\a`, "c:")) != `+.\a` {
		t.Fatal("drive-relative dot")
	}
	if !Unix.EndsWith("x/./a.β", "a.β") || !Unix.StartsWith("./x/y", "./x") || Unix.Equal("./x", "x") {
		t.Fatal("component comparison")
	}
	p := "x/.a.b/."
	if !Unix.SetExtension(&p, "go") || p != "x/.a.go" {
		t.Fatal(p)
	}
	Unix.SetFileName(&p, "n.")
	if opt(Unix.FileStem(p)) != "+n" || opt(Unix.Extension(p)) != "+" || !Unix.Pop(&p) || p != "x" {
		t.Fatal(p)
	}
	if strings.Join(Unix.Ancestors("/x/y"), ",") != "/x/y,/x,/" {
		t.Fatal("parents")
	}
	it := Unix.Components("./a//b/./c")
	it.Next()
	it.NextBack()
	if it.Path() != "a//b" {
		t.Fatal(it.Path())
	}
	if opt(Unix.FileName("a/\xff")) != "+\xff" {
		t.Fatal("bytes")
	}
}
func TestDunce(t *testing.T) {
	const disk = `\\?\C:\`
	for _, n := range []string{"con", "NUL.txt", "lPt9", "Com1", "aux.. .txt", "PRN", "file..  ", "x.", "a:b", "a/b", "a\x01", "..", ".", "\xed\xa0\x80", strings.Repeat("x", 254), strings.Repeat("🦀", 127)} {
		if Windows.Simplified(disk+n) != disk+n {
			t.Errorf("stripped %q", n)
		}
	}
	for _, n := range []string{"COM0", "con.more.txt", "normal", strings.Repeat("x", 253), strings.Repeat("🦀", 126)} {
		if Windows.Simplified(disk+n) != "C:\\"+n || Unix.Simplified(disk+n) != disk+n {
			t.Errorf("safe %q", n)
		}
	}
	if validFilename(strings.Repeat("x", 256)) || !validFilename(strings.Repeat("x", 255)) || Windows.IsSafeToStripUNC(`\\?\UNC\server\share`) {
		t.Fatal("bounds")
	}
	denied := errors.New("access denied")
	if _, e := Windows.Canonicalize("app", func(string) (string, error) { return "", denied }); e != denied {
		t.Fatal(e)
	}
	if v, e := Windows.Canonicalize("app", func(string) (string, error) { return disk + "file", nil }); e != nil || v != `C:\file` {
		t.Fatal(v, e)
	}
}
func TestAbsolute(t *testing.T) {
	for _, v := range []struct {
		s            System
		p, cwd, want string
	}{
		{Unix, "//a//./b/../", "/x", "//a/b/../"}, {Unix, "./a/../b", "/x", "/x/a/../b"}, {Windows, `..\next`, `C:\x`, `C:\next`}, {Windows, `d:next`, `C:\x`, `D:\work\next`}, {Windows, `\file`, `\\srv\share\app`, `\\srv\share\file`}, {Windows, `\\?\C:\a\..`, "", `\\?\C:\a\..`}} {
		if got, e := v.s.Absolute(v.p, Context{Current: v.cwd, Drives: map[byte]string{'D': `D:\work`}}); e != nil || got != v.want {
			t.Error(v, got, e)
		}
	}
	for _, p := range []string{"", "x\x00", `\\?\c:\` + "\x00"} {
		if _, e := Windows.Absolute(p, Context{}); e == nil {
			t.Fatal(p)
		}
	}
	e := errors.New("native")
	if _, err := Windows.Absolute("p", Context{FullPath: func(string) (string, error) { return "", e }}); err != e {
		t.Fatal(err)
	}
}

func TestRemainingAfterExhaustion(t *testing.T) {
	for _, v := range []struct {
		p, steps string
		paths    []string
	}{
		{`C:`, "BBF", []string{`C:`, `C:`, `C:`}},
		{`\\server\share`, "BBFB", []string{`\\server\share`, `\\server\share`, `\\server\share`, `\\server\share`}},
		{`C:.`, "FFB", []string{".", "", ""}},
		{`C:.\a`, "FBFB", []string{`.\a`, ".", "", ""}},
		{`C:.`, "FBF", []string{".", ".", "."}},
	} {
		it := Windows.Components(v.p)
		for i, d := range v.steps {
			if d == 'F' {
				it.Next()
			} else {
				it.NextBack()
			}
			if it.Path() != v.paths[i] {
				t.Errorf("%q step %s got %q want %q", v.p, v.steps[:i+1], it.Path(), v.paths[i])
			}
		}
	}
}

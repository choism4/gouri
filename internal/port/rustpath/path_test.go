// Copyright The Rust Project Developers
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Cases of Rust 1.90.0, library/std/tests/path.rs, and of dunce 1.0.5, mod tests.

package rustpath

import (
	"reflect"
	"strings"
	"testing"
)

const none = "<none>"

func opt(s string, ok bool) string {
	if !ok {
		return none
	}
	return s
}

func TestDecompositions(t *testing.T) {
	for _, c := range []struct {
		style                       Style
		path                        string
		components                  []string
		absolute                    bool
		parent, name, stem, extName string
	}{
		{Unix, "", nil, false, none, none, none, none},
		{Unix, "foo", []string{"foo"}, false, "", "foo", "foo", none},
		{Unix, "/", []string{"/"}, true, none, none, none, none},
		{Unix, "/foo", []string{"/", "foo"}, true, "/", "foo", "foo", none},
		{Unix, "foo/", []string{"foo"}, false, "", "foo", "foo", none},
		{Unix, "/foo/", []string{"/", "foo"}, true, "/", "foo", "foo", none},
		{Unix, "foo/bar", []string{"foo", "bar"}, false, "foo", "bar", "bar", none},
		{Unix, "///foo///", []string{"/", "foo"}, true, "/", "foo", "foo", none},
		{Unix, "///foo///bar", []string{"/", "foo", "bar"}, true, "///foo", "bar", "bar", none},
		{Unix, "./.", []string{"."}, false, "", none, none, none},
		{Unix, "/..", []string{"/", ".."}, true, "/", none, none, none},
		{Unix, "../", []string{".."}, false, "", none, none, none},
		{Unix, "foo/.", []string{"foo"}, false, "", "foo", "foo", none},
		{Unix, "foo/..", []string{"foo", ".."}, false, "foo", none, none, none},
		{Unix, "foo/./", []string{"foo"}, false, "", "foo", "foo", none},
		{Unix, "foo/./bar", []string{"foo", "bar"}, false, "foo", "bar", "bar", none},
		{Unix, "foo/../bar", []string{"foo", "..", "bar"}, false, "foo/..", "bar", "bar", none},
		{Unix, "./a", []string{".", "a"}, false, ".", "a", "a", none},
		{Unix, ".", []string{"."}, false, "", none, none, none},
		{Unix, "./", []string{"."}, false, "", none, none, none},
		{Unix, "a/b", []string{"a", "b"}, false, "a", "b", "b", none},
		{Unix, "a//b", []string{"a", "b"}, false, "a", "b", "b", none},
		{Unix, "a/./b", []string{"a", "b"}, false, "a", "b", "b", none},
		{Unix, "a/b/c", []string{"a", "b", "c"}, false, "a/b", "c", "c", none},
		{Unix, ".foo", []string{".foo"}, false, "", ".foo", ".foo", none},
		{Unix, "a/.x.y", []string{"a", ".x.y"}, false, "a", ".x.y", ".x", "y"},
		{Unix, `a\b`, []string{`a\b`}, false, "", `a\b`, `a\b`, none},

		{Windows, "", nil, false, none, none, none, none},
		{Windows, "/", []string{`\`}, false, none, none, none, none},
		{Windows, `\`, []string{`\`}, false, none, none, none, none},
		{Windows, "c:", []string{"c:"}, false, none, none, none, none},
		{Windows, `c:\`, []string{"c:", `\`}, true, none, none, none, none},
		{Windows, "c:/", []string{"c:", `\`}, true, none, none, none, none},
		{Windows, "foo/bar", []string{"foo", "bar"}, false, "foo", "bar", "bar", none},
		{Windows, `c:\foo.txt`, []string{"c:", `\`, "foo.txt"}, true, `c:\`, "foo.txt", "foo", "txt"},
		{Windows, `c:foo.txt`, []string{"c:", "foo.txt"}, false, "c:", "foo.txt", "foo", "txt"},
		{Windows, `\\server\share`, []string{`\\server\share`, `\`}, true, none, none, none, none},
		{Windows, `\\server\share\foo.txt`, []string{`\\server\share`, `\`, "foo.txt"}, true, `\\server\share\`, "foo.txt", "foo", "txt"},
		{Windows, `\\server`, []string{`\`, "server"}, false, `\`, "server", "server", none},
		{Windows, `\\?\bar\foo.txt`, []string{`\\?\bar`, `\`, "foo.txt"}, true, `\\?\bar\`, "foo.txt", "foo", "txt"},
		{Windows, `\\?\UNC\server\share\foo.txt`, []string{`\\?\UNC\server\share`, `\`, "foo.txt"}, true, `\\?\UNC\server\share\`, "foo.txt", "foo", "txt"},
		{Windows, `\\?\C:\foo.txt`, []string{`\\?\C:`, `\`, "foo.txt"}, true, `\\?\C:\`, "foo.txt", "foo", "txt"},
		{Windows, `\\?\C:/foo.txt`, []string{`\\?\C:`, `\`, "foo.txt"}, true, `\\?\C:/`, "foo.txt", "foo", "txt"},
		{Windows, `\\.\foo\bar`, []string{`\\.\foo`, `\`, "bar"}, true, `\\.\foo\`, "bar", "bar", none},
	} {
		var got []string
		comps := NewComponents(c.style, c.path)
		for {
			comp, ok := comps.Next()
			if !ok {
				break
			}
			got = append(got, comp.Text)
		}
		if !reflect.DeepEqual(got, c.components) {
			t.Errorf("components(%q) = %q, want %q", c.path, got, c.components)
		}
		var back []string
		comps = NewComponents(c.style, c.path)
		for {
			comp, ok := comps.NextBack()
			if !ok {
				break
			}
			back = append([]string{comp.Text}, back...)
		}
		if !reflect.DeepEqual(back, c.components) {
			t.Errorf("components(%q) from the back = %q, want %q", c.path, back, c.components)
		}
		if got := IsAbsolute(c.style, c.path); got != c.absolute {
			t.Errorf("is_absolute(%q) = %v", c.path, got)
		}
		for _, f := range []struct {
			what, got, want string
		}{
			{"parent", opt(Parent(c.style, c.path)), c.parent},
			{"file_name", opt(FileName(c.style, c.path)), c.name},
			{"file_stem", opt(fileStem(c.style, c.path)), c.stem},
			{"extension", opt(Extension(c.style, c.path)), c.extName},
		} {
			if f.got != f.want {
				t.Errorf("%s(%q) = %q, want %q", f.what, c.path, f.got, f.want)
			}
		}
	}
}

func TestPush(t *testing.T) {
	for _, c := range []struct {
		style            Style
		path, push, want string
	}{
		{Unix, "", "foo", "foo"},
		{Unix, "foo", "bar", "foo/bar"},
		{Unix, "foo/", "bar", "foo/bar"},
		{Unix, "foo//", "bar", "foo//bar"},
		{Unix, "foo/.", "bar", "foo/./bar"},
		{Unix, "foo./.", "bar", "foo././bar"},
		{Unix, "foo", "", "foo/"},
		{Unix, "foo", ".", "foo/."},
		{Unix, "foo", "..", "foo/.."},
		{Unix, "foo", "/", "/"},
		{Unix, "/foo/bar", "/", "/"},
		{Unix, "/foo/bar", "/baz", "/baz"},
		{Unix, "/foo/bar", "./baz", "/foo/bar/./baz"},

		{Windows, "", "foo", "foo"},
		{Windows, "foo", "bar", `foo\bar`},
		{Windows, "foo/", "bar", "foo/bar"},
		{Windows, `foo\`, "bar", `foo\bar`},
		{Windows, "foo", "", `foo\`},
		{Windows, "foo", `\\.\`, `\\.\`},
		{Windows, `foo\bar`, `C:\baz`, `C:\baz`},
		{Windows, "c:", "d", "c:d"},
		{Windows, `c:\`, `windows`, `c:\windows`},
		{Windows, "c:", "windows", "c:windows"},
		{Windows, `c:\`, `c:\windows`, `c:\windows`},
		{Windows, `c:\foo`, `\bar`, `c:\bar`},
		{Windows, `\\server\share\foo`, `\bar`, `\\server\share\bar`},
		{Windows, `\\server\share\foo`, `bar`, `\\server\share\foo\bar`},
		{Windows, `\\?\C:\bar`, `../foo`, `\\?\C:\foo`},
		{Windows, `\\?\C:\bar`, `../../foo`, `\\?\C:\foo`},
		{Windows, `\\?\C:\`, `foo/bar`, `\\?\C:\foo\bar`},
		{Windows, `\\?\C:\bar`, `/foo`, `\\?\C:\foo`},
		{Windows, `\\?\UNC\server\share\foo`, `bar`, `\\?\UNC\server\share\foo\bar`},
		{Windows, `\\?\UNC\server\share\foo`, `C:\a`, `C:\a`},
	} {
		if got := Push(c.style, c.path, c.push); got != c.want {
			t.Errorf("%q.push(%q) = %q, want %q", c.path, c.push, got, c.want)
		}
	}
}

func TestPop(t *testing.T) {
	for _, c := range []struct {
		style      Style
		path, want string
	}{
		{Unix, "", ""},
		{Unix, "/", "/"},
		{Unix, "foo", ""},
		{Unix, ".", ""},
		{Unix, "/foo", "/"},
		{Unix, "/foo/bar", "/foo"},
		{Unix, "foo/bar", "foo"},
		{Unix, "foo/.", ""},
		{Unix, "foo//bar", "foo"},
		{Windows, `a\b\c`, `a\b`},
		{Windows, `C:\`, `C:\`},
		{Windows, `C:\a\b`, `C:\a`},
		{Windows, `\\server\share\a\b`, `\\server\share\a`},
		{Windows, `\\server\share`, `\\server\share`},
		{Windows, `\\?\a\b\c`, `\\?\a\b`},
		{Windows, `\\?\C:\a`, `\\?\C:\`},
	} {
		if got := Pop(c.style, c.path); got != c.want {
			t.Errorf("%q.pop() = %q, want %q", c.path, got, c.want)
		}
	}
}

func TestReserved(t *testing.T) {
	for name, want := range map[string]bool{
		"CON": true, "con": true, "con.con": true, "COM4": true, "COM4.txt": true, "COM4 .txt": true,
		"con. .. .con": true, "LPT1": true, "aux.png": true,
		"": false, "?": false, " CON": false, ".CON": false, "CONfig": false, "COM42": false, "_CON": false,
	} {
		if got := isReserved(name); got != want {
			t.Errorf("is_reserved(%q) = %v", name, got)
		}
	}
}

func TestValidFilename(t *testing.T) {
	for name, want := range map[string]bool{
		"..": false, ".": false, "aaaaaaaaaa:": false, "ą:ą": false, "": false, "a ": false, " a. ": false,
		"a/": false, "/a": false, "/": false, `\`: false, `\a`: false, "<x>": false, "a*": false, "?x": false,
		"a\x00a": false, "\x1f": false, strings.Repeat("a", 257): false, "\xff": false,
		"®": true, strings.Repeat("a", 254): true, strings.Repeat("ą", 254): true, "аą": true,
		".a": true, ".a.a": true, " a": true, "a.b": true,
	} {
		if got := isValidFilename(name); got != want {
			t.Errorf("is_valid_filename(%q) = %v", name, got)
		}
	}
}

func TestSimplified(t *testing.T) {
	long := `\\?\C:\` + strings.Repeat("aaaaaaaaa ", 25) + "ą"
	for path, want := range map[string]string{
		`\\?\C:\foo\😀`:             `C:\foo\😀`,
		`\\?\C:\foo\bar`:           `C:\foo\bar`,
		`\\?\c:\dir`:               `c:\dir`,
		`\\?\C:\`:                  `C:\`,
		`\\?\C:\foo\..\bar`:        `\\?\C:\foo\..\bar`,
		`\\?\C:\con`:               `\\?\C:\con`,
		`\\?\C:\foo.`:              `\\?\C:\foo.`,
		`\\?\UNC\server\share\dir`: `\\?\UNC\server\share\dir`,
		`\\?\serverhere\foo`:       `\\?\serverhere\foo`,
		`C:\foo`:                   `C:\foo`,
		"":                         "",
		long + "a":                 long[4:] + "a",
		long + "aaaaaa":            long + "aaaaaa",
	} {
		if got := Simplified(Windows, path); got != want {
			t.Errorf("simplified(%q) = %q, want %q", path, got, want)
		}
	}
	if got := Simplified(Unix, `\\?\C:\a`); got != `\\?\C:\a` {
		t.Errorf("a Unix path was changed to %q", got)
	}
}

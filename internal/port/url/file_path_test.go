package url

import "testing"

func TestToFilePath(t *testing.T) {
	for _, c := range [][3]string{ // the URL, the path on Unix, the path on Windows; "-" is none
		{"file:///foo/bar", "/foo/bar", "-"},
		{"file:///C:/Users/a%20b", "/C:/Users/a b", `C:\Users\a b`},
		{"file:///C%3A/x", "/C:/x", `C:\x`},
		{"file:///C:/", "/C:/", `C:\`},
		{"file:///C:", "/C:/", `C:`},
		{"file://localhost/a", "/a", "-"},
		{"file://server/share/x", "-", `\\server\share\x`},
		{"http://localhost/a", "/a", "-"},
		{"http://example.com/a", "-", "-"},
		{"asset:///a/../b", "/b", "-"},
		{"file:///a/%2e%2e/b", "/b", "-"},
		{"file:///a/x%2F..%2Fb", "/a/x/../b", "-"},
		{"file:///%ff", "/\xff", "-"},
		{"file:///C:/%ff", "/C:/\xff", "-"},
		{"mailto:a", "-", "-"},
	} {
		u, err := Parse(c[0])
		if err != nil {
			t.Fatal(c[0], err)
		}
		for i, windows := range []bool{false, true} {
			got, ok := u.toFilePath(windows)
			if !ok {
				got = "-"
			}
			if got != c[i+1] {
				t.Errorf("%s (windows %v): %q, want %q", c[0], windows, got, c[i+1])
			}
		}
	}
}

package rustpath

import "testing"

func TestPathComponentOrder(t *testing.T) {
	for _, tc := range []struct {
		system System
		groups [][]string
	}{
		{Unix, [][]string{{""}, {"/", "//"}, {".", "./."}, {".."}, {"a/", "a", "a/."}, {"a/../b"}, {"a/.hidden"}, {"a/z", "a//z"}, {"a-"}, {"a.b"}}},
		{Windows, [][]string{{`\\srv\share\a`, `//srv/share/a`}, {`c:\work\a`, `C:/work//a/`}, {`D:\work`}, {`\`, "/"}, {"."}, {".."}, {"a/b", `a\b`}, {"a-b"}}},
	} {
		for i, g := range tc.groups {
			for _, p := range g {
				c := tc.system.Components(p)
				for j, h := range tc.groups {
					for _, q := range h {
						n := c.Compare(tc.system.Components(q))
						if (n < 0) != (i < j) || (n == 0) != (i == j) || (n == 0) != tc.system.Equal(p, q) {
							t.Errorf("%d %q vs %q: %d", tc.system, p, q, n)
						}
					}
				}
			}
		}
	}
}

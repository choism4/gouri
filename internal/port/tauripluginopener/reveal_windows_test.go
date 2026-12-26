package tauripluginopener

import "testing"

func TestAbsolute(t *testing.T) {
	for p, want := range map[string]string{`\\?\C:\foo`: `\\?\C:\foo`, `\\?\UNC\server\share`: `\\?\UNC\server\share`, "C:": "C:",
		`C:\Windows`: `C:\Windows`, `\\server\share\folder`: `\\server\share\folder`, "C:/Windows/System32": `C:\Windows\System32`} {
		if got, err := absolute(p); err != nil || got != want {
			t.Errorf("%s: %s %v", p, got, err)
		}
	}
	for p, want := range map[string]string{"": "cannot make an empty path absolute", `C:\nonexistent_xyz_12345`: "path doesn't exist"} {
		if _, err := canonicalize(p); err == nil || err.Error() != want {
			t.Errorf("%q: %v", p, err)
		}
	}
	if _, err := canonicalize(`C:\Windows`); err != nil {
		t.Error(err)
	}
}

func TestShellParentPath(t *testing.T) {
	for p, want := range map[string]string{`C:\Users\foo`: `C:\Users`, `C:\a\b\c\d`: `C:\a\b\c`, `C:\`: "", "C:": "",
		`\\server\share\folder`: `\\server\share`, `\\server.local\share\`: `\\server.local`, `\\server\share`: `\\server`,
		`foo\bar`: "foo", "foo": "", `\\?\C:\foo`: `\\?\C:\`} {
		if got, ok := shellParentPath(p); !ok || got != want && got != want+`\` {
			t.Errorf("%s: %q %v, want %q", p, got, ok, want)
		}
	}
	if _, ok := shellParentPath(""); ok {
		t.Error("nothing has a parent")
	}
}

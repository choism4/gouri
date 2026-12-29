package filepath

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCommandFilePaths(t *testing.T) {
	for _, tc := range []struct {
		text, file, safe   string
		isPath, safeIsPath bool
	}{
		{`"C:\\a b"`, `"C:\\a b"`, `{"Path":"C:\\a b"}`, true, true},
		{`"notes:today"`, `"notes:today"`, `{"Path":"notes:today"}`, false, true},
		{`"file:/tmp/café"`, `"file:///tmp/caf%C3%A9"`, `{"Url":"file:///tmp/caf%C3%A9"}`, false, false},
		{`"https://EXAMPLE.invalid/file"`, `"https://example.invalid/file"`, `{"Url":"https://example.invalid/file"}`, false, false},
	} {
		var f FilePath
		var s SafeFilePath
		if err := json.Unmarshal([]byte(tc.text), &f); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(tc.text), &s); err != nil {
			t.Fatal(err)
		}
		if _, ok := f.AsPath(); ok != tc.isPath {
			t.Fatal(f)
		}
		if _, ok := s.AsPath(); ok != tc.safeIsPath {
			t.Fatal(s)
		}
		if got, err := json.Marshal(f.Simplified()); err != nil || string(got) != tc.file {
			t.Fatal(string(got), err)
		}
		if got, err := json.Marshal(s.Simplified()); err != nil || string(got) != tc.safe {
			t.Fatal(string(got), err)
		}
		if s.String() != s.FilePath().String() {
			t.Fatal(s)
		}
	}
	var s SafeFilePath
	for _, tc := range []struct{ text, want string }{
		{`"a/../b"`, "expected Unsafe PathBuf:"},
		{`{"Path":"a"}`, "invalid type: map, expected a string representing an file URL or a path"},
		{`7`, "invalid type: integer"},
	} {
		if err := json.Unmarshal([]byte(tc.text), &s); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal(tc, err)
		}
	}
	f := Parse("a/../b")
	if got, err := f.IntoPath(); err != nil || got != "a/../b" {
		t.Fatal(got, err)
	}
	if err := json.Unmarshal([]byte("null"), &f); err == nil || !strings.Contains(err.Error(), "invalid type: null") {
		t.Fatal(err)
	}
	s, err := ParseSafe("notes:today")
	if err != nil {
		t.Fatal(err)
	}
	if name, err := s.IntoPath(); err != nil || name != "notes:today" {
		t.Fatal(name, err)
	}
}

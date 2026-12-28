// SPDX-License-Identifier: MIT

package ini

import "testing"

// The tests of tauriplugindeeplink have the answers of rust-ini to 900 files.
func TestParseAndWrite(t *testing.T) {
	i, err := Parse("\ngeneral = 1\n[ A ]\n# lost\nk = \"q\\\" x \\\\ y\"  \nk: second\n[B]\n[A]\nk=third\n")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := i.String(), "general=1\n\n[A]\nk=\"q\\\" x \\\\ y\"\nk=second\n[B]\n\n[A]\nk=third\n"; got != want {
		t.Errorf("%q\nwant\n%q", got, want)
	}
	a := i.Section("A")
	if v, ok := a.Get("k"); v != `"q\" x \\ y"` || !ok {
		t.Errorf("%q %t", v, ok)
	}
	a.Insert("z", "1")
	a.Insert("k", "one")
	a.Remove("none")
	if got, want := i.String(), "general=1\n\n[A]\nz=1\nk=one\n[B]\n\n[A]\nk=third\n"; got != want {
		t.Errorf("%q\nwant\n%q", got, want)
	}
	a.Remove("k")
	if _, ok := a.Get("k"); ok || i.Section("none") != nil {
		t.Error("something is there")
	}
	for text, want := range map[string]string{
		"a": `1:2 expecting "[Some('='), Some(':')]" but found EOF.`, "x=1\n[b": `2:3 expecting "[Some(']')]" but found EOF.`,
		"=1": "1:2 missing key", "a=1\n[x] # c": "2:6 doesn't support inline comment",
	} {
		if _, err := Parse(text); err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %s", text, err, want)
		}
	}
}

func TestDesktopDefaultOptions(t *testing.T) {
	text := "[Desktop Entry]\nExec=\"/usr/bin/Reading App\" %u\nName=' A '" + `\x0042\nC\\D` + "\n"
	file, err := ParseDefault(text)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := file.Escaped(), "[Desktop Entry]\nExec=/usr/bin/Reading App %u\nName= A B\\nC\\\\D\n"; got != want {
		t.Fatalf("write_to_file %q, want %q", got, want)
	}
	plain, err := Parse(text)
	if err != nil || plain.String() != text {
		t.Fatalf("literal file %q, %v", plain, err)
	}
	for in, want := range map[string]string{
		"A='unclosed": `1:12 expecting "[Some('\'')]" but found EOF.`,
		`A=hello\x1`:  `1:11 expecting "[Some('\n'), Some('\r'), None]" but found EOF.`,
		`A=\xdfff`:    `1:9 unknown character in \xHH form`,
	} {
		if _, err := ParseDefault(in); err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
}

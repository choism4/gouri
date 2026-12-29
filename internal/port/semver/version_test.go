package semver

import "testing"

func TestVersionOrderingForRedistributables(t *testing.T) {
	order := []string{"14.9.1", "14.40.0-preview.2", "14.40.0-preview.10", "14.40.0", "14.40.0+2", "14.40.0+02", "14.40.0+10"}
	for i, text := range order {
		v, err := ParseVersion(text)
		if err != nil || v.String() != text {
			t.Fatalf("%q: %v (%v)", text, v, err)
		}
		for j, other := range order {
			w, _ := ParseVersion(other)
			got := v.Compare(w)
			if (got > 0) != (i > j) || (got < 0) != (i < j) {
				t.Errorf("compare %s and %s: %d", v, w, got)
			}
		}
	}
}

func TestRustCharacterFormatting(t *testing.T) {
	for s, want := range map[string]string{
		"\x00": `'\0'`, "\r": `'\r'`, "\n": `'\n'`, "\t": `'\t'`, `\`: `'\\'`, "'": `'\''`, `"`: `'"'`, "\u0301": `'\u{301}'`, "가": `'가'`,
	} {
		if got := quotedChar(s); got != want {
			t.Errorf("%q: got %q, want %q", s, got, want)
		}
	}
}

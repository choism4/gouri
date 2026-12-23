package glob

import (
	"strings"
	"testing"
)

func TestUpstreamPatternCases(t *testing.T) {
	// Parse errors & positions.
	errs := []struct {
		pat string
		pos int
	}{
		{"a/**b", 4},
		{"a/bc**", 3},
		{"a/*****", 4},
		{"a/b**c**d", 2},
		{"a**b", 0},
		{"abc[def", 3},
		{"abc[!def", 3},
		{"abc[", 3},
		{"abc[!", 3},
		{"abc[d", 3},
		{"abc[!d", 3},
		{"abc[]", 3},
		{"abc[!]", 3},
	}
	for _, tc := range errs {
		_, err := New(tc.pat)
		if err == nil {
			t.Errorf("New(%q) expected error at %d, got nil", tc.pat, tc.pos)
			continue
		}
		pe, ok := err.(*PatternError)
		if !ok || pe.Pos != tc.pos {
			t.Errorf("New(%q) err=%v, want pos=%d", tc.pat, err, tc.pos)
		}
	}

	mustCompile := func(s string) *Pattern {
		p, err := New(s)
		if err != nil {
			t.Fatalf("New(%q): %v", s, err)
		}
		return p
	}

	// Wildcards & recursive wildcards.
	if !mustCompile("a*b").Matches("a_b") {
		t.Fatal("a*b should match a_b")
	}
	if !mustCompile("a*b*c").Matches("abc") || mustCompile("a*b*c").Matches("abcd") {
		t.Fatal("a*b*c mismatch")
	}
	pat := mustCompile("some/**/needle.txt")
	for _, s := range []string{"some/needle.txt", "some/one/needle.txt", "some/one/two/needle.txt"} {
		if !pat.Matches(s) {
			t.Errorf("some/**/needle.txt should match %q", s)
		}
	}
	if pat.Matches("some/other/notthis.txt") {
		t.Error("some/**/needle.txt should not match notthis.txt")
	}
	if !mustCompile("**").Matches("") || !mustCompile("**").Matches("/x/.asdf") {
		t.Error("** mismatch")
	}
	if !mustCompile("**/.*").Matches(".abc") || mustCompile("**/.*").Matches("ab.c") {
		t.Error("**/.* mismatch")
	}

	// Ranges.
	r := mustCompile("a[0-9]b")
	for c := '0'; c <= '9'; c++ {
		if !r.Matches("a" + string(c) + "b") {
			t.Errorf("a[0-9]b should match %c", c)
		}
	}
	if mustCompile("[2-1]").Matches("1") || mustCompile("[2-1]").Matches("2") {
		t.Error("inverted range [2-1] must match nothing")
	}
	if !mustCompile("[-]").Matches("-") || mustCompile("[!-]").Matches("-") {
		t.Error("[-] / [!-] mismatch")
	}
	if !mustCompile("[]]").Matches("]") || mustCompile("[!]]").Matches("]") {
		t.Error("[]] / [!]] mismatch")
	}

	// Escape.
	s := "_[_]_?_*_!_"
	if got := Escape(s); got != "_[[]_[]]_[?]_[*]_!_" {
		t.Fatalf("Escape=%q", got)
	}
	if !mustCompile(Escape(s)).Matches(s) {
		t.Fatal("escaped pattern must match original")
	}

	// Case-insensitive options.
	ci := MatchOptions{CaseSensitive: false}
	if !mustCompile("aBcDeFg").MatchesWith("AbCdEfG", ci) {
		t.Error("case-insensitive literal mismatch")
	}
	if !mustCompile("[a-z]").MatchesWith("M", ci) {
		t.Error("case-insensitive range mismatch")
	}
	if mustCompile("[a]").MatchesWith("A", NewMatchOptions()) {
		t.Error("case-sensitive [a] must not match A")
	}
	if mustCompile("[!a]").MatchesWith("A", ci) {
		t.Error("case-insensitive [!a] must not match A")
	}
	// Non-ASCII case folding must NOT happen (upstream quirk).
	if mustCompile("é").MatchesWith("É", ci) {
		t.Error("glob 0.3.4 is ASCII-only for case-insensitive matching")
	}

	// RequireLiteralSeparator & RequireLiteralLeadingDot.
	litSep := MatchOptions{CaseSensitive: true, RequireLiteralSeparator: true}
	if mustCompile("abc*def").MatchesWith("abc/def", litSep) ||
		mustCompile("abc?def").MatchesWith("abc/def", litSep) ||
		mustCompile("abc[/]def").MatchesWith("abc/def", litSep) {
		t.Error("RequireLiteralSeparator failed")
	}
	litDot := MatchOptions{CaseSensitive: true, RequireLiteralLeadingDot: true}
	if mustCompile("*.txt").MatchesWith(".hello.txt", litDot) ||
		!mustCompile(".*.*").MatchesWith(".hello.txt", litDot) ||
		mustCompile("aaa/[.]bbb").MatchesWith("aaa/.bbb", litDot) ||
		mustCompile("**/*").MatchesWith(".bbb", litDot) {
		t.Error("RequireLiteralLeadingDot failed")
	}
}

func TestInvalidUTF8AndHostileBacktracking(t *testing.T) {
	invalid := string([]byte{0xff, 0xfe, 'a'})
	if _, err := New(invalid); err == nil {
		t.Fatal("expected New to reject invalid UTF-8 pattern")
	}
	pat, err := New("*")
	if err != nil {
		t.Fatal(err)
	}
	if pat.Matches(invalid) {
		t.Fatal("expected Matches to reject invalid UTF-8 input")
	}

	// Hostile repeated stars must terminate in bounded time.
	hostile, err := New("*a*a*a*a*a*a*a*a*a*a*a*a*c")
	if err != nil {
		t.Fatal(err)
	}
	if hostile.Matches(strings.Repeat("a", 80) + "b") {
		t.Fatal("expected hostile pattern not to match")
	}

	hostileRec, err := New("**/a/**/a/**/a/**/a/**/a/**/a/**/c")
	if err != nil {
		t.Fatal(err)
	}
	if hostileRec.Matches(strings.Repeat("a/", 60) + "b") {
		t.Fatal("expected hostile recursive pattern not to match")
	}
}

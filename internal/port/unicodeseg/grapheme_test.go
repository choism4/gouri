package unicodeseg

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestUnicodeVersion(t *testing.T) {
	if UnicodeVersion != "17.0.0" {
		t.Fatalf("got UnicodeVersion %q, want 17.0.0", UnicodeVersion)
	}
}

func TestGraphemeBreakTestOfficial(t *testing.T) {
	path := filepath.Join("testdata", "GraphemeBreakTest.txt")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()

	var total int
	scanner := bufio.NewScanner(f)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		tokens := strings.Fields(line)
		var full strings.Builder
		var want []string
		var cur strings.Builder
		for _, tok := range tokens {
			switch tok {
			case "÷":
				if cur.Len() > 0 {
					want = append(want, cur.String())
					cur.Reset()
				}
			case "×":
				// no break
			default:
				cp, err := strconv.ParseUint(tok, 16, 32)
				if err != nil {
					t.Fatalf("line %d: bad codepoint %q: %v", lineNo, tok, err)
				}
				r := rune(cp)
				full.WriteRune(r)
				cur.WriteRune(r)
			}
		}
		if cur.Len() > 0 {
			want = append(want, cur.String())
		}

		s := full.String()
		got := Graphemes(s, true)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("line %d (%s): got %q, want %q", lineNo, line, got, want)
		}
		if cnt := GraphemeCount(s, true); cnt != len(want) {
			t.Errorf("line %d (%s): GraphemeCount got %d, want %d", lineNo, line, cnt, len(want))
		}
		idxGot := GraphemeIndices(s, true)
		if len(idxGot) != len(want) {
			t.Errorf("line %d (%s): GraphemeIndices len got %d, want %d", lineNo, line, len(idxGot), len(want))
		} else {
			off := 0
			for i, g := range idxGot {
				if g.Index != off || g.Str != want[i] {
					t.Errorf("line %d (%s): index[%d] = {%d, %q}, want {%d, %q}", lineNo, line, i, g.Index, g.Str, off, want[i])
				}
				off += len(want[i])
			}
		}
		total++
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
	if total == 0 {
		t.Fatal("GraphemeBreakTest.txt yielded 0 test cases")
	}
	t.Logf("verified %d official Unicode %s GraphemeBreakTest cases", total, UnicodeVersion)
}

func TestGraphemeKnownCases(t *testing.T) {
	cases := []struct {
		name     string
		s        string
		extended bool
		want     []string
	}{
		{"empty", "", true, nil},
		{"ascii", "abc", true, []string{"a", "b", "c"}},
		{"crlf", "a\r\nb", true, []string{"a", "\r\n", "b"}},
		{"emoji_skin_tone", "👍🏽", true, []string{"👍🏽"}},
		{"ascii_zwj_ascii", "a\u200db", true, []string{"a\u200d", "b"}},
		{"family_zwj", "👩\u200d🔬", true, []string{"👩\u200d🔬"}},
		{"flags", "\U0001F1F7\U0001F1F8\U0001F1EE\U0001F1F4", true, []string{"\U0001F1F7\U0001F1F8", "\U0001F1EE\U0001F1F4"}},
		{"indic_extended", "हिन्दी", true, []string{"हि", "न्दी"}},
		{"indic_legacy", "हिन्दी", false, []string{"ह", "ि", "न्", "द", "ी"}},
		{"high_codepoint_fallback", "\U000E0100a\U000E01EF", true, []string{"\U000E0100", "a\U000E01EF"}},
		{"hangul_jamo", "\u1100\u1161\u11A8", true, []string{"\u1100\u1161\u11A8"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Graphemes(tc.s, tc.extended)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Graphemes(%q, %v) = %q, want %q", tc.s, tc.extended, got, tc.want)
			}
			if cnt := GraphemeCount(tc.s, tc.extended); cnt != len(tc.want) {
				t.Fatalf("GraphemeCount(%q, %v) = %d, want %d", tc.s, tc.extended, cnt, len(tc.want))
			}
		})
	}
}

func TestGraphemeCompareWithRustCrate(t *testing.T) {
	path := os.Getenv("UNICODESEG_CMP_TSV")
	if path == "" {
		t.Skip("UNICODESEG_CMP_TSV not set")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()

	fmtIndices := func(items []GraphemeIndex) string {
		var b strings.Builder
		for i, g := range items {
			if i > 0 {
				b.WriteByte('|')
			}
			fmt.Fprintf(&b, "%d:%d", g.Index, len(g.Str))
		}
		return b.String()
	}

	var rows int
	scanner := bufio.NewScanner(f)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		parts := strings.Split(scanner.Text(), "\t")
		if len(parts) != 3 {
			t.Fatalf("line %d: expected 3 fields, got %d", lineNo, len(parts))
		}
		var sb strings.Builder
		for _, tok := range strings.Split(parts[0], ",") {
			cp, err := strconv.ParseUint(tok, 16, 32)
			if err != nil {
				t.Fatalf("line %d: bad cp %q: %v", lineNo, tok, err)
			}
			sb.WriteRune(rune(cp))
		}
		s := sb.String()
		gotExt := fmtIndices(GraphemeIndices(s, true))
		if gotExt != parts[1] {
			t.Errorf("line %d (%s) extended: got %q, want %q", lineNo, parts[0], gotExt, parts[1])
		}
		gotLeg := fmtIndices(GraphemeIndices(s, false))
		if gotLeg != parts[2] {
			t.Errorf("line %d (%s) legacy: got %q, want %q", lineNo, parts[0], gotLeg, parts[2])
		}
		rows++
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if rows == 0 {
		t.Fatal("0 comparison rows")
	}
	t.Logf("compared %d strings (%d extended+legacy checks) against unicode-segmentation 1.13.3: 0 diffs", rows, rows*2)
}

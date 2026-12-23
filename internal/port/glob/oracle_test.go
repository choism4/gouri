package glob

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareGlobWithRustOracle(t *testing.T) {
	dir := os.Getenv("MATCHERS_ORACLE_DIR")
	if dir == "" {
		t.Skip("MATCHERS_ORACLE_DIR not set; nothing was checked (full glob 0.3.4 oracle comparison skipped)")
	}

	var parseRows []struct {
		Pattern string `json:"pattern"`
		OK      bool   `json:"ok"`
		Escaped string `json:"escaped"`
		Pos     int    `json:"pos"`
		Msg     string `json:"msg"`
		Error   string `json:"error"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "glob_parse.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &parseRows); err != nil {
		t.Fatal(err)
	}
	if len(parseRows) < 400 {
		t.Fatalf("unexpectedly few glob_parse rows: %d", len(parseRows))
	}
	mismatches := 0
	for _, tc := range parseRows {
		p, err := New(tc.Pattern)
		if tc.OK {
			if err != nil {
				t.Errorf("New(%q): go err=%v, rust ok", tc.Pattern, err)
				mismatches++
				continue
			}
			if got := Escape(tc.Pattern); got != tc.Escaped {
				t.Errorf("Escape(%q)=%q, rust=%q", tc.Pattern, got, tc.Escaped)
				mismatches++
			}
			if !p.Matches(p.AsStr()) && p.AsStr() == Escape(p.AsStr()) {
				// Sanely check literal-only identity
				t.Errorf("literal pattern %q did not match itself", p.AsStr())
				mismatches++
			}
		} else {
			if err == nil {
				t.Errorf("New(%q): go ok, rust err=%q", tc.Pattern, tc.Error)
				mismatches++
				continue
			}
			if err.Error() != tc.Error {
				t.Errorf("New(%q): go err=%q, rust=%q", tc.Pattern, err.Error(), tc.Error)
				mismatches++
			}
		}
	}
	t.Logf("glob_parse compared=%d mismatches=%d", len(parseRows), mismatches)

	f, err := os.Open(filepath.Join(dir, "glob_matches.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	matchCount := 0
	matchMiss := 0
	cache := map[string]*Pattern{}
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var row []json.RawMessage
		if err := json.Unmarshal(line, &row); err != nil || len(row) != 4 {
			t.Fatalf("bad row %d: %s", matchCount, string(line))
		}
		var patStr, inp string
		var flags uint8
		var want bool
		_ = json.Unmarshal(row[0], &patStr)
		_ = json.Unmarshal(row[1], &inp)
		_ = json.Unmarshal(row[2], &flags)
		_ = json.Unmarshal(row[3], &want)
		p := cache[patStr]
		if p == nil {
			p, err = New(patStr)
			if err != nil {
				t.Fatalf("unexpected compile error for %q: %v", patStr, err)
			}
			cache[patStr] = p
		}
		opts := MatchOptions{
			CaseSensitive:            flags&1 != 0,
			RequireLiteralSeparator:  flags&2 != 0,
			RequireLiteralLeadingDot: flags&4 != 0,
		}
		got := p.MatchesWith(inp, opts)
		if got != want {
			if matchMiss < 25 {
				t.Errorf("match(%q, %q, flags=%d): go=%v rust=%v", patStr, inp, flags, got, want)
			}
			matchMiss++
		}
		matchCount++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if matchCount < 30000 {
		t.Fatalf("missing glob match rows: got %d, want >= 30000", matchCount)
	}
	t.Logf("glob_matches compared=%d mismatches=%d", matchCount, matchMiss)
}

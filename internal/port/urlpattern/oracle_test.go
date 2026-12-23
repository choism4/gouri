// Copyright 2018-2021 the Deno authors. All rights reserved. MIT license.

package urlpattern

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gurl "github.com/choism4/gouri/internal/port/url"
)

type jsonInit struct {
	Protocol *string `json:"protocol"`
	Username *string `json:"username"`
	Password *string `json:"password"`
	Hostname *string `json:"hostname"`
	Port     *string `json:"port"`
	Pathname *string `json:"pathname"`
	Search   *string `json:"search"`
	Hash     *string `json:"hash"`
	BaseURL  *string `json:"baseURL"`
}

func (j jsonInit) toInit() (Init, error) {
	var base *gurl.URL
	if j.BaseURL != nil {
		var err error
		base, err = gurl.Parse(*j.BaseURL)
		if err != nil {
			return Init{}, err
		}
	}
	return Init{
		Protocol: j.Protocol,
		Username: j.Username,
		Password: j.Password,
		Hostname: j.Hostname,
		Port:     j.Port,
		Pathname: j.Pathname,
		Search:   j.Search,
		Hash:     j.Hash,
		BaseURL:  base,
	}, nil
}

func compileFromStringOrInit(raw json.RawMessage, baseURL *string, ignoreCase bool) (*URLPattern, error) {
	var patStr string
	var init Init
	if err := json.Unmarshal(raw, &patStr); err == nil {
		var base *gurl.URL
		if baseURL != nil {
			var err error
			base, err = gurl.Parse(*baseURL)
			if err != nil {
				return nil, errURL(err)
			}
		}
		init, err = ParseConstructorString(patStr, base)
		if err != nil {
			return nil, err
		}
	} else {
		if baseURL != nil {
			return nil, errBaseURLWithInit()
		}
		var ji jsonInit
		if err := json.Unmarshal(raw, &ji); err != nil {
			return nil, err
		}
		init, err = ji.toInit()
		if err != nil {
			return nil, errURL(err)
		}
	}
	return Parse(init, Options{IgnoreCase: ignoreCase})
}

func isUnsupportedRegExpErr(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Kind == ErrUnsupportedRegExp
}

func TestCompareURLPatternWithRustOracle(t *testing.T) {
	dir := os.Getenv("MATCHERS_ORACLE_DIR")
	if dir == "" {
		t.Skip("MATCHERS_ORACLE_DIR not set; nothing was checked (full urlpattern 0.6.0 oracle comparison skipped)")
	}

	t.Run("urlpattern_wpt.jsonl", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join(dir, "urlpattern_wpt.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		lines := bytes.Split(bytes.TrimSpace(data), []byte{'\n'})
		if len(lines) < 350 {
			t.Fatalf("missing rows in urlpattern_wpt.jsonl: got %d, want >= 350", len(lines))
		}
		mismatches := 0
		falseAllows := 0
		falseRefuses := 0
		expectedWPTUnsupported := map[int]bool{344: true, 345: true, 346: true, 347: true, 357: true}
		gotWPTUnsupported := map[int]bool{}
		unsupportedRefuses := 0
		unsupportedMatchTrue := 0
		unsupportedMatchFalse := 0
		unsupportedNoMatch := 0
		for i, line := range lines {
			var r struct {
				PatternRaw json.RawMessage   `json:"pattern_raw"`
				BaseURL    *string           `json:"base_url"`
				IgnoreCase bool              `json:"ignore_case"`
				OK         bool              `json:"ok"`
				Error      string            `json:"error"`
				Components map[string]string `json:"components"`
				InputRaw   json.RawMessage   `json:"input_raw"`
				InputBase  *string           `json:"input_base"`
				MatchOK    *bool             `json:"match_ok"`
				MatchErr   *string           `json:"match_err"`
			}
			if err := json.Unmarshal(line, &r); err != nil {
				t.Fatalf("line %d: %v", i, err)
			}
			pat, perr := compileFromStringOrInit(r.PatternRaw, r.BaseURL, r.IgnoreCase)
			if perr != nil && isUnsupportedRegExpErr(perr) {
				if r.OK {
					gotWPTUnsupported[i] = true
					if !expectedWPTUnsupported[i] {
						t.Errorf("unexpected new unsupported_regexp WPT line %d pat=%s err=%v", i, string(r.PatternRaw), perr)
					}
					unsupportedRefuses++
					matchLabel := "<nil>"
					if r.MatchOK == nil {
						unsupportedNoMatch++
					} else if *r.MatchOK {
						unsupportedMatchTrue++
						matchLabel = "true"
					} else {
						unsupportedMatchFalse++
						matchLabel = "false"
					}
					t.Logf("unsupported_regexp WPT line %d pat=%s err=%v rust_match_ok=%s", i, string(r.PatternRaw), perr, matchLabel)
					continue
				}
			}
			if (perr == nil) != r.OK {
				if perr == nil && !r.OK {
					falseAllows++
				} else {
					falseRefuses++
				}
				if mismatches < 20 {
					t.Errorf("line %d parse mismatch pat=%s base=%v: gotOK=%v (err=%v) wantOK=%v (err=%q)",
						i, string(r.PatternRaw), ptrStr(r.BaseURL), perr == nil, perr, r.OK, r.Error)
				}
				mismatches++
				continue
			}
			if !r.OK {
				continue
			}
			gotComps := map[string]string{
				"protocol": pat.Protocol.PatternString,
				"username": pat.Username.PatternString,
				"password": pat.Password.PatternString,
				"hostname": pat.Hostname.PatternString,
				"port":     pat.Port.PatternString,
				"pathname": pat.Pathname.PatternString,
				"search":   pat.Search.PatternString,
				"hash":     pat.Hash.PatternString,
			}
			for k, want := range r.Components {
				if gotComps[k] != want {
					if mismatches < 20 {
						t.Errorf("line %d component %s mismatch pat=%s: got=%q want=%q",
							i, k, string(r.PatternRaw), gotComps[k], want)
					}
					mismatches++
					break
				}
			}
			if len(r.InputRaw) == 0 || (r.MatchOK == nil && r.MatchErr == nil) {
				continue
			}
			var inStr string
			var res *Result
			var merr error
			if err := json.Unmarshal(r.InputRaw, &inStr); err == nil {
				var base *gurl.URL
				if r.InputBase != nil {
					base, merr = gurl.Parse(*r.InputBase)
				}
				var u *gurl.URL
				if merr == nil {
					if base != nil {
						u, merr = base.Join(inStr)
					} else {
						u, merr = gurl.Parse(inStr)
					}
				}
				if merr == nil {
					res = pat.ExecURL(u)
				}
				merr = nil // URL parse failure means no match in quirks::process_match_input
			} else {
				if r.InputBase != nil {
					merr = errBaseURLWithInit()
				} else {
					var ji jsonInit
					_ = json.Unmarshal(r.InputRaw, &ji)
					init, ierr := ji.toInit()
					if ierr == nil {
						res = pat.ExecInit(init)
					}
				}
			}
			if r.MatchErr != nil {
				if merr == nil {
					falseAllows++
					mismatches++
					if mismatches < 20 {
						t.Errorf("line %d expected match err %q, got nil", i, *r.MatchErr)
					}
				}
				continue
			}
			gotMatch := res != nil
			if gotMatch != *r.MatchOK {
				if gotMatch && !*r.MatchOK {
					falseAllows++
				} else {
					falseRefuses++
				}
				if mismatches < 20 {
					t.Errorf("line %d match mismatch pat=%s input=%s: got=%v want=%v",
						i, string(r.PatternRaw), string(r.InputRaw), gotMatch, *r.MatchOK)
				}
				mismatches++
			}
		}
		for idx := range expectedWPTUnsupported {
			if !gotWPTUnsupported[idx] {
				t.Errorf("expected unsupported_regexp WPT line %d was not seen", idx)
			}
		}
		t.Logf("urlpattern_wpt.jsonl: total=%d mismatches=%d false_allows=%d false_refuses=%d unsupported_regexp_refuses=%d (rust_match=%d rust_nonmatch=%d no_match_result=%d)",
			len(lines), mismatches, falseAllows, falseRefuses, unsupportedRefuses, unsupportedMatchTrue, unsupportedMatchFalse, unsupportedNoMatch)
	})

	t.Run("remote_url_patterns.json", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join(dir, "remote_url_patterns.json"))
		if err != nil {
			t.Fatal(err)
		}
		var rows []struct {
			Pattern string `json:"pattern"`
			OK      bool   `json:"ok"`
			Error   string `json:"error"`
			Results []struct {
				URL   string `json:"url"`
				Match bool   `json:"match"`
			} `json:"results"`
		}
		if err := json.Unmarshal(data, &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) < 40 {
			t.Fatalf("missing remote_url_patterns rows: %d", len(rows))
		}
		mismatches := 0
		falseAllows := 0
		falseRefuses := 0
		expectedRemoteUnsupported := map[string]bool{`http://example.com/(\d+)`: true}
		gotRemoteUnsupported := map[string]bool{}
		unsupportedRefuses := 0
		omittedDecisions := 0
		omittedRustAllows := 0
		decisions := 0
		for idx, r := range rows {
			pat, perr := ParseRemoteURLPattern(r.Pattern)
			if perr != nil && isUnsupportedRegExpErr(perr) && r.OK {
				gotRemoteUnsupported[r.Pattern] = true
				if !expectedRemoteUnsupported[r.Pattern] {
					t.Errorf("unexpected new unsupported_regexp remote idx=%d pat=%q err=%v", idx, r.Pattern, perr)
				}
				unsupportedRefuses++
				allowCount := 0
				for _, tc := range r.Results {
					if tc.Match {
						allowCount++
					}
				}
				omittedDecisions += len(r.Results)
				omittedRustAllows += allowCount
				t.Logf("unsupported_regexp remote idx=%d pat=%q err=%v omitted_decisions=%d omitted_rust_allows=%d", idx, r.Pattern, perr, len(r.Results), allowCount)
				continue
			}
			if (perr == nil) != r.OK {
				if perr == nil && !r.OK {
					falseAllows++
				} else {
					falseRefuses++
				}
				t.Errorf("remote pat=%q: gotOK=%v (err=%v) wantOK=%v (err=%q)", r.Pattern, perr == nil, perr, r.OK, r.Error)
				mismatches++
				continue
			}
			if !r.OK {
				continue
			}
			for _, tc := range r.Results {
				decisions++
				u, uerr := gurl.Parse(tc.URL)
				if uerr != nil {
					t.Fatalf("parse test URL %q: %v", tc.URL, uerr)
				}
				got := pat.TestURL(u)
				if got != tc.Match {
					if got && !tc.Match {
						falseAllows++
					} else {
						falseRefuses++
					}
					t.Errorf("remote pat=%q url=%q: got=%v want=%v", r.Pattern, tc.URL, got, tc.Match)
					mismatches++
				}
			}
		}
		for pat := range expectedRemoteUnsupported {
			if !gotRemoteUnsupported[pat] {
				t.Errorf("expected unsupported_regexp remote pattern %q was not seen", pat)
			}
		}
		t.Logf("remote_url_patterns.json: patterns=%d decisions=%d mismatches=%d false_allows=%d false_refuses=%d unsupported_regexp_refuses=%d (omitted_decisions=%d omitted_rust_allows=%d)",
			len(rows), decisions, mismatches, falseAllows, falseRefuses, unsupportedRefuses, omittedDecisions, omittedRustAllows)
	})

	t.Run("urlpattern_gen.jsonl", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join(dir, "urlpattern_gen.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		lines := bytes.Split(bytes.TrimSpace(data), []byte{'\n'})
		if len(lines) < 30000 {
			t.Fatalf("missing rows in urlpattern_gen.jsonl: got %d, want >= 30000", len(lines))
		}
		mismatches := 0
		falseAllows := 0
		falseRefuses := 0
		for i, line := range lines {
			var r struct {
				Init       jsonInit `json:"init"`
				IgnoreCase bool     `json:"ignore_case"`
				URL        string   `json:"url"`
				OK         bool     `json:"ok"`
				Error      string   `json:"error"`
				Match      bool     `json:"match"`
			}
			if err := json.Unmarshal(line, &r); err != nil {
				t.Fatalf("line %d: %v", i, err)
			}
			init, _ := r.Init.toInit()
			pat, perr := Parse(init, Options{IgnoreCase: r.IgnoreCase})
			if (perr == nil) != r.OK {
				if perr == nil && !r.OK {
					falseAllows++
				} else {
					falseRefuses++
				}
				if mismatches < 20 {
					t.Errorf("line %d parse mismatch: gotOK=%v (err=%v) wantOK=%v (err=%q)", i, perr == nil, perr, r.OK, r.Error)
				}
				mismatches++
				continue
			}
			if !r.OK {
				continue
			}
			u, _ := gurl.Parse(r.URL)
			got := pat.TestURL(u)
			if got != r.Match {
				if got && !r.Match {
					falseAllows++
				} else {
					falseRefuses++
				}
				if mismatches < 20 {
					t.Errorf("line %d match mismatch url=%q ignore_case=%v: got=%v want=%v", i, r.URL, r.IgnoreCase, got, r.Match)
				}
				mismatches++
			}
		}
		t.Logf("urlpattern_gen.jsonl: total=%d mismatches=%d false_allows=%d false_refuses=%d",
			len(lines), mismatches, falseAllows, falseRefuses)
	})
}

func TestCommittedWPTSample(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "urlpattern_wpt_sample.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(data), []byte{'\n'})
	if len(lines) < 25 {
		t.Fatalf("missing sample rows: %d", len(lines))
	}
	for i, line := range lines {
		var r struct {
			PatternRaw json.RawMessage `json:"pattern_raw"`
			BaseURL    *string         `json:"base_url"`
			IgnoreCase bool            `json:"ignore_case"`
			OK         bool            `json:"ok"`
			InputRaw   json.RawMessage `json:"input_raw"`
			MatchOK    *bool           `json:"match_ok"`
		}
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatalf("line %d: %v", i, err)
		}
		pat, perr := compileFromStringOrInit(r.PatternRaw, r.BaseURL, r.IgnoreCase)
		if perr != nil && isUnsupportedRegExpErr(perr) && r.OK {
			continue
		}
		if (perr == nil) != r.OK {
			t.Fatalf("line %d pat=%s: gotOK=%v (err=%v) wantOK=%v", i, string(r.PatternRaw), perr == nil, perr, r.OK)
		}
		if !r.OK || len(r.InputRaw) == 0 || r.MatchOK == nil {
			continue
		}
		var inStr string
		var res *Result
		if err := json.Unmarshal(r.InputRaw, &inStr); err == nil {
			if u, uerr := gurl.Parse(inStr); uerr == nil {
				res = pat.ExecURL(u)
			}
		} else {
			var ji jsonInit
			_ = json.Unmarshal(r.InputRaw, &ji)
			if init, ierr := ji.toInit(); ierr == nil {
				res = pat.ExecInit(init)
			}
		}
		if (res != nil) != *r.MatchOK {
			t.Fatalf("line %d pat=%s input=%s: got=%v want=%v", i, string(r.PatternRaw), string(r.InputRaw), res != nil, *r.MatchOK)
		}
	}
}

func TestInvalidUTF8AndHostilePatterns(t *testing.T) {
	bad := string([]byte{0xff, 0xfe})
	if _, err := ParseConstructorString("https://example.com/"+bad, nil); err == nil {
		t.Fatal("expected invalid UTF-8 pattern to be rejected")
	}
	// Unsupported Unicode-divergent regex escapes must fail closed.
	for _, p := range []string{
		`https://example.com/(\d+)`,
		`https://example.com/(\w+)`,
		`https://example.com/(\s+)`,
		`https://example.com/(\p{Nd})`,
		`https://example.com/([\d&&[0-1]])`,
		`https://example.com/((?i)abc)`,
	} {
		if _, err := ParseRemoteURLPattern(p); err == nil {
			t.Errorf("expected fail-closed refusal for %q", p)
		}
	}
	// Hostile repeated alternatives must run in linear time under RE2.
	hostile, err := ParseRemoteURLPattern("http://example.com/(a|aa)*b")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := gurl.Parse("http://example.com/" + strings.Repeat("a", 80) + "c")
	if hostile.TestURL(u) {
		t.Fatal("expected hostile pattern not to match")
	}
}

func ptrStr(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

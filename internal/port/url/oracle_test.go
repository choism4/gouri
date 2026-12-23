// Copyright 2013-2016 The rust-url developers.
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0> or the MIT license
// <LICENSE-MIT or http://opensource.org/licenses/MIT>, at your
// option. This file may not be copied, modified, or distributed
// except according to those terms.

package url

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareURLWithRustOracle(t *testing.T) {
	dir := os.Getenv("MATCHERS_ORACLE_DIR")
	if dir == "" {
		t.Skip("MATCHERS_ORACLE_DIR not set; nothing was checked (full url 2.5.9 / idna 1.1.0 oracle comparison skipped)")
	}

	type urlRow struct {
		Input      string  `json:"input"`
		Base       *string `json:"base"`
		OK         bool    `json:"ok"`
		Error      string  `json:"error"`
		Href       string  `json:"href"`
		Scheme     string  `json:"scheme"`
		Username   string  `json:"username"`
		Password   string  `json:"password"`
		Host       string  `json:"host"`
		Port       *uint16 `json:"port"`
		QuirksPort string  `json:"quirks_port"`
		Path       string  `json:"path"`
		Query      string  `json:"query"`
		Hash       string  `json:"hash"`
		Origin     string  `json:"origin"`
	}

	checkFile := func(name string, minRows int) {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			lines := bytes.Split(bytes.TrimSpace(data), []byte{'\n'})
			if len(lines) < minRows {
				t.Fatalf("missing rows in %s: got %d, want >= %d", name, len(lines), minRows)
			}
			mismatches := 0
			falseAllows := 0
			falseRefuses := 0
			for i, line := range lines {
				var r urlRow
				if err := json.Unmarshal(line, &r); err != nil {
					t.Fatalf("line %d: %v", i, err)
				}
				var u *URL
				var perr error
				if r.Base != nil {
					bu, berr := Parse(*r.Base)
					if berr != nil {
						perr = berr
					} else {
						u, perr = bu.Join(r.Input)
					}
				} else {
					u, perr = Parse(r.Input)
				}
				gotOK := perr == nil
				if gotOK != r.OK {
					if gotOK && !r.OK {
						falseAllows++
					} else {
						falseRefuses++
					}
					if mismatches < 20 {
						t.Errorf("line %d ok mismatch input=%q base=%v: gotOK=%v (err=%v) wantOK=%v (err=%q)",
							i, r.Input, ptrStr(r.Base), gotOK, perr, r.OK, r.Error)
					}
					mismatches++
					continue
				}
				if !r.OK {
					if perr.Error() != r.Error {
						if mismatches < 20 {
							t.Errorf("line %d err mismatch input=%q base=%v: got=%q want=%q",
								i, r.Input, ptrStr(r.Base), perr.Error(), r.Error)
						}
						mismatches++
					}
					continue
				}
				pass, _ := u.Password()
				q, _ := u.Query()
				h, _ := u.Fragment()
				gotPort := u.QuirksPort()
				if u.String() != r.Href ||
					u.Scheme() != r.Scheme ||
					u.Username() != r.Username ||
					pass != r.Password ||
					u.HostStr() != r.Host ||
					gotPort != r.QuirksPort ||
					u.Path() != r.Path ||
					q != r.Query ||
					h != r.Hash ||
					u.Origin().ASCIISerialization() != r.Origin {
					if mismatches < 20 {
						t.Errorf("line %d field mismatch input=%q base=%v:\n got href=%q scheme=%q user=%q pass=%q host=%q port=%q path=%q query=%q hash=%q origin=%q\nwant href=%q scheme=%q user=%q pass=%q host=%q port=%q path=%q query=%q hash=%q origin=%q",
							i, r.Input, ptrStr(r.Base),
							u.String(), u.Scheme(), u.Username(), pass, u.HostStr(), gotPort, u.Path(), q, h, u.Origin().ASCIISerialization(),
							r.Href, r.Scheme, r.Username, r.Password, r.Host, r.QuirksPort, r.Path, r.Query, r.Hash, r.Origin)
					}
					mismatches++
				}
			}
			t.Logf("%s: total=%d mismatches=%d false_allows=%d false_refuses=%d", name, len(lines), mismatches, falseAllows, falseRefuses)
		})
	}

	checkFile("url_wpt.jsonl", 980)
	checkFile("url_gen.jsonl", 30000)

	type idnaRow struct {
		Input      string  `json:"input"`
		ASCIIURL   *string `json:"ascii_url"`
		ASCIIEmpty *string `json:"ascii_empty"`
		Unicode    string  `json:"unicode"`
		UnicodeOK  bool    `json:"unicode_ok"`
	}

	checkIDNA := func(name string, minRows int) {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			lines := bytes.Split(bytes.TrimSpace(data), []byte{'\n'})
			if len(lines) < minRows {
				t.Fatalf("missing rows in %s: got %d, want >= %d", name, len(lines), minRows)
			}
			mismatches := 0
			falseAllows := 0
			falseRefuses := 0
			for i, line := range lines {
				var r idnaRow
				if err := json.Unmarshal(line, &r); err != nil {
					t.Fatalf("line %d: %v", i, err)
				}
				gotURL, okURL := DomainToASCIIURL(r.Input)
				wantURLOK := r.ASCIIURL != nil
				if okURL != wantURLOK || (okURL && gotURL != *r.ASCIIURL) {
					if okURL && !wantURLOK {
						falseAllows++
					} else if !okURL && wantURLOK {
						falseRefuses++
					}
					if mismatches < 20 {
						t.Errorf("line %d ascii_url mismatch input=%q: got=(%q,%v) want=(%q,%v)",
							i, r.Input, gotURL, okURL, ptrStr(r.ASCIIURL), wantURLOK)
					}
					mismatches++
				}
				gotEmp, okEmp := DomainToASCII(r.Input)
				wantEmpOK := r.ASCIIEmpty != nil
				if okEmp != wantEmpOK || (okEmp && gotEmp != *r.ASCIIEmpty) {
					if okEmp && !wantEmpOK {
						falseAllows++
					} else if !okEmp && wantEmpOK {
						falseRefuses++
					}
					if mismatches < 20 {
						t.Errorf("line %d ascii_empty mismatch input=%q: got=(%q,%v) want=(%q,%v)",
							i, r.Input, gotEmp, okEmp, ptrStr(r.ASCIIEmpty), wantEmpOK)
					}
					mismatches++
				}
				gotUni, okUni := DomainToUnicode(r.Input)
				if okUni != r.UnicodeOK || gotUni != r.Unicode {
					if okUni && !r.UnicodeOK {
						falseAllows++
					} else if !okUni && r.UnicodeOK {
						falseRefuses++
					}
					if mismatches < 20 {
						t.Errorf("line %d unicode mismatch input=%q: got=(%q,%v) want=(%q,%v)",
							i, r.Input, gotUni, okUni, r.Unicode, r.UnicodeOK)
					}
					mismatches++
				}
			}
			t.Logf("%s: total=%d mismatches=%d false_allows=%d false_refuses=%d", name, len(lines), mismatches, falseAllows, falseRefuses)
		})
	}

	checkIDNA("idna_wpt.jsonl", 2600)
	checkIDNA("idna_gen.jsonl", 30)
}

func TestCommittedWPTSample(t *testing.T) {
	t.Run("url_wpt_sample.jsonl", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("testdata", "url_wpt_sample.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		lines := bytes.Split(bytes.TrimSpace(data), []byte{'\n'})
		if len(lines) < 30 {
			t.Fatalf("missing sample rows: %d", len(lines))
		}
		for i, line := range lines {
			var r struct {
				Input      string  `json:"input"`
				Base       *string `json:"base"`
				OK         bool    `json:"ok"`
				Error      string  `json:"error"`
				Href       string  `json:"href"`
				Origin     string  `json:"origin"`
			}
			if err := json.Unmarshal(line, &r); err != nil {
				t.Fatalf("line %d: %v", i, err)
			}
			var u *URL
			var perr error
			if r.Base != nil {
				bu, berr := Parse(*r.Base)
				if berr != nil {
					perr = berr
				} else {
					u, perr = bu.Join(r.Input)
				}
			} else {
				u, perr = Parse(r.Input)
			}
			if (perr == nil) != r.OK {
				t.Fatalf("line %d input=%q: gotOK=%v (err=%v) wantOK=%v", i, r.Input, perr == nil, perr, r.OK)
			}
			if r.OK && (u.String() != r.Href || u.Origin().ASCIISerialization() != r.Origin) {
				t.Fatalf("line %d input=%q: got=(%q,%q) want=(%q,%q)", i, r.Input, u.String(), u.Origin().ASCIISerialization(), r.Href, r.Origin)
			}
			if !r.OK && perr.Error() != r.Error {
				t.Fatalf("line %d input=%q: gotErr=%q wantErr=%q", i, r.Input, perr.Error(), r.Error)
			}
		}
	})
	t.Run("idna_wpt_sample.jsonl", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("testdata", "idna_wpt_sample.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		lines := bytes.Split(bytes.TrimSpace(data), []byte{'\n'})
		if len(lines) < 30 {
			t.Fatalf("missing sample rows: %d", len(lines))
		}
		for i, line := range lines {
			var r struct {
				Input    string  `json:"input"`
				ASCIIURL *string `json:"ascii_url"`
				Unicode  string  `json:"unicode"`
			}
			if err := json.Unmarshal(line, &r); err != nil {
				t.Fatalf("line %d: %v", i, err)
			}
			got, ok := DomainToASCIIURL(r.Input)
			if ok != (r.ASCIIURL != nil) || (ok && got != *r.ASCIIURL) {
				t.Fatalf("line %d input=%q: got=(%q,%v) want=(%q,%v)", i, r.Input, got, ok, ptrStr(r.ASCIIURL), r.ASCIIURL != nil)
			}
			gotU, _ := DomainToUnicode(r.Input)
			if gotU != r.Unicode {
				t.Fatalf("line %d input=%q: gotU=%q wantU=%q", i, r.Input, gotU, r.Unicode)
			}
		}
	})
}

func ptrStr(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestInvalidUTF8Rejected(t *testing.T) {
	bad := string([]byte{0xff, 0xfe, 'a'})
	if _, err := Parse("https://example.com/" + bad); err == nil {
		t.Fatal("expected Parse to reject invalid UTF-8")
	}
	if _, ok := DomainToASCIIURL(string([]byte{'a', 0xff, 'b'})); ok {
		t.Fatal("expected DomainToASCIIURL to reject invalid UTF-8")
	}
	if _, err := Parse("https://a%ff.com/"); err == nil {
		t.Fatal("expected percent-encoded invalid UTF-8 host to be rejected")
	}
	if _, err := Parse("https://" + strings.Repeat("a", 2500) + ".com/"); err != nil {
		// Note: DnsLength::Ignore allows long ASCII labels in WHATWG URL parsing.
		t.Fatalf("unexpected error on long ASCII label: %v", err)
	}
	if _, err := Parse("https://xn--" + strings.Repeat("a", 2010) + ".com/"); err == nil {
		t.Fatal("expected >2000-byte punycode label to be rejected")
	}
}

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package scope

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unicode/utf8"
)

func TestCompareScopeWithRustOracle(t *testing.T) {
	dir := os.Getenv("PART2_ORACLE_DIR")
	if dir == "" {
		t.Skip("PART2_ORACLE_DIR not set; nothing was checked (tauri 2.12.7 scope/fs oracle comparison skipped)")
	}
	f, err := os.Open(filepath.Join(dir, "scope_decisions.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	type suiteSpec struct {
		ID         string   `json:"id"`
		Allow      []string `json:"allow"`
		Forbid     []string `json:"forbid"`
		RequireDot *bool    `json:"require_dot"`
	}
	var suites []suiteSpec
	sb, err := os.ReadFile(filepath.Join(dir, "scope_suites.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(sb, &suites); err != nil {
		t.Fatal(err)
	}
	scopes := make(map[string]*Scope, len(suites))
	for _, spec := range suites {
		sc, err := New(nil, staticConfig{allow: spec.Allow, forbid: spec.Forbid, requireDt: spec.RequireDot})
		if err != nil {
			t.Fatalf("suite %s: New failed: %v", spec.ID, err)
		}
		scopes[spec.ID] = sc
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 4*1024*1024)
	total := 0
	nonUTF8 := 0
	mismatches := 0
	falseAllows := 0
	falseRefuses := 0
	for sc.Scan() {
		var r struct {
			Suite     string `json:"suite"`
			Path      string `json:"path"`
			PathHex   string `json:"path_hex"`
			Allowed   bool   `json:"allowed"`
			Forbidden bool   `json:"forbidden"`
		}
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("row %d: %v", total, err)
		}
		cand := r.Path
		if r.PathHex != "" {
			raw, err := hex.DecodeString(r.PathHex)
			if err != nil {
				t.Fatalf("row %d bad path_hex: %v", total, err)
			}
			cand = string(raw)
		}
		if !utf8.ValidString(cand) {
			nonUTF8++
		}
		s := scopes[r.Suite]
		if s == nil {
			t.Fatalf("unknown suite %q", r.Suite)
		}
		gotAllow := s.IsAllowed(cand)
		gotForbid := s.IsForbidden(cand)
		total++
		if gotAllow != r.Allowed {
			if gotAllow && !r.Allowed {
				falseAllows++
			} else {
				falseRefuses++
			}
			if mismatches < 150 {
				var extra string
				if mismatches < 10 && runtime.GOOS == "windows" {
					res, rerr := tryResolveSymlinkAndCanonicalize(cand, true)
					_, serr := os.Stat(cand)
					extra = " [stat_err=" + errStr(serr) + " res=" + res + " rerr=" + errStr(rerr) + "]"
				}
				t.Errorf("ALLOW MISMATCH suite=%s path=%q (hex=%s): go=%v rust=%v%s", r.Suite, cand, r.PathHex, gotAllow, r.Allowed, extra)
			}
			mismatches++
		}
		if gotForbid != r.Forbidden {
			if mismatches < 150 {
				t.Errorf("FORBID MISMATCH suite=%s path=%q (hex=%s): go=%v rust=%v", r.Suite, cand, r.PathHex, gotForbid, r.Forbidden)
			}
			mismatches++
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if total < 5000 {
		t.Fatalf("missing scope decision rows: got %d, want >= 5000", total)
	}
	if runtime.GOOS == "windows" {
		for _, probe := range []string{`\\.\COM1`, `\\.\COM2`, `\\.\NUL`, `C:\PROGRA~1`} {
			_, serr := os.Stat(probe)
			res, rerr := tryResolveSymlinkAndCanonicalize(probe, true)
			t.Logf("WIN_PROBE path=%q stat_err=%v resolve=%q resolve_err=%v", probe, serr, res, rerr)
		}
	}
	t.Logf("scope_decisions.jsonl os=%s total=%d non_utf8_rows=%d mismatches=%d false_allows=%d false_refuses=%d", runtime.GOOS, total, nonUTF8, mismatches, falseAllows, falseRefuses)
}

func errStr(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}

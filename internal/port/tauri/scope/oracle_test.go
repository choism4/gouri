// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package scope

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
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
	mismatches := 0
	falseAllows := 0
	falseRefuses := 0
	for sc.Scan() {
		var r struct {
			Suite     string `json:"suite"`
			Path      string `json:"path"`
			Allowed   bool   `json:"allowed"`
			Forbidden bool   `json:"forbidden"`
		}
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("row %d: %v", total, err)
		}
		s := scopes[r.Suite]
		if s == nil {
			t.Fatalf("unknown suite %q", r.Suite)
		}
		gotAllow := s.IsAllowed(r.Path)
		gotForbid := s.IsForbidden(r.Path)
		total++
		if gotAllow != r.Allowed {
			if gotAllow && !r.Allowed {
				falseAllows++
			} else {
				falseRefuses++
			}
			if mismatches < 25 {
				t.Errorf("ALLOW MISMATCH suite=%s path=%q: go=%v rust=%v", r.Suite, r.Path, gotAllow, r.Allowed)
			}
			mismatches++
		}
		if gotForbid != r.Forbidden {
			if mismatches < 25 {
				t.Errorf("FORBID MISMATCH suite=%s path=%q: go=%v rust=%v", r.Suite, r.Path, gotForbid, r.Forbidden)
			}
			mismatches++
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if total < 20000 {
		t.Fatalf("missing scope decision rows: got %d, want >= 20000", total)
	}
	t.Logf("scope_decisions.jsonl: total=%d mismatches=%d false_allows=%d false_refuses=%d", total, mismatches, falseAllows, falseRefuses)
}

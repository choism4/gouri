// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package android

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// TestM2OpenOracleDifferential compares private Android parsers against the
// visibility-opened cargo-mobile2 0.22.5 crate across thousands of odd tool
// outputs generated into M2_OPEN_ORACLE_JSONL (outside CI).
func TestM2OpenOracleDifferential(t *testing.T) {
	jsonlPath := os.Getenv("M2_OPEN_ORACLE_JSONL")
	if jsonlPath == "" {
		t.Skip("set M2_OPEN_ORACLE_JSONL to run full open-visibility crate differential suite")
	}
	f, err := os.Open(jsonlPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	tmpDir := t.TempDir()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 4*1024*1024)

	var total, mismatches int
	counts := map[string]int{}
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var rec struct {
			Kind           string     `json:"kind"`
			Key            string     `json:"key"`
			Triple         string     `json:"triple"`
			ClangTriple    string     `json:"clang_triple"`
			BinutilsTriple string     `json:"binutils_triple"`
			ABI            string     `json:"abi"`
			Arch           string     `json:"arch"`
			Camel          string     `json:"camel"`
			Input          string     `json:"input"`
			Content        string     `json:"content"`
			OK             bool       `json:"ok"`
			Val            *string    `json:"val"`
			ValBool        bool       `json:"-"`
			Caps           [][]string `json:"caps"`
			Code           int        `json:"code"`
			Stdout         []byte     `json:"stdout"`
			Stderr         []byte     `json:"stderr"`
			Unauth         bool       `json:"unauth"`
			ID             string     `json:"id"`
			Suffix         *string    `json:"suffix"`
			Activity       string     `json:"activity"`
		}
		if rec.Kind == "" {
			var probe struct {
				Kind string `json:"kind"`
			}
			if err := json.Unmarshal(line, &probe); err != nil {
				t.Fatalf("line %d json: %v", total+1, err)
			}
			rec.Kind = probe.Kind
		}
		if rec.Kind == "emu_log" {
			var er struct {
				Input string `json:"input"`
				Val   bool   `json:"val"`
			}
			if err := json.Unmarshal(line, &er); err != nil {
				t.Fatal(err)
			}
			rec.Input = er.Input
			rec.ValBool = er.Val
		} else {
			if err := json.Unmarshal(line, &rec); err != nil {
				t.Fatalf("line %d json: %v", total+1, err)
			}
		}

		total++
		counts[rec.Kind]++
		switch rec.Kind {
		case "target":
			got, ok := ForName(rec.Key)
			if !ok || got.Triple != rec.Triple || got.ClangTriple() != rec.ClangTriple || got.BinutilsTriple() != rec.BinutilsTriple || got.ABI != rec.ABI || got.Arch != rec.Arch || got.ArchUpperCamelCase() != rec.Camel {
				mismatches++
				if mismatches <= 20 {
					t.Errorf("target %s mismatch: got %+v", rec.Key, got)
				}
			}
		case "revision":
			r, err := ParseRevision(rec.Input)
			gotOK := err == nil
			if gotOK != rec.OK || (gotOK && (rec.Val == nil || r.String() != *rec.Val)) {
				mismatches++
				if mismatches <= 20 {
					t.Errorf("revision %q: go=(%v,%q) rs=(%v,%v) err=%v", rec.Input, gotOK, r.String(), rec.OK, ptrStr(rec.Val), err)
				}
			}
		case "source_props":
			p := filepath.Join(tmpDir, "sp.properties")
			if err := os.WriteFile(p, []byte(rec.Content), 0o644); err != nil {
				t.Fatal(err)
			}
			sp, err := SourcePropsFromPath(p)
			gotOK := err == nil
			if gotOK != rec.OK || (gotOK && (rec.Val == nil || sp.Pkg.Revision.String() != *rec.Val)) {
				mismatches++
				if mismatches <= 20 {
					t.Errorf("source_props %q: go=(%v,%q) rs=(%v,%v) err=%v", rec.Content, gotOK, sp.Pkg.Revision.String(), rec.OK, ptrStr(rec.Val), err)
				}
			}
		case "adb_regex":
			matches := AdbDeviceRegex.FindAllStringSubmatch(rec.Input, -1)
			got := make([][]string, len(matches))
			for i, m := range matches {
				got[i] = []string{m[1], m[2]}
			}
			if len(got) == 0 && len(rec.Caps) == 0 {
				continue
			}
			if !reflect.DeepEqual(got, rec.Caps) {
				mismatches++
				if mismatches <= 20 {
					t.Errorf("adb_regex %q: go=%v rs=%v", rec.Input, got, rec.Caps)
				}
			}
		case "check_authorized":
			val, err := checkAuthorized(util.CommandOutput{ExitCode: rec.Code, Stdout: rec.Stdout, Stderr: rec.Stderr})
			gotOK := err == nil
			gotUnauth := false
			if rce, ok := err.(*RunCheckedError); ok && rce.Kind == RunCheckedErrUnauthorized {
				gotUnauth = true
			}
			if gotOK != rec.OK || gotUnauth != rec.Unauth || (gotOK && (rec.Val == nil || val != *rec.Val)) {
				mismatches++
				if mismatches <= 20 {
					t.Errorf("check_authorized code=%d so=%q se=%q: go=(%v,%v,%q) rs=(%v,%v,%v)", rec.Code, rec.Stdout, rec.Stderr, gotOK, gotUnauth, val, rec.OK, rec.Unauth, ptrStr(rec.Val))
				}
			}
		case "emu_log":
			if got := isEmulatorLogLine(rec.Input); got != rec.ValBool {
				mismatches++
				if mismatches <= 20 {
					t.Errorf("emu_log %q: go=%v rs=%v", rec.Input, got, rec.ValBool)
				}
			}
		case "activity":
			id := ResolveApplicationID(rec.ID, rec.Suffix)
			got := ResolveActivityName(id, rec.Activity)
			if rec.Val == nil || got != *rec.Val {
				mismatches++
				if mismatches <= 20 {
					t.Errorf("activity %q/%v/%q: go=%q rs=%v", rec.ID, ptrStr(rec.Suffix), rec.Activity, got, ptrStr(rec.Val))
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("Differential totals: %d cases (%v), %d mismatches", total, counts, mismatches)
}

func ptrStr(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

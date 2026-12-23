// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package plist

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRecordedRustNumberRules(t *testing.T) {
	f, err := os.Open(filepath.Join("testdata", "numbers.jsonl"))
	if err != nil {
		t.Fatalf("open numbers fixture: %v", err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	count := 0
	for sc.Scan() {
		count++
		var row struct {
			Kind  string `json:"kind"`
			Input string `json:"input"`
			OK    bool   `json:"ok"`
		}
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			t.Fatalf("row %d invalid json: %v", count, err)
		}
		var got bool
		switch row.Kind {
		case "real":
			got = parsePlistReal(row.Input)
		case "int":
			got = parsePlistInteger(row.Input)
		default:
			t.Fatalf("row %d unknown kind %q", count, row.Kind)
		}
		if got != row.OK {
			t.Errorf("row %d %s(%q) = %v, want %v", count, row.Kind, row.Input, got, row.OK)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if count != 142 {
		t.Fatalf("checked %d rows, want 142", count)
	}
}

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriutils

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type colorOracleRow struct {
	Case   string  `json:"case"`
	Target string  `json:"target"`
	Input  string  `json:"input"`
	OK     bool    `json:"ok"`
	Color  []uint8 `json:"color"`
	Error  *string `json:"error"`
}

func TestDecodeColorCompareOracle(t *testing.T) {
	path := filepath.Join("testdata", "color_compare.jsonl")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("missing required oracle fixture %s: %v", path, err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	count := 0
	seen := make(map[string]bool)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var row colorOracleRow
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("malformed oracle row %d: %v", count+1, err)
		}
		if row.Case == "" || seen[row.Case] {
			t.Fatalf("duplicate or empty case id %q", row.Case)
		}
		seen[row.Case] = true
		count++

		var doc string
		switch row.Target {
		case "bg":
			doc = fmt.Sprintf(`{"identifier":"com.example.app","app":{"windows":[{"backgroundColor":%s}]}}`, row.Input)
		case "eff":
			doc = fmt.Sprintf(`{"identifier":"com.example.app","app":{"windows":[{"windowEffects":{"effects":["blur"],"color":%s}}]}}`, row.Input)
		default:
			t.Fatalf("unknown target %q in case %s", row.Target, row.Case)
		}

		t.Run(row.Case, func(t *testing.T) {
			cfg, err := UnmarshalConfigJSON(doc)
			if row.OK {
				if err != nil {
					t.Fatalf("input %s: unexpected error: %v", row.Input, err)
				}
				var got *Color
				if row.Target == "bg" {
					got = cfg.App.Windows[0].BackgroundColor
				} else if cfg.App.Windows[0].WindowEffects != nil {
					got = cfg.App.Windows[0].WindowEffects.Color
				}
				if row.Color == nil {
					if got != nil {
						t.Fatalf("input %s: got %+v, want nil", row.Input, *got)
					}
					return
				}
				if got == nil {
					t.Fatalf("input %s: got nil, want %v", row.Input, row.Color)
				}
				want := Color{R: row.Color[0], G: row.Color[1], B: row.Color[2], A: row.Color[3]}
				if *got != want {
					t.Fatalf("input %s: got %+v, want %+v", row.Input, *got, want)
				}
				return
			}
			if err == nil {
				t.Fatalf("input %s: expected error %q, got success", row.Input, *row.Error)
			}
			if row.Error == nil {
				t.Fatalf("oracle row missing error text")
			}
			if err.Error() != *row.Error {
				t.Fatalf("input %s: error mismatch:\ngot:  %q\nwant: %q", row.Input, err.Error(), *row.Error)
			}
		})
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
	if count != 40 {
		t.Fatalf("oracle row count = %d, want 40", count)
	}
}

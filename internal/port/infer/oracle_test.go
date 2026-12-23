package infer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareInferWithRustOracle(t *testing.T) {
	dir := os.Getenv("PART1_ORACLE_DIR")
	if dir == "" {
		t.Skip("PART1_ORACLE_DIR not set; nothing was checked (infer 0.22.0 oracle comparison skipped)")
	}
	var rows []struct {
		Name  string  `json:"name"`
		Len   int     `json:"len"`
		Bytes []byte  `json:"bytes"`
		Infer *string `json:"infer"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "mime_headers.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) < 500 {
		t.Fatalf("missing mime_headers rows: %d", len(rows))
	}
	mismatches := 0
	for _, r := range rows {
		got, ok := Get(r.Bytes)
		var gotPtr *string
		if ok {
			s := got.MimeType
			gotPtr = &s
		}
		if (gotPtr == nil) != (r.Infer == nil) || (gotPtr != nil && *gotPtr != *r.Infer) {
			if mismatches < 20 {
				t.Errorf("%s[len=%d]: go=%v rust=%v", r.Name, r.Len, deref(gotPtr), deref(r.Infer))
			}
			mismatches++
		}
	}
	t.Logf("infer mime_headers compared=%d mismatches=%d", len(rows), mismatches)
}

func deref(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

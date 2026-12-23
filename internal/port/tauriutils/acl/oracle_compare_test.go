package acl

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareWithRustOracle(t *testing.T) {
	dir := os.Getenv("ORACLE_DIR")
	if dir == "" {
		t.Skip("ORACLE_DIR not set; nothing was checked (full tauri-utils 2.10.4 oracle comparison skipped)")
	}

	t.Run("identifiers", func(t *testing.T) {
		var cases []struct {
			Input  string  `json:"input"`
			OK     bool    `json:"ok"`
			Get    string  `json:"get"`
			Prefix *string `json:"prefix"`
			Base   string  `json:"base"`
			Error  string  `json:"error"`
		}
		mustReadJSON(t, filepath.Join(dir, "identifiers.json"), &cases)
		mismatches := 0
		for _, tc := range cases {
			id, err := ParseIdentifier(tc.Input)
			if tc.OK {
				if err != nil {
					t.Errorf("id=%q: go err=%v, rust ok", tc.Input, err)
					mismatches++
					continue
				}
				if id.Get() != tc.Get || id.GetBase() != tc.Base {
					t.Errorf("id=%q: got (%q, %q), want (%q, %q)", tc.Input, id.Get(), id.GetBase(), tc.Get, tc.Base)
					mismatches++
				}
				p, has := id.GetPrefix()
				if (tc.Prefix == nil) != !has || (tc.Prefix != nil && p != *tc.Prefix) {
					t.Errorf("id=%q: prefix got (%q, %v), want %v", tc.Input, p, has, tc.Prefix)
					mismatches++
				}
			} else {
				if err == nil {
					t.Errorf("id=%q: go ok, rust err=%q", tc.Input, tc.Error)
					mismatches++
					continue
				}
				if err.Error() != tc.Error {
					t.Errorf("id=%q: err=%q, rust=%q", tc.Input, err.Error(), tc.Error)
					mismatches++
				}
			}
		}
		t.Logf("identifiers compared=%d mismatches=%d", len(cases), mismatches)
	})

	t.Run("values", func(t *testing.T) {
		var cases []struct {
			Input  string `json:"input"`
			Output string `json:"output"`
		}
		mustReadJSON(t, filepath.Join(dir, "values.json"), &cases)
		mismatches := 0
		for _, tc := range cases {
			var v Value
			if err := json.Unmarshal([]byte(tc.Input), &v); err != nil {
				t.Errorf("value=%s: unmarshal err=%v", tc.Input, err)
				mismatches++
				continue
			}
			out, err := json.Marshal(v)
			if err != nil {
				t.Errorf("value=%s: marshal err=%v", tc.Input, err)
				mismatches++
				continue
			}
			if string(out) != tc.Output {
				t.Errorf("value=%s: go=%s rust=%s", tc.Input, string(out), tc.Output)
				mismatches++
			}
		}
		t.Logf("values compared=%d mismatches=%d", len(cases), mismatches)
	})

	t.Run("capability_files", func(t *testing.T) {
		var cases []struct {
			Input string `json:"input"`
			OK    bool   `json:"ok"`
			Kind  string `json:"kind"`
			Error string `json:"error"`
		}
		mustReadJSON(t, filepath.Join(dir, "capability_files.json"), &cases)
		mismatches := 0
		for _, tc := range cases {
			var cf CapabilityFile
			err := json.Unmarshal([]byte(tc.Input), &cf)
			if tc.OK {
				if err != nil {
					t.Errorf("capfile=%s: go err=%v, rust ok (%s)", tc.Input, err, tc.Kind)
					mismatches++
					continue
				}
				var gotKind string
				switch cf.Kind {
				case CapabilityFileSingle:
					gotKind = "single"
				case CapabilityFileList:
					gotKind = "list"
				case CapabilityFileNamedList:
					gotKind = "named_list"
				}
				if gotKind != tc.Kind {
					t.Errorf("capfile=%s: kind=%s, want %s", tc.Input, gotKind, tc.Kind)
					mismatches++
				}
			} else if err == nil {
				t.Errorf("capfile=%s: go ok, rust err=%q", tc.Input, tc.Error)
				mismatches++
			}
		}
		t.Logf("capability_files compared=%d mismatches=%d", len(cases), mismatches)
	})

	t.Run("resolve_and_decisions", func(t *testing.T) {
		var manifests map[string]Manifest
		mustReadJSON(t, filepath.Join(dir, "manifests_full.json"), &manifests)

		var cases []struct {
			Name         string                `json:"name"`
			Target       Target                `json:"target"`
			BaseScopeID  ScopeKey              `json:"base_scope_id"`
			Capabilities map[string]Capability `json:"capabilities"`
			OK           bool                  `json:"ok"`
			Resolved     json.RawMessage       `json:"resolved"`
			Error        string                `json:"error"`
		}
		mustReadJSON(t, filepath.Join(dir, "resolve_cases.json"), &cases)

		resolvedByKey := map[string]*Resolved{}
		mismatches := 0
		for _, tc := range cases {
			res, err := ResolveWithOptions(manifests, tc.Capabilities, tc.Target, tc.BaseScopeID, ResolveOptions{
				GlobCompiler:       DefaultGlobCompiler{},
				URLPatternCompiler: DefaultURLPatternCompiler{},
			})
			if tc.OK {
				if err != nil {
					t.Errorf("%s/%s: go err=%v, rust ok", tc.Name, tc.Target, err)
					mismatches++
					continue
				}
				resolvedByKey[tc.Name+"/"+string(tc.Target)] = res
				gotBytes, err := json.Marshal(res)
				if err != nil {
					t.Fatal(err)
				}
				if !jsonEqualCanonical(t, gotBytes, tc.Resolved) {
					t.Errorf("%s/%s: resolved mismatch\n  go:   %s\n  rust: %s", tc.Name, tc.Target, string(gotBytes), string(tc.Resolved))
					mismatches++
				}
			} else {
				if err == nil {
					t.Errorf("%s/%s: go ok, rust err=%q", tc.Name, tc.Target, tc.Error)
					mismatches++
					continue
				}
				if err.Error() != tc.Error {
					t.Errorf("%s/%s: err=%q, rust=%q", tc.Name, tc.Target, err.Error(), tc.Error)
					mismatches++
				}
			}
		}
		t.Logf("resolve_cases compared=%d mismatches=%d", len(cases), mismatches)

		var decisions []struct {
			Suite   string  `json:"suite"`
			Target  Target  `json:"target"`
			Cmd     string  `json:"cmd"`
			Win     string  `json:"win"`
			Wv      string  `json:"wv"`
			Origin  *string `json:"origin"`
			Allowed bool    `json:"allowed"`
		}
		mustReadJSON(t, filepath.Join(dir, "decisions.json"), &decisions)
		if len(decisions) < 32400 {
			t.Fatalf("missing decision rows: got %d, want >= 32400", len(decisions))
		}
		falseAllows := 0
		falseRefuses := 0
		rustAllows := 0
		goAllows := 0
		checked := 0
		for _, d := range decisions {
			if d.Allowed {
				rustAllows++
			}
			res := resolvedByKey[d.Suite+"/"+string(d.Target)]
			if res == nil {
				t.Fatalf("missing resolved suite for %s/%s", d.Suite, d.Target)
			}
			var orig Origin
			if d.Origin != nil {
				orig = Origin{Remote: true, RemoteURL: *d.Origin}
			}
			goAllowed := res.ResolveAccess(d.Cmd, d.Win, d.Wv, orig) != nil
			if goAllowed {
				goAllows++
			}
			if goAllowed != d.Allowed {
				if goAllowed && !d.Allowed {
					falseAllows++
				} else {
					falseRefuses++
				}
				if falseAllows+falseRefuses <= 20 {
					t.Errorf("DECISION MISMATCH %s/%s cmd=%q win=%q wv=%q orig=%v: go=%v rust=%v", d.Suite, d.Target, d.Cmd, d.Win, d.Wv, d.Origin, goAllowed, d.Allowed)
				}
			}
			checked++
		}
		t.Logf("decisions checked=%d rust_allows=%d go_allows=%d false_allows=%d false_refuses=%d", checked, rustAllows, goAllows, falseAllows, falseRefuses)
	})
}

func mustReadJSON(t *testing.T, path string, dst any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, dst); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func jsonEqualCanonical(t *testing.T, a, b []byte) bool {
	t.Helper()
	var av, bv any
	da := json.NewDecoder(bytes.NewReader(a))
	da.UseNumber()
	if err := da.Decode(&av); err != nil {
		t.Fatal(err)
	}
	db := json.NewDecoder(bytes.NewReader(b))
	db.UseNumber()
	if err := db.Decode(&bv); err != nil {
		t.Fatal(err)
	}
	na, _ := json.Marshal(av)
	nb, _ := json.Marshal(bv)
	return bytes.Equal(na, nb)
}

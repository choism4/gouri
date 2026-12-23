package acl

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestCommittedRustOracleSample replays a compact sample recorded from the
// unmodified tauri-utils 2.10.4 crate (serde_json float_roundtrip) without Rust.
func TestCommittedRustOracleSample(t *testing.T) {
	var sample struct {
		Identifiers []struct {
			Input  string  `json:"input"`
			OK     bool    `json:"ok"`
			Get    string  `json:"get"`
			Prefix *string `json:"prefix"`
			Base   string  `json:"base"`
			Error  string  `json:"error"`
		} `json:"identifiers"`
		Values []struct {
			Input  string `json:"input"`
			Output string `json:"output"`
		} `json:"values"`
		CapabilityFiles []struct {
			Input string `json:"input"`
			OK    bool   `json:"ok"`
			Kind  string `json:"kind"`
			Error string `json:"error"`
		} `json:"capability_files"`
		Manifests    map[string]Manifest `json:"manifests"`
		ResolveCases []struct {
			Name         string                `json:"name"`
			Target       Target                `json:"target"`
			BaseScopeID  ScopeKey              `json:"base_scope_id"`
			Capabilities map[string]Capability `json:"capabilities"`
			OK           bool                  `json:"ok"`
			Resolved     json.RawMessage       `json:"resolved"`
			Error        string                `json:"error"`
		} `json:"resolve_cases"`
	}
	b, err := os.ReadFile(filepath.Join("testdata", "oracle_sample.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &sample); err != nil {
		t.Fatal(err)
	}

	for _, tc := range sample.Identifiers {
		id, err := ParseIdentifier(tc.Input)
		if tc.OK {
			if err != nil {
				t.Errorf("id=%q: unexpected err=%v", tc.Input, err)
				continue
			}
			if id.Get() != tc.Get || id.GetBase() != tc.Base {
				t.Errorf("id=%q: got (%q, %q), want (%q, %q)", tc.Input, id.Get(), id.GetBase(), tc.Get, tc.Base)
			}
			p, has := id.GetPrefix()
			if (tc.Prefix == nil) != !has || (tc.Prefix != nil && p != *tc.Prefix) {
				t.Errorf("id=%q: prefix got (%q, %v), want %v", tc.Input, p, has, tc.Prefix)
			}
		} else if err == nil || err.Error() != tc.Error {
			t.Errorf("id=%q: err=%v, want %q", tc.Input, err, tc.Error)
		}
	}

	for _, tc := range sample.Values {
		var v Value
		if err := json.Unmarshal([]byte(tc.Input), &v); err != nil {
			t.Errorf("value=%s: unmarshal err=%v", tc.Input, err)
			continue
		}
		out, err := json.Marshal(v)
		if err != nil || string(out) != tc.Output {
			t.Errorf("value=%s: got %s err=%v, want %s", tc.Input, string(out), err, tc.Output)
		}
	}

	for _, tc := range sample.CapabilityFiles {
		var cf CapabilityFile
		err := json.Unmarshal([]byte(tc.Input), &cf)
		if tc.OK && err != nil {
			t.Errorf("capfile=%s: unexpected err=%v", tc.Input, err)
		}
		if !tc.OK && err == nil {
			t.Errorf("capfile=%s: expected err=%q", tc.Input, tc.Error)
		}
	}

	for _, tc := range sample.ResolveCases {
		res, err := ResolveWithOptions(sample.Manifests, tc.Capabilities, tc.Target, tc.BaseScopeID, ResolveOptions{
			GlobCompiler:       RecordingOnlyGlobCompiler{},
			URLPatternCompiler: RecordingOnlyURLPatternCompiler{},
		})
		if tc.OK {
			if err != nil {
				t.Errorf("resolve %s: unexpected err=%v", tc.Name, err)
				continue
			}
			got, _ := json.Marshal(res)
			if !jsonEqualCanonical(t, got, tc.Resolved) {
				t.Errorf("resolve %s mismatch:\n  go:   %s\n  rust: %s", tc.Name, string(got), string(tc.Resolved))
			}
		} else if err == nil || err.Error() != tc.Error {
			t.Errorf("resolve %s: err=%v, want %q", tc.Name, err, tc.Error)
		}
	}
}

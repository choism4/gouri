// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Reflection test ensuring every typed struct reachable from Config is probed
// for duplicate fields (canonical, alias, tagged enums, untagged enums) and
// free-form maps (last-key-wins), compared against recorded output from the
// unmodified tauri-utils 2.10.4 crate. Rows 175–189 use 2.11.1 for the
// new window fields, using parse_json, parse_json5 and parse_json_value.

package tauriutils

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type dupRec struct {
	I      int             `json:"i"`
	Struct string          `json:"struct"`
	Case   string          `json:"case"`
	K      string          `json:"k"`
	In     string          `json:"in"`
	OK     bool            `json:"ok"`
	Val    json.RawMessage `json:"val"`
	Err    string          `json:"err"`
}

func collectReachableStructs(t reflect.Type, seen map[string]bool) {
	for t.Kind() == reflect.Ptr || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		t = t.Elem()
	}
	if t.Kind() == reflect.Map {
		collectReachableStructs(t.Elem(), seen)
		return
	}
	if t.Kind() != reflect.Struct {
		return
	}
	name := t.Name()
	if name == "" || seen[name] {
		return
	}
	seen[name] = true
	for i := 0; i < t.NumField(); i++ {
		collectReachableStructs(t.Field(i).Type, seen)
	}
}

func TestAllTypedStructsDuplicateRecording(t *testing.T) {
	f, err := os.Open(filepath.Join("testdata", "dup_struct_recording.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	covered := make(map[string]bool)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 4*1024*1024)
	checked := 0
	mismatches := 0
	for sc.Scan() {
		var r dupRec
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		covered[r.Struct] = true

		var gotOK bool
		var gotJSON string
		var gotErr error
		switch r.K {
		case "json":
			cfg, err := ParseJSON(r.In, "tauri.conf.json")
			gotOK = err == nil
			gotErr = err
			if err == nil {
				gotJSON = MarshalConfigJSON(cfg)
			}
		case "json5":
			cfg, err := ParseJSON5(r.In, "tauri.conf.json")
			gotOK = err == nil
			gotErr = err
			if err == nil {
				gotJSON = MarshalConfigJSON(cfg)
			}
		case "val":
			v, err := ParseJSONValue(r.In, "tauri.conf.json")
			gotOK = err == nil
			gotErr = err
			if err == nil {
				gotJSON = marshalSerdeJSON(v)
			}
		default:
			t.Fatalf("row %d: unknown kind %q", r.I, r.K)
		}
		if gotOK != r.OK {
			t.Errorf("row %d (%s/%s %s) ok mismatch: gotOK=%v wantOK=%v err=%v wantErr=%q",
				r.I, r.Struct, r.Case, r.K, gotOK, r.OK, gotErr, r.Err)
			mismatches++
			continue
		}
		if gotOK {
			want := normalizeJSONForCmp(t, string(r.Val))
			got := normalizeJSONForCmp(t, gotJSON)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("row %d (%s/%s %s) value mismatch:\n  got : %s\n  want: %s",
					r.I, r.Struct, r.Case, r.K, gotJSON, string(r.Val))
				mismatches++
			}
		}
		checked++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}

	// Walk every typed struct reachable from Config via reflection and verify
	// none is missing from the duplicate-field recording.
	reachable := make(map[string]bool)
	collectReachableStructs(reflect.TypeOf(Config{}), reachable)
	// Value-wrapper types decoded directly from scalars/strings or not structs in JSON:
	skipTypes := map[string]bool{
		"WebviewUrl":                  true, // untagged scalar string
		"FrontendDist":                true, // untagged string or []string
		"BundleTargets":               true, // untagged string or []string
		"BundleTarget":                true, // enum string
		"CspDirectiveSources":         true, // untagged string or []string
		"Updater":                     true, // untagged bool or "v1Compatible"
		"CreateUpdaterArtifacts":      true, // untagged bool or string
		"DisabledCspModificationKind": true, // untagged bool or []string
		"Color":                       true, // string or [r,g,b(,a)] array
	}
	for s := range reachable {
		if skipTypes[s] {
			continue
		}
		if !covered[s] {
			t.Errorf("typed struct %s reachable from Config has NO duplicate-key probe in testdata/dup_struct_recording.jsonl", s)
		}
	}
	if mismatches > 0 {
		t.Fatalf("%d/%d duplicate-key probes mismatched Rust", mismatches, checked)
	}
	t.Logf("verified %d duplicate-key probes across %d reachable typed structs", checked, len(reachable))
}

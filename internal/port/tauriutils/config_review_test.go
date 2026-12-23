// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Regression tests covering the 1,228-request independent differential recording,
// explicit FormatOptions (CLI vs tauri-build default), all 5 platform overlays,
// alias decoding, typed vs generic parsing, lone surrogates, and recursion limit 128.

package tauriutils

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type q191Rec struct {
	I    int             `json:"i"`
	K    string          `json:"k"`
	In   string          `json:"in"`
	OK   bool            `json:"ok"`
	Val  json.RawMessage `json:"val"`
	Err  string          `json:"err"`
	Skip string          `json:"skip"`
}

func materializeQ191Cases(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "q191_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]map[string]struct {
		S   *string `json:"s"`
		B64 string  `json:"b64"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, files := range cases {
		sub := filepath.Join(dir, name)
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		for fname, content := range files {
			var b []byte
			if content.S != nil {
				b = []byte(*content.S)
			} else {
				var derr error
				b, derr = base64.StdEncoding.DecodeString(content.B64)
				if derr != nil {
					t.Fatal(derr)
				}
			}
			if err := os.WriteFile(filepath.Join(sub, fname), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

func marshalSerdeJSON(v any) string {
	var j jsonBuf
	j.writeAnySorted(v)
	return j.b.String()
}

func replaceCasesPlaceholder(v any, casesDir string) any {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "<CASES>") {
			return filepath.FromSlash(casesDir + strings.TrimPrefix(x, "<CASES>"))
		}
		return x
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = replaceCasesPlaceholder(item, casesDir)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = replaceCasesPlaceholder(val, casesDir)
		}
		return out
	default:
		return v
	}
}

func normalizeJSONForCmp(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("failed to unmarshal comparison JSON %q: %v", s, err)
	}
	return v
}

func TestQ191Recording(t *testing.T) {
	casesDir := materializeQ191Cases(t)
	f, err := os.Open(filepath.Join("testdata", "q191_recording.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 4*1024*1024)
	checked := 0
	skipped := 0
	for sc.Scan() {
		var r q191Rec
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("bad recording line: %v", err)
		}
		if r.Skip != "" {
			skipped++
			continue
		}
		in := r.In
		if strings.HasPrefix(in, "<CASES>") {
			in = filepath.FromSlash(casesDir + strings.TrimPrefix(in, "<CASES>"))
		}
		var gotOK bool
		var gotJSON string
		var gotErr error

		switch r.K {
		case "default":
			gotOK = true
			gotJSON = MarshalConfigJSON(DefaultConfig())
		case "json":
			cfg, err := ParseJSON(in, "tauri.conf.json")
			gotOK = err == nil
			gotErr = err
			if err == nil {
				gotJSON = MarshalConfigJSON(cfg)
			}
		case "json5":
			cfg, err := ParseJSON5(in, "tauri.conf.json")
			gotOK = err == nil
			gotErr = err
			if err == nil {
				gotJSON = MarshalConfigJSON(cfg)
			}
		case "val":
			v, err := ParseJSONValue(in, "tauri.conf.json")
			gotOK = err == nil
			gotErr = err
			if err == nil {
				gotJSON = marshalSerdeJSON(v)
			}
		case "v5":
			v, err := ParseJSON5Value(in, "tauri.conf.json")
			gotOK = err == nil
			gotErr = err
			if err == nil {
				gotJSON = marshalSerdeJSON(v)
			}
		case "readm", "readw", "readl", "reada", "readi":
			target := map[string]Target{
				"readm": TargetMacOS,
				"readw": TargetWindows,
				"readl": TargetLinux,
				"reada": TargetAndroid,
				"readi": TargetIos,
			}[r.K]
			v, paths, err := ReadFromWithFormats(target, in, CLIFormats)
			gotOK = err == nil
			gotErr = err
			if err == nil {
				pJSON, _ := json.Marshal(paths)
				gotJSON = "[" + marshalSerdeJSON(v) + "," + string(pJSON) + "]"
			}
		case "parsem":
			cfg, path, err := ParseWithFormats(TargetMacOS, in, CLIFormats)
			gotOK = err == nil
			gotErr = err
			if err == nil {
				pJSON, _ := json.Marshal(path)
				gotJSON = "[" + MarshalConfigJSON(cfg) + "," + string(pJSON) + "]"
			}
		default:
			t.Fatalf("row %d: unknown kind %q", r.I, r.K)
		}

		if gotOK != r.OK {
			t.Fatalf("row %d (%s) ok mismatch: gotOK=%v wantOK=%v err=%v wantErr=%q input=%q",
				r.I, r.K, gotOK, r.OK, gotErr, r.Err, in)
		}
		if gotOK {
			want := replaceCasesPlaceholder(normalizeJSONForCmp(t, string(r.Val)), casesDir)
			got := normalizeJSONForCmp(t, gotJSON)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("row %d (%s) value mismatch:\n  got : %s\n  want: %#v\n  in  : %q",
					r.I, r.K, gotJSON, want, in)
			}
		}
		checked++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if checked != 1228 || skipped != 0 {
		t.Fatalf("unexpected recording counts: checked=%d skipped=%d (want 1228/0)", checked, skipped)
	}
}

func TestFormatOptionsDiscoveryAndParsing(t *testing.T) {
	// 1. TOML-only directory rejected by DefaultBuildFormats (tauri-build default)
	// and accepted by CLIFormats (tauri-cli).
	tomlDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tomlDir, "Tauri.toml"), []byte("identifier = \"com.example.toml\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !FolderHasConfigurationFileWithFormats(TargetLinux, tomlDir, DefaultBuildFormats) {
		t.Fatalf("FolderHasConfigurationFileWithFormats must recognize all six file names regardless of opts (src/config/parse.rs:140-150)")
	}
	if !IsConfigurationFileWithFormats(TargetLinux, filepath.Join(tomlDir, "Tauri.toml"), DefaultBuildFormats) {
		t.Fatalf("IsConfigurationFileWithFormats must recognize all six file names regardless of opts (src/config/parse.rs:152-163)")
	}
	if DoesSupportedFileNameExistWithFormats(TargetLinux, filepath.Join(tomlDir, "tauri.conf.json"), DefaultBuildFormats) {
		t.Fatalf("DefaultBuildFormats must not report Tauri.toml as existing supported config")
	}
	var ce *ConfigError
	if _, _, err := ParseWithFormats(TargetLinux, filepath.Join(tomlDir, "tauri.conf.json"), DefaultBuildFormats); !errors.As(err, &ce) || ce.Kind != ConfigErrorDisabledFormat || ce.Extension != ".toml" || ce.Feature != "config-toml" {
		t.Fatalf("ParseWithFormats(DefaultBuildFormats) on Tauri.toml: got %v, want DisabledFormat(.toml, config-toml)", err)
	}
	if _, _, err := ParseValueWithFormats(TargetLinux, filepath.Join(tomlDir, "tauri.conf.json"), DefaultBuildFormats); !errors.As(err, &ce) || ce.Kind != ConfigErrorDisabledFormat || ce.Extension != ".toml" {
		t.Fatalf("ParseValueWithFormats(DefaultBuildFormats) on Tauri.toml: got %v, want DisabledFormat(.toml)", err)
	}
	if _, _, err := ReadFromWithFormats(TargetLinux, tomlDir, DefaultBuildFormats); !errors.As(err, &ce) || ce.Kind != ConfigErrorDisabledFormat {
		t.Fatalf("ReadFromWithFormats(DefaultBuildFormats) on Tauri.toml: got %v, want DisabledFormat", err)
	}
	if !FolderHasConfigurationFileWithFormats(TargetLinux, tomlDir, CLIFormats) {
		t.Fatalf("CLIFormats must discover Tauri.toml")
	}
	if cfg, used, err := ParseWithFormats(TargetLinux, filepath.Join(tomlDir, "tauri.conf.json"), CLIFormats); err != nil || cfg.Identifier != "com.example.toml" || filepath.Base(used) != "Tauri.toml" {
		t.Fatalf("CLIFormats ParseWithFormats on Tauri.toml: cfg=%q used=%q err=%v", cfg.Identifier, used, err)
	}

	// 2. JSON5-only directory rejected by DefaultBuildFormats.
	j5Dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(j5Dir, "tauri.conf.json5"), []byte("{identifier:'com.example.j5'}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !FolderHasConfigurationFileWithFormats(TargetMacOS, j5Dir, DefaultBuildFormats) {
		t.Fatalf("FolderHasConfigurationFileWithFormats must recognize tauri.conf.json5 regardless of opts")
	}
	if _, _, err := ParseWithFormats(TargetMacOS, filepath.Join(j5Dir, "tauri.conf.json"), DefaultBuildFormats); !errors.As(err, &ce) || ce.Kind != ConfigErrorDisabledFormat || ce.Extension != ".json5" || ce.Feature != "config-json5" {
		t.Fatalf("DefaultBuildFormats on .json5: got %v, want DisabledFormat(.json5, config-json5)", err)
	}

	// 3. JSON5 content inside tauri.conf.json fails without JSON5 enabled, succeeds with CLIFormats.
	dualDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dualDir, "tauri.conf.json"), []byte("{identifier:'com.example.dual'}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ParseWithFormats(TargetWindows, filepath.Join(dualDir, "tauri.conf.json"), DefaultBuildFormats); !errors.As(err, &ce) || ce.Kind != ConfigErrorFormatJSON {
		t.Fatalf("DefaultBuildFormats on JSON5-in-.json: got %v, want FormatJSON error", err)
	}
	if cfg, _, err := ParseWithFormats(TargetWindows, filepath.Join(dualDir, "tauri.conf.json"), CLIFormats); err != nil || cfg.Identifier != "com.example.dual" {
		t.Fatalf("CLIFormats on JSON5-in-.json: cfg=%q err=%v", cfg.Identifier, err)
	}
}

func TestPlatformFilesAliasesAndTypedVsGeneric(t *testing.T) {
	// Guards the five mutations reported in q191/mut.py:
	// Tauri.ios.toml, tauri.android.conf.json5, drag-drop-enabled, allow-link-preview, product-name.
	if got := ConfigFormatTOML.intoPlatformFileName(TargetIos); got != "Tauri.ios.toml" {
		t.Fatalf("iOS TOML platform file: got %q, want Tauri.ios.toml", got)
	}
	if got := ConfigFormatJSON5.intoPlatformFileName(TargetAndroid); got != "tauri.android.conf.json5" {
		t.Fatalf("Android JSON5 platform file: got %q, want tauri.android.conf.json5", got)
	}

	// iOS TOML overlay merge.
	iosDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(iosDir, "tauri.conf.json"), []byte(`{"identifier":"com.ex.ios","productName":"Base"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(iosDir, "Tauri.ios.toml"), []byte("productName = \"iOS\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	val, paths, err := ReadFromWithFormats(TargetIos, iosDir, CLIFormats)
	if err != nil || len(paths) != 2 || filepath.Base(paths[1]) != "Tauri.ios.toml" {
		t.Fatalf("iOS overlay: paths=%v err=%v", paths, err)
	}
	if val.(map[string]any)["productName"] != "iOS" {
		t.Fatalf("expected merged productName=iOS, got %v", val)
	}

	// Android JSON5 overlay merge.
	andDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(andDir, "tauri.conf.json"), []byte(`{"identifier":"com.ex.and","productName":"Base"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(andDir, "tauri.android.conf.json5"), []byte("{productName:'Android'}"), 0o644); err != nil {
		t.Fatal(err)
	}
	val, paths, err = ReadFromWithFormats(TargetAndroid, andDir, CLIFormats)
	if err != nil || len(paths) != 2 || filepath.Base(paths[1]) != "tauri.android.conf.json5" {
		t.Fatalf("Android overlay: paths=%v err=%v", paths, err)
	}
	if val.(map[string]any)["productName"] != "Android" {
		t.Fatalf("expected merged productName=Android, got %v", val)
	}

	// Aliases: product-name, drag-drop-enabled, allow-link-preview.
	cfg, err := ParseJSON(`{"identifier":"com.ex.alias","product-name":"Aliased","app":{"windows":[{"drag-drop-enabled":false,"allow-link-preview":false}]}}`, "tauri.conf.json")
	if err != nil {
		t.Fatalf("alias parse failed: %v", err)
	}
	if cfg.ProductName == nil || *cfg.ProductName != "Aliased" {
		t.Fatalf("product-name alias lost: %+v", cfg.ProductName)
	}
	if len(cfg.App.Windows) != 1 || cfg.App.Windows[0].DragDropEnabled || cfg.App.Windows[0].AllowLinkPreview {
		t.Fatalf("window aliases lost: %+v", cfg.App.Windows)
	}

	// Typed vs generic duplicate keys.
	if _, err := ParseJSON(`{"identifier":"a","identifier":"b"}`, "tauri.conf.json"); err == nil {
		t.Fatalf("typed ParseJSON must reject duplicate identifier")
	}
	if _, err := ParseJSON5(`{"identifier":"a","identifier":"b"}`, "tauri.conf.json"); err == nil {
		t.Fatalf("typed ParseJSON5 must reject duplicate identifier")
	}
	gv, err := ParseJSONValue(`{"identifier":"a","identifier":"b"}`, "tauri.conf.json")
	if err != nil || gv.(map[string]any)["identifier"] != "b" {
		t.Fatalf("generic ParseJSONValue must keep last duplicate: v=%v err=%v", gv, err)
	}

	// Typed JSON5 float-to-int winner inside .json (src/config/parse.rs:285-300).
	fDir := t.TempDir()
	fp := filepath.Join(fDir, "tauri.conf.json")
	if err := os.WriteFile(fp, []byte(`{"identifier":"A","bundle":{"android":{"minSdkVersion":22.0}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgF, _, err := ParseWithFormats(TargetAndroid, fp, CLIFormats)
	if err != nil || cfgF.Bundle.Android.MinSDKVersion != 22 {
		t.Fatalf("expected typed JSON5 to win with minSdkVersion=22, got %+v err=%v", cfgF.Bundle.Android, err)
	}
	if _, _, err := ParseWithFormats(TargetAndroid, fp, DefaultBuildFormats); err == nil {
		t.Fatalf("JSON-only must reject minSdkVersion:22.0")
	}

	// Lone surrogates and recursion limit 125 (ok) vs 126 (err) inside {"identifier":"x","plugins":{"n":VALUE}}.
	if _, err := ParseJSON(`{"identifier":"\udc00"}`, "tauri.conf.json"); err == nil {
		t.Fatalf("ParseJSON must reject lone surrogate")
	}
	if _, err := ParseJSONValue(`{"identifier":"\udc00"}`, "tauri.conf.json"); err == nil {
		t.Fatalf("ParseJSONValue must reject lone surrogate")
	}
	ok125 := `{"identifier":"x","plugins":{"n":` + strings.Repeat("[", 125) + "0" + strings.Repeat("]", 125) + `}}`
	if _, err := ParseJSON(ok125, "tauri.conf.json"); err != nil {
		t.Fatalf("125 nested arrays must pass: %v", err)
	}
	bad126 := `{"identifier":"x","plugins":{"n":` + strings.Repeat("[", 126) + "0" + strings.Repeat("]", 126) + `}}`
	if _, err := ParseJSON(bad126, "tauri.conf.json"); err == nil {
		t.Fatalf("126 nested arrays must fail recursion limit")
	}
	if _, err := ParseJSONValue(bad126, "tauri.conf.json"); err == nil {
		t.Fatalf("generic ParseJSONValue must also enforce recursion limit")
	}
}

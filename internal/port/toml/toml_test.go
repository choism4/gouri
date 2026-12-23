// Copyright (c) Individual contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package toml

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
)

type sampleRec struct {
	File       string          `json:"file"`
	Input      string          `json:"input"`
	Ok         bool            `json:"ok"`
	Value      json.RawMessage `json:"value"`
	Serialized string          `json:"serialized"`
	Msg        string          `json:"msg"`
	Span       []int           `json:"span"`
}

func TestCommittedRustSampleFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/toml_1_0_6_sample.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []sampleRec
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 30 {
		t.Fatalf("expected at least 30 sample cases, got %d", len(cases))
	}
	for _, c := range cases {
		t.Run(c.File, func(t *testing.T) {
			tbl, perr := Parse(c.Input)
			if (perr == nil) != c.Ok {
				t.Fatalf("ok mismatch: rust=%v (%s) go=%v (%v)", c.Ok, c.Msg, perr == nil, perr)
			}
			if !c.Ok {
				if len(c.Span) == 2 {
					te, ok := perr.(*Error)
					if !ok {
						t.Fatalf("expected *Error, got %T", perr)
					}
					gl, _ := te.LineCol()
					rl, _ := translatePosition([]byte(c.Input), c.Span[0])
					if gl != rl+1 {
						t.Fatalf("error line mismatch: go=%d rust=%d (%v)", gl, rl+1, te)
					}
				}
				return
			}
			var gb strings.Builder
			writeOrderedTaggedJSON(&gb, tbl)
			var cb bytes.Buffer
			if err := json.Compact(&cb, c.Value); err != nil {
				t.Fatalf("json.Compact failed: %v", err)
			}
			if gb.String() != cb.String() {
				t.Fatalf("value/order mismatch:\n  go:   %s\n  rust: %s", gb.String(), cb.String())
			}
			ser, serr := MarshalTable(tbl)
			if serr != nil {
				t.Fatalf("MarshalTable failed: %v", serr)
			}
			if c.Serialized != "" && ser != c.Serialized {
				t.Fatalf("serialized mismatch:\n  go:   %q\n  rust: %q", ser, c.Serialized)
			}
		})
	}
}

func TestParseBasicsAndEdgeCases(t *testing.T) {
	// BOM + comments + CRLF + multiline strings + quoted/dotted keys + inline table + AOT
	src := "\xef\xbb\xbf# top comment\r\n" +
		"[app] # inline table comment\r\n" +
		"\"name\" = \"demo\"\r\n" +
		"features = [\r\n" +
		"  \"a,b\", # comma inside item\r\n" +
		"  'c\"d',\r\n" +
		"]\r\n" +
		"ml = \"\"\"\r\nline1\r\n  \\\r\n  line2\"\"\"\r\n" +
		"inline = { a = 1, b = { c = true }, }\r\n" +
		"nested.key = 0xff_00\r\n" +
		"oct = 0o755\r\n" +
		"bin = 0b1010_0101\r\n" +
		"neg = -0.0\r\n" +
		"[[items]]\r\n" +
		"k = \"v1\"\r\n" +
		"[[items]]\r\n" +
		"k = \"v2\"\r\n"

	tbl, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	appV, ok := tbl.Get("app")
	if !ok {
		t.Fatal("missing [app]")
	}
	app := appV.(*Table)
	wantKeys := []string{"name", "features", "ml", "inline", "nested", "oct", "bin", "neg"}
	if !reflect.DeepEqual(app.Keys(), wantKeys) {
		t.Fatalf("key order mismatch: got %v want %v", app.Keys(), wantKeys)
	}
	ml, _ := app.Get("ml")
	if ml.(StringValue) != "line1\r\n  line2" {
		t.Fatalf("unexpected ml string: %q", ml)
	}
	neg, _ := app.Get("neg")
	if f := float64(neg.(FloatValue)); f != 0 || !math.Signbit(f) {
		t.Fatalf("expected -0.0, got %v", f)
	}
	nested, _ := app.Get("nested")
	nv, _ := nested.(*Table).Get("key")
	if nv.(IntegerValue) != 0xff00 {
		t.Fatalf("unexpected hex value: %v", nv)
	}
	items, _ := tbl.Get("items")
	if len(items.(*ArrayValue).Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items.(*ArrayValue).Items))
	}

	// Invalid UTF-8 rejected
	if _, err := Parse("a = \"\xff\""); err == nil {
		t.Fatal("expected invalid UTF-8 error")
	}
	// Duplicate key / table / inline table extension / non-table extension
	for _, bad := range []struct {
		name string
		src  string
		want string
	}{
		{"dup_key", "a = 1\na = 2\n", "duplicate key"},
		{"dup_table", "[a]\nx = 1\n[a]\ny = 2\n", "duplicate key"},
		{"extend_inline", "a = { x = 1 }\na.y = 2\n", "cannot extend value of type inline table with a dotted key"},
		{"extend_array", "a = [1]\na.x = 2\n", "cannot extend value of type array with a dotted key"},
		{"extend_scalar", "a = 1\na.x = 2\n", "cannot extend value of type integer with a dotted key"},
		{"dotted_after_explicit", "[a]\nx = 1\n[b]\n", ""},
		{"bare_cr_comment", "# hi\rworld\n", "carriage return must be followed by newline"},
		{"unicode_bare_key", "€ = 1\n", "invalid unquoted key"},
	} {
		t.Run(bad.name, func(t *testing.T) {
			_, err := Parse(bad.src)
			if bad.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q", bad.want)
			}
			if !strings.Contains(err.Error(), bad.want) {
				t.Fatalf("error %q missing %q", err.Error(), bad.want)
			}
		})
	}
}

func TestErrorDisplayFormatAndTranslatePosition(t *testing.T) {
	_, err := Parse("a = 1\nb = 01\n")
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "TOML parse error at line 2, column 5") {
		t.Fatalf("unexpected error header: %q", msg)
	}
	if !strings.Contains(msg, "2 | b = 01") {
		t.Fatalf("unexpected error context: %q", msg)
	}
	if !strings.Contains(msg, "^^") {
		t.Fatalf("unexpected caret highlight: %q", msg)
	}

	// Upstream test_translate_position cases (src/de/error.rs:248-314)
	cases := []struct {
		in   string
		idx  int
		line int
		col  int
	}{
		{"", 0, 0, 0},
		{"Hello", 0, 0, 0},
		{"Hello", 4, 0, 4},
		{"Hello", 5, 0, 5},
		{"Hello\nWorld\n", 2, 0, 2},
		{"Hello\nWorld\n", 5, 0, 5},
		{"Hello\nWorld\n", 6, 1, 0},
		{"Hello\nWorld\n", 8, 1, 2},
	}
	for _, c := range cases {
		l, col := translatePosition([]byte(c.in), c.idx)
		if l != c.line || col != c.col {
			t.Fatalf("translatePosition(%q, %d) = (%d,%d), want (%d,%d)", c.in, c.idx, l, col, c.line, c.col)
		}
	}
}

func TestTableOrderAndDelete(t *testing.T) {
	tbl := NewTable()
	tbl.Set("z", IntegerValue(1))
	tbl.Set("a", IntegerValue(2))
	tbl.Set("m", IntegerValue(3))
	tbl.Set("a", IntegerValue(20)) // update preserves position
	if !reflect.DeepEqual(tbl.Keys(), []string{"z", "a", "m"}) {
		t.Fatalf("unexpected order after update: %v", tbl.Keys())
	}
	if !tbl.Delete("a") {
		t.Fatal("expected Delete true")
	}
	if tbl.Delete("a") {
		t.Fatal("expected second Delete false")
	}
	if !reflect.DeepEqual(tbl.Keys(), []string{"z", "m"}) {
		t.Fatalf("unexpected order after delete: %v", tbl.Keys())
	}
	v, ok := tbl.Get("m")
	if !ok || v.(IntegerValue) != 3 {
		t.Fatalf("index corrupted after delete: %v %v", v, ok)
	}
}

func TestTypedDecodeSerdeRulesAndMarshalRoundTrip(t *testing.T) {
	type Apple struct {
		DevelopmentTeam      string            `toml:"development-team"`
		NoDefaultFeatures    bool              `toml:"ios-no-default-features,default"`
		Features             []string          `toml:"ios-features,omitempty"`
		PlistPairs           map[string]string `toml:"plist-pairs,omitempty"`
		ExportOptionsPlist   *string           `toml:"export-options-plist-path"`
		UseLegacyBuildSystem bool              `toml:"use-legacy-build-system,default"`
		BundleVersionShort   string            `toml:"bundle-version-short,default"`
	}
	type Config struct {
		Apple Apple `toml:"apple"`
	}

	raw := `
[apple]
development-team = "ABC123"
ios-features = ["metal", "push"]
plist-pairs = { ITSAppUsesNonExemptEncryption = "false" }
`
	cfg := Config{
		Apple: Apple{
			UseLegacyBuildSystem: true,
			BundleVersionShort:   "1.0.0",
		},
	}
	tbl, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := Decode(tbl, &cfg, DecodeOptions{DenyUnknownFields: true}); err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if cfg.Apple.DevelopmentTeam != "ABC123" {
		t.Fatalf("bad team: %q", cfg.Apple.DevelopmentTeam)
	}
	if !cfg.Apple.UseLegacyBuildSystem || cfg.Apple.BundleVersionShort != "1.0.0" {
		t.Fatalf("default fields overwritten: %+v", cfg.Apple)
	}
	if cfg.Apple.ExportOptionsPlist != nil {
		t.Fatalf("optional pointer should stay nil, got %v", cfg.Apple.ExportOptionsPlist)
	}
	if !reflect.DeepEqual(cfg.Apple.Features, []string{"metal", "push"}) {
		t.Fatalf("bad features: %v", cfg.Apple.Features)
	}

	// Wrong type
	tWrong, _ := Parse("[apple]\ndevelopment-team = 1\n")
	var cWrong Config
	if err := Decode(tWrong, &cWrong, DecodeOptions{}); err == nil || !strings.Contains(err.Error(), "invalid type: integer `1`, expected a string") || !strings.Contains(err.Error(), "line 2, column 20") {
		t.Fatalf("expected wrong-type error with source position, got %v", err)
	}

	// Missing required field
	tMiss, _ := Parse("[apple]\n")
	var cMiss Config
	if err := Decode(tMiss, &cMiss, DecodeOptions{}); err == nil || !strings.Contains(err.Error(), "missing field `development-team`") {
		t.Fatalf("expected missing field error, got %v", err)
	}

	// Unknown field rejected when DenyUnknownFields is true
	tUnk, _ := Parse("[apple]\ndevelopment-team = \"X\"\nextra = 1\n")
	var cUnk Config
	if err := Decode(tUnk, &cUnk, DecodeOptions{DenyUnknownFields: true}); err == nil || !strings.Contains(err.Error(), "unknown field `extra`") {
		t.Fatalf("expected unknown field error, got %v", err)
	}
	// Allowed when false
	if err := Decode(tUnk, &cUnk, DecodeOptions{DenyUnknownFields: false}); err != nil {
		t.Fatalf("expected unknown field allowed, got %v", err)
	}

	// Marshal round-trip
	out, err := Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var cfg2 Config
	if err := Unmarshal(out, &cfg2); err != nil {
		t.Fatalf("Unmarshal round-trip failed: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(cfg, cfg2) {
		t.Fatalf("round-trip mismatch:\n  got:  %+v\n  want: %+v\n  toml:\n%s", cfg2, cfg, out)
	}
}

func TestReview170BlockersAndSurvivingMutations(t *testing.T) {
	// 4. Triple-quote runs inside multiline basic strings must be escaped so round-trip loses nothing.
	for _, src := range []string{
		"x = \"\\n\\\"\\\"\\\"#lost\\r\"\n",
		"x = \"\\n\\\"\\\"\\\"\\u0001\"\n",
		"x = \"\\n\\\"\\\"\\\"\\r\"\n",
	} {
		tbl, err := Parse(src)
		if err != nil {
			t.Fatalf("Parse(%q) failed: %v", src, err)
		}
		out, err := MarshalTable(tbl)
		if err != nil {
			t.Fatalf("MarshalTable failed: %v", err)
		}
		if strings.Contains(out, `"""#`) {
			t.Fatalf("unescaped triple-quote run in output for %q:\n%s", src, out)
		}
		rt, err := Parse(out)
		if err != nil {
			t.Fatalf("round-trip Parse failed for %q -> %q: %v", src, out, err)
		}
		want, _ := tbl.Get("x")
		got, _ := rt.Get("x")
		if got != want {
			t.Fatalf("round-trip lost text: got=%q want=%q\nout=%s", got, want, out)
		}
	}

	// 5. Recursion limit 80 enforced for arrays, inline tables, and dotted keys.
	if _, err := Parse("x=" + strings.Repeat("[", 80) + "1" + strings.Repeat("]", 80)); err != nil {
		t.Fatalf("depth 80 array should succeed, got %v", err)
	}
	if _, err := Parse("x=" + strings.Repeat("[", 81) + "1" + strings.Repeat("]", 81)); err == nil {
		t.Fatalf("depth 81 array should fail with recursion limit")
	}
	if _, err := Parse(strings.Repeat("a.", 80) + "a=1"); err == nil {
		t.Fatalf("80-segment dotted key prefix should fail with recursion limit")
	}
	if _, err := Parse(strings.Repeat("{a=", 81) + "1" + strings.Repeat("}", 81)); err == nil {
		t.Fatalf("depth 81 inline table should fail with recursion limit")
	}

	// Linear allocation when serializing deeply nested tables (no quadratic prefix copy).
	root := NewTable()
	cur := root
	for i := 0; i < 60; i++ {
		next := NewTable()
		cur.Set("k", next)
		cur = next
	}
	cur.Set("v", IntegerValue(1))
	out, err := MarshalTable(root)
	if err != nil || !strings.Contains(out, "v = 1") {
		t.Fatalf("MarshalTable deep failed: %v", err)
	}

	// 6. Float overflow rejected; leading zero float rejected; -nan sign bit preserved on parse.
	for _, bad := range []string{"x=1e400", "x=-1e400", "x=01.5", "x=00.0"} {
		if _, err := Parse(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
	// Exact byte parity for newline followed by three double quotes (kills maxSeqDQ <= 3 mutation).
	// Rust toml_writer skips as_ml_basic_pretty when maxSeqDQ > 2 and falls through to as_ml_literal.
	for _, tc := range []struct{ in, want string }{
		{"x = \"\\n\\\"\\\"\\\"\"\n", "x = '''\n\n\"\"\"'''\n"},
		{"x = \"a\\\"\\\"\\\"\\n\"\n", "x = '''\na\"\"\"\n'''\n"},
		{"x = \"\\n\\\"\\\"\\\"#\"\n", "x = '''\n\n\"\"\"#'''\n"},
	} {
		tb, err := Parse(tc.in)
		if err != nil {
			t.Fatalf("Parse(%q) failed: %v", tc.in, err)
		}
		got, err := MarshalTable(tb)
		if err != nil || got != tc.want {
			t.Fatalf("MarshalTable(%q) = %q (%v), want %q", tc.in, got, err, tc.want)
		}
	}
	// Float shortest-decimal tie-breaking matches Rust core::num::flt2dec (half away from zero).
	for _, tc := range []struct{ in, want string }{
		{"x=1000000000000000.25", "x = 1000000000000000.3\n"},
		{"x=-1000000000000000.25", "x = -1000000000000000.3\n"},
		{"x=1000000000000000.75", "x = 1000000000000000.8\n"},
		{"x=123456789012345.125", "x = 123456789012345.13\n"},
		{"x=-123456789012345.125", "x = -123456789012345.13\n"},
	} {
		tb, err := Parse(tc.in)
		if err != nil {
			t.Fatalf("Parse(%q) failed: %v", tc.in, err)
		}
		got, err := MarshalTable(tb)
		if err != nil || got != tc.want {
			t.Fatalf("MarshalTable(%q) = %q (%v), want %q", tc.in, got, err, tc.want)
		}
	}
	tnan, err := Parse("x=-nan")
	if err != nil {
		t.Fatal(err)
	}
	nv, _ := tnan.Get("x")
	bits := math.Float64bits(float64(nv.(FloatValue)))
	if bits>>63 != 1 {
		t.Fatalf("expected negative NaN sign bit preserved, got bits=%#x", bits)
	}
	if outNan, err := MarshalTable(tnan); err != nil || outNan != "x = nan\n" {
		t.Fatalf("expected serialized NaN normalized to 'x = nan\\n', got %q (%v)", outNan, err)
	}

	// 7. Named string map key, decoding into toml.Value, negative integer into uint64, source-order errors.
	type myKey string
	var namedMap struct {
		M map[myKey]string `toml:"m"`
	}
	if err := Unmarshal("[m]\na = \"ok\"\n", &namedMap); err != nil || namedMap.M["a"] != "ok" {
		t.Fatalf("named string map key failed: %+v err=%v", namedMap, err)
	}
	var anyVal Value
	if err := Unmarshal("k = 42\n", &anyVal); err != nil {
		t.Fatalf("decode into toml.Value failed: %v", err)
	}
	if tbl, ok := anyVal.(*Table); !ok || tbl.Len() != 1 {
		t.Fatalf("expected *Table in toml.Value, got %T", anyVal)
	}
	var negU struct {
		U uint64 `toml:"u"`
	}
	if err := Unmarshal("u = -1\n", &negU); err == nil || !strings.Contains(err.Error(), "expected u64") {
		t.Fatalf("expected u64 negative rejection, got %v", err)
	}
	// Source-order validation: unknown field `z` reported before missing field `a`.
	type typed struct {
		A string  `toml:"a"`
		B *bool   `toml:"b"`
		C []int32 `toml:"c,default"`
	}
	tz, _ := Parse("z=1\n")
	var tv typed
	if err := Decode(tz, &tv, DecodeOptions{DenyUnknownFields: true}); err == nil || !strings.Contains(err.Error(), "unknown field `z`, expected one of `a`, `b`, `c`") {
		t.Fatalf("expected unknown field `z` first, got %v", err)
	}
	// Exact i32 type error message with line/col.
	tc, _ := Parse("a=\"q\"\nc=[3.0]\n")
	if err := Decode(tc, &tv, DecodeOptions{DenyUnknownFields: true}); err == nil || !strings.Contains(err.Error(), "expected i32") || !strings.Contains(err.Error(), "line 2, column 4") {
		t.Fatalf("expected exact i32 type error with span, got %v", err)
	}
}

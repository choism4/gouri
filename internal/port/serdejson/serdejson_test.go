// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package serdejson

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

func checkText(t *testing.T, v any, want string) {
	t.Helper()
	if got, err := Marshal(v); err != nil || got != want {
		t.Fatalf("Marshal got %q, %v, want %q", got, err, want)
	}
}

type storeDecimal struct{ calls *int }

func (d *storeDecimal) MarshalJSON() ([]byte, error) {
	*d.calls++
	return []byte(`{"name":"custom","price":1.00}`), nil
}

func TestValueFromGo(t *testing.T) {
	f := Features{}
	raw := json.RawMessage(`{"z":2,"a":3}`)
	input := []any{1.0, math.Copysign(0, -1), 0.9999999999999999, float32(1.9), math.Inf(1), math.NaN(), raw}
	for _, tt := range []struct {
		precision bool
		want      string
	}{
		{false, `[1.0,-0.0,0.9999999999999999,1.899999976158142,null,null,{"a":3,"z":2}]`},
		{true, `[1.0,-0.0,0.9999999999999999,1.9,null,null,{"z":2,"a":3}]`},
	} {
		f.ArbitraryPrecision, f.PreserveOrder = tt.precision, tt.precision
		got, err := f.ValueFromGo(input)
		if err != nil {
			t.Fatal(err)
		}
		checkText(t, got, tt.want)
	}
	// Plain serialization still uses f32 and represents bytes as a sequence.
	checkText(t, []any{float32(1.9), []byte{1, 2}}, `[1.9,[1,2]]`)
}

func TestValueFromGoCodecs(t *testing.T) {
	var calls int
	type settings struct {
		Data      []byte         `json:"data"`
		Missing   []int          `json:"missing"`
		Overrides []storeDecimal `json:"overrides"`
		Hidden    string         `json:"-"`
	}
	cfg := settings{Data: []byte{1, 2}, Overrides: []storeDecimal{{&calls}}, Hidden: "x"}
	got, err := Features{}.ValueFromGo(cfg)
	if err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	checkText(t, got, `{"data":"AQI=","missing":null,"overrides":[{"name":"custom","price":1.0}]}`)
	type embedded struct {
		X int `json:"x"`
	}
	for _, value := range []any{
		struct {
			embedded
			Y int `json:"y,string"`
		}{embedded{3}, 4},
		map[int]string{1: "a", 22: "b"},
		[]byte(nil), json.RawMessage(nil), json.Number(""),
	} {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Features{}.ValueFromGo(value)
		if err != nil {
			t.Fatal(err)
		}
		checkText(t, got, string(raw))
	}
	cycle := map[string]any{}
	cycle["x"] = cycle
	for _, value := range []any{cycle, make(chan int), json.RawMessage(`{`)} {
		if _, err := (Features{}).ValueFromGo(value); err == nil {
			t.Errorf("accepted %T", value)
		}
	}
}

func TestBufferedAndIgnored(t *testing.T) {
	field := Field{Name: "a"}
	deep := strings.Repeat("[", 127) + strings.Repeat("]", 127)
	if _, err := Parse([]byte(deep)); err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{"2e999", `"\ud800"`, deep, strings.Repeat("[", 11000) + strings.Repeat("]", 11000)} {
		data := []byte(`{"a":"ok","x":` + x + `}`)
		if _, err := DecodeStruct(data, field); err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(data); err == nil {
			t.Fatalf("buffered %q", x)
		}
	}
	for _, x := range []string{"01", "1.", "1e-", "true false", "[1,]", `"\u00gg"`, `{"a" 1}`} {
		if _, err := DecodeStruct([]byte(`{"a":"ok","x":`+x+`}`), field); err == nil {
			t.Fatal(x)
		}
	}
	if ValidateIgnoreOverflow([]byte("[2e999]")) != nil || ValidateIgnoreOverflow([]byte(`"\udfff"`)) == nil {
		t.Fatal("overflow validation")
	}
	for _, x := range []string{`"\udfff"`, `"\ud800\u0000"`, "\xff", "null false", "-1e999", "[0,]"} {
		if _, err := Parse([]byte(x)); err == nil {
			t.Fatal(x)
		}
	}
	v, err := Parse([]byte(`{"z":0,"\u0061":-0,"a":"\ud800\udc00"}`))
	if err != nil {
		t.Fatal(err)
	}
	checkText(t, v, `{"z":0,"a":-0.0,"a":"𐀀"}`)
	checkText(t, Generic(v), `{"a":"𐀀","z":0}`)
}

// Cases compared with serde_json 1.0.154 and serde derive.
func TestVariantVisitors(t *testing.T) {
	variants := map[string][]Field{"Any": nil, "Window": {{Name: "label", Aliases: []string{"name"}}}}
	for text, want := range map[string]bool{
		`["Any"]`: true, `["Any",0]`: false, `["Window","x"]`: true, `["Window"]`: false,
		`{"kind":"Any","label":1,"label":2}`:             true,
		`{"kind":"Window","name":"x","x":1,"x":2}`:       true,
		`{"kind":"Window","name":"x","label":"x"}`:       false,
		`{"kind":"Any","k\u0069nd":"Any"}`:               false,
		`{"label":"x","l\u0061bel":"x","kind":"Window"}`: false,
	} {
		v, err := Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = Tagged(v, "kind", variants)
		if (err == nil) != want {
			t.Errorf("%s got %v", text, err)
		}
	}
	a := func(v any) (map[string]any, error) { return VariantFields(v, Field{Name: "a"}) }
	b := func(v any) (map[string]any, error) { return VariantFields(v, Field{Name: "b"}) }
	v, _ := Parse([]byte(`{"a":1,"a":2,"b":3}`))
	m, err := Untagged(v, a, b)
	if err != nil || m["b"] != int64(3) {
		t.Fatal(m, err)
	}
	seq := []any{true}
	if _, err := Untagged(seq, a, b); err == nil {
		t.Fatal("untagged named variant accepted sequence")
	}
	if _, err := Struct(seq, Field{Name: "a"}, Field{Name: "b", Default: true}); err != nil {
		t.Fatal(err)
	}
}

func TestText(t *testing.T) {
	type Key string
	type Num int
	checkText(t, map[Key]any{"z": []byte{1, 255}, "a": map[Num]bool{10: false, 2: true}}, `{"a":{"2":true,"10":false},"z":[1,255]}`)
	checkText(t, []any{json.Number("18446744073709551615"), json.Number("-9223372036854775809"), json.Number("-0"), math.Inf(1), math.NaN()}, `[18446744073709551615,-9.223372036854776e+18,-0.0,null,null]`)
	checkText(t, []float32{1e-7, 1e-6, 1e12, 1e13, math.SmallestNonzeroFloat32}, `[1e-7,0.000001,1000000000000.0,1e+13,1e-45]`)
	checkText(t, []float64{1e-6, 1e-5, 1e15, 1e16, math.SmallestNonzeroFloat64}, `[1e-6,0.00001,1000000000000000.0,1e+16,5e-324]`)
	checkText(t, json.RawMessage(`"\u003c\u003e\u0026\u2028\u2029\n\u000b"`), "\"<>&\u2028\u2029\\n\\u000b\"")
	for _, s := range []string{" 1", "null", "2e999", "01", "[]"} {
		if _, err := Marshal(json.Number(s)); err == nil {
			t.Fatal(s)
		}
	}
}

func TestCycles(t *testing.T) {
	type Node struct{ Next *Node }
	n := &Node{}
	n.Next = n
	a := make([]any, 1)
	a[0] = a
	m := map[string]any{}
	m["self"] = m
	for _, v := range []any{a, n, m} {
		if _, err := Marshal(v); err == nil {
			t.Fatal("accepted cycle")
		}
	}
	n.Next = nil
	checkText(t, []*Node{n, n}, `[{"Next":null},{"Next":null}]`)
}

func TestReaderPositions(t *testing.T) {
	for input, want := range map[string]string{
		"":                        "EOF while parsing a value at line 1 column 0",
		"[":                       "EOF while parsing a list at line 1 column 1",
		"[1,]":                    "trailing comma at line 1 column 4",
		"[0, 1e400]":              "number out of range at line 1 column 9",
		"\n  [\"abc\",\n   truX]": "expected ident at line 3 column 7",
		`"\ud800"`:                "unexpected end of hex escape at line 1 column 8",
		`"\udc00"`:                "lone leading surrogate in hex escape at line 1 column 7",
		`"\ud800\u0041"`:          "lone leading surrogate in hex escape at line 1 column 13",
		strings.Repeat("[", 128) + "0" + strings.Repeat("]", 128): "recursion limit exceeded at line 1 column 128",
	} {
		if _, err := Parse([]byte(input)); err == nil || err.Error() != want {
			t.Errorf("%q got %v, want %s", input, err, want)
		}
	}
}

func TestDirectStruct(t *testing.T) {
	fields := []Field{{Name: "name", Aliases: []string{"a"}}, {Name: "flag", Default: true}, {Name: "opt", Optional: true}}
	for input, want := range map[string]string{
		`["x",true]`:                "invalid length 2, expected struct Plain with 3 elements at line 1 column 10",
		`["x"]`:                     "invalid length 2, expected struct Plain with 3 elements at line 1 column 5",
		`{}`:                        "missing field `name` at line 1 column 2",
		`{"name":"x","name":1e999}`: "duplicate field `name` at line 1 column 18",
		`{"name":"x","a":}`:         "duplicate field `name` at line 1 column 15",
	} {
		if _, err := DecodeNamedStruct([]byte(input), "Plain", fields...); err == nil || err.Error() != want {
			t.Errorf("%q got %v, want %s", input, err, want)
		}
	}
	for _, input := range []string{`{"name":"x"}`, `["x",true,null]`, "{\"name\":\"x\",\"x\":\"\xff\"}"} {
		if _, err := DecodeStruct([]byte(input), fields...); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []string{"{\"name\":\"\xff\"}", "{\"\xff\":true}", `{"name":"x","x":"\u000g"}`} {
		if _, err := DecodeStruct([]byte(input), fields...); err == nil {
			t.Fatal("accepted invalid field")
		}
	}
	obj := &Object{Pairs: []Pair{{Key: "x"}}}
	if _, err := MatchFields(obj, nil, "`secs`, `nanos`", true); err == nil || err.Error() != "unknown field `x`, expected `secs` or `nanos`" {
		t.Fatal(err)
	}
	if _, err := MatchFields(obj, map[string]string{"name": "name"}, "`name`", true); err == nil || err.Error() != "unknown field `x`, expected `name`" {
		t.Fatal(err)
	}
}

func TestAmbiguousDeclarations(t *testing.T) {
	a := Field{Name: "x", Optional: true}
	b := Field{Name: "y", Aliases: []string{"x"}, Optional: true}
	for _, fields := range [][]Field{{a, b}, {b, a}, {a, a}} {
		if _, err := DecodeStruct([]byte(`{"x":2}`), fields...); err == nil {
			t.Fatal("ambiguous names")
		}
		if _, err := Struct(&Object{}, fields...); err == nil {
			t.Fatal("ambiguous aliases")
		}
	}
	if _, _, err := Tagged([]any{"v"}, "x", map[string][]Field{"v": {b}}); err == nil {
		t.Fatal("field overlaps tag")
	}
	for _, tag := range []reflect.StructTag{`json:"x"`, `json:"x,omitempty"`, `json:"y,flatten"`, `json:"a,string"`, `json:"y,omitempty,omitempty"`} {
		typ := reflect.StructOf([]reflect.StructField{{Name: "A", Type: reflect.TypeFor[int](), Tag: `json:"x"`}, {Name: "B", Type: reflect.TypeFor[int](), Tag: tag}})
		if text, err := Marshal(reflect.Zero(typ).Interface()); err == nil || text != "" {
			t.Fatalf("accepted %s", tag)
		}
	}
	checkText(t, &Object{Pairs: []Pair{{Key: "x", Val: 1}, {Key: "x", Val: 2}}}, `{"x":1,"x":2}`)
}

func TestStructSyntaxDiagnostics(t *testing.T) {
	for input, want := range map[string]string{
		`{"zz":[1}`:             "expected `,` or `]` at line 1 column 9",
		`{"zz":{""}}`:           "expected `:` at line 1 column 10",
		`{"x":1,"x"   :2}`:      "duplicate field `x` at line 1 column 13",
		"{\"x\":1,\"x\"\n  :2}": "duplicate field `x` at line 2 column 2",
		`{"x":1,`:               "EOF while parsing a value at line 1 column 7",
	} {
		if _, err := DecodeStruct([]byte(input), Field{Name: "x"}); err == nil || err.Error() != want {
			t.Errorf("%q got %v, want %s", input, err, want)
		}
	}
}
func TestSelectedChildren(t *testing.T) {
	leaf := &Selection{Fields: []Field{{Name: "v"}}}
	selection := &Selection{Fields: []Field{{Name: "child", Aliases: []string{"c"}}}, Member: func(key string) *Selection {
		if key != "child" {
			t.Fatalf("wrong canonical key %s", key)
		}
		return leaf
	}}
	for _, s := range []string{`{"c":{"v":1,"ignored":2e999}}`, `{"child":{"v":2,"ignored":"\ud800"}}`} {
		if _, err := ParseSelected([]byte(s), selection); err != nil {
			t.Fatal(err)
		}
		if _, err := Parse([]byte(s)); err == nil {
			t.Fatal("buffered parse skipped a member")
		}
	}
	if _, err := ParseSelected([]byte(`{"c":{"v":0,"v":1e999}}`), selection); err == nil || !strings.Contains(err.Error(), "duplicate field") {
		t.Fatal(err)
	}
}

func TestStringWordBytes(t *testing.T) {
	for _, fill := range []uint64{0x2020202020202020, 0x7f7f7f7f7f7f7f7f, 0x6161616161616161} {
		for pos := range 8 {
			for c := range 256 {
				w := fill&^(uint64(255)<<(8*pos)) | (uint64(c) << (8 * pos))
				want := c >= 0x20 && c < 0x80 && c != '"' && c != '\\'
				if plainStringWord(w) != want {
					t.Fatalf("%016x: expected plain=%v", w, want)
				}
			}
		}
	}
}

func TestLongAndEscapedStrings(t *testing.T) {
	for _, s := range []string{"", "a", "한글", strings.Repeat("a", 1<<20), strings.Repeat("공백 😁 ", 8192)} {
		for _, esc := range []string{"", "\n\\\t\"", "\x00😄"} {
			want := s + esc + s
			data, _ := json.Marshal(want)
			got, err := Parse(data)
			if err != nil || got != want {
				t.Fatalf("round trip of %d bytes: %v", len(want), err)
			}
			clear(data)
			if got != want {
				t.Fatal("string shares the input buffer")
			}
		}
	}
	for input, want := range map[string]string{
		"\"한a\xff\"":      "invalid unicode code point at line 1 column 6",
		"\n\"a\\n뻐\xff\"": "invalid unicode code point at line 2 column 8",
		"\"x\\ttext":      "EOF while parsing a string at line 1 column 8",
		"\"ab\n\"":        "control character (\\u0000-\\u001F) found while parsing a string at line 1 column 4",
	} {
		if _, err := Parse([]byte(input)); err == nil || err.Error() != want {
			t.Errorf("%q got %v, want %q", input, err, want)
		}
	}
}

func TestEscapedStringRuns(t *testing.T) {
	values := []string{strings.Repeat("a\n", 1<<15), strings.Repeat("경로/ab\\c\"", 8192), strings.Repeat("x", 65533) + "\n\t\b", "short\"key"}
	raw, _ := json.Marshal(values)
	got, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	clear(raw)
	for i, want := range values {
		if got.([]any)[i] != want {
			t.Fatalf("value %d (%d bytes) changed", i, len(want))
		}
	}
	for _, suffix := range []string{`\uDC00"`, `\`, "\n", `\y`} {
		data := []byte(`"` + strings.Repeat(`line\n`, 8192) + suffix)
		_, err := Parse(data)
		if e := Validate(data); err == nil || e == nil || err.Error() != e.Error() {
			t.Errorf("trailing %q: %v / %v", suffix, err, e)
		}
	}
}

func BenchmarkStringValue(b *testing.B) {
	for _, tc := range []struct{ name, body string }{
		{"short", "hello"},
		{"plain", strings.Repeat("a", 1<<20)},
		{"unicode", strings.Repeat("한글🍎", 10000)},
		{"escaped", strings.Repeat("test\n", 10000)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			body, _ := json.Marshal(tc.body)
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := Parse(body); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestValidateMatchesParse(t *testing.T) {
	for _, doc := range []string{
		`{"one":"\uD83D\uDE03","one":"\u0000","json":[false,null,true,0e999,-0,18446744073709551616]}`,
		`["\ud800"]`, `{"a":3.3e999}`, `"a\nb\u12"`, "\"a\xff\"",
		`{"a":1,"a":2}`, strings.Repeat("[", 128) + strings.Repeat("]", 128),
		`{"a":1} extra`, `[1e999,]`, `["\uD800\u0061"]`,
	} {
		data := []byte(doc)
		_, parseErr := Parse(data)
		err := Validate(data)
		if (err == nil) != (parseErr == nil) || err != nil && err.Error() != parseErr.Error() {
			t.Errorf("%s: validated with %v, parsed with %v", doc, err, parseErr)
		}
	}
	if err := ValidateIgnoreOverflow([]byte(`{"n":3.3e999}`)); err != nil {
		t.Fatal(err)
	}
	if err := ValidateIgnoreOverflow([]byte(`{"n":3.3e999,"s":"\uDC00"}`)); err == nil {
		t.Fatal("unchecked surrogate")
	}
}

func BenchmarkValidateInvoke(b *testing.B) {
	body := []byte(`{"value":"` + strings.Repeat("x", 1<<20) + `"}`)
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		if err := Validate(body); err != nil {
			b.Fatal(err)
		}
	}
}

func TestQuotedResponseBytes(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{"", "\"\""},
		{"\"\\\t\r\n\b\f\x00\x1f", `"\"\\\t\r\n\b\f\u0000\u001f"`},
		{"<>&\u2028\u2029", "\"<>&\u2028\u2029\""},
		{"앞\xff\xfe뒤", `"앞��뒤"`},
		{"\ufffd", `"�"`},
		{`literal \u1234`, `"literal \\u1234"`},
	} {
		if got := string(QuoteBytes(tc.value)); got != tc.want || Quote(tc.value) != got {
			t.Errorf("%q: got %q, want %q", tc.value, got, tc.want)
		}
	}
	check := func(v string) {
		t.Helper()
		b := QuoteBytes(v)
		var got string
		if err := json.Unmarshal(b, &got); err != nil || got != string([]rune(v)) || string(b) != Quote(v) {
			t.Fatalf("round trip of %d bytes: %v", len(v), err)
		}
	}
	for i := range 16 {
		for c := range 256 {
			check(strings.Repeat("x", i) + string([]byte{byte(c)}) + "y 한글🍎\n\t\\\"")
		}
	}
	for _, s := range []string{"a", "한글🍎", "\\\n\"\t\r", "test\x00", "\xf0\x9f"} {
		check(strings.Repeat(s, 8192))
	}
}

func TestCommandFloatConversion(t *testing.T) {
	// JSON Value::as_f64().to_bits() with serde_json's default features.
	for _, tc := range []struct {
		number string
		bits   uint64
	}{
		{"0.9999999999999999", 0x3ff0000000000000},
		{"1e-25", 0x3abef2d0f5da7dd8},
		{"-1e-25", 0xbabef2d0f5da7dd8},
		{"-0.0", 0x8000000000000000},
		{"-0e99999999999999", 0x8000000000000000},
		{"1.7976931348623157e308", 0x7fefffffffffffff},
		{"5e-324", 1},
		{"-1e-99999999999999", 0x8000000000000000},
		{"18446744073709551616.000001", 0x43f0000000000000},
		{"18446744073709551616", 0x43f0000000000000},
		{"-18446744073709551615", 0xc3f0000000000000},
	} {
		v, err := ParseCommand([]byte(tc.number))
		f, ok := v.(float64)
		if err != nil || !ok || math.Float64bits(f) != tc.bits {
			t.Errorf("%s: got %v (%016x), %v; want %016x", tc.number, v, math.Float64bits(f), err, tc.bits)
		}
	}
	for _, tc := range []struct{ number, location string }{
		{"1e309", "line 1 column 5"},
		{"1e99999999999999999999999", "line 1 column 12"},
		{"[\n  -1e+214748364888888888888]", "line 2 column 16"},
	} {
		for _, read := range []func([]byte) (any, error){ParseCommand, Parse} {
			if _, err := read([]byte(tc.number)); err == nil || err.Error() != "number out of range at "+tc.location {
				t.Errorf("%q: %v", tc.number, err)
			}
		}
	}
	if v, err := Parse([]byte("0.9999999999999999")); err != nil || v != 0.9999999999999999 {
		t.Fatalf("roundtrip %v %v", v, err)
	}
}

func TestRyuExponent(t *testing.T) {
	v := []any{1e19, -1e21, 1e-6, "e+19", json.RawMessage("1e+21")}
	if got, err := MarshalWithRyu(v, true); err != nil || got != `[1e19,-1e21,1e-6,"e+19",1e21]` {
		t.Fatalf("%q, %v", got, err)
	}
}

func TestPrecisionTokensBySourceVersion(t *testing.T) {
	for _, tc := range []struct{ version, exponent, stored string }{
		{"1.0.148", "1e23", "1e-6"},
		{"1.0.149", "1e+23", "1e-6"},
		{"1.0.154", "1e+23", "1e-6"},
		{"1.0.155", "1e+23", "0.000001"},
		{"", "1e+23", "0.000001"},
	} {
		f := Features{}.WithPrecision(true, tc.version)
		in := []byte(`[1E23,1.0000,18446744073709551617,-0,0.000001,1e-9999]`)
		value, err := f.ParseValue(in)
		if err != nil {
			t.Fatal(err)
		}
		want := func(s string) string { return "[" + tc.exponent + ",1.0000,18446744073709551617,0," + s + ",1e-9999]" }
		checkText(t, value, want("0.000001"))
		checkText(t, RevisitValue(value), want(tc.stored))
		checkText(t, value, want("0.000001")) // Revisit cannot change a shared Request.
		got, err := f.Marshal([]any{json.Number("1E23"), json.RawMessage(`{"x":1.0000,"y":1e-9999}`)})
		if err != nil || got != "["+tc.exponent+`,{"x":1.0000,"y":1e-9999}]` {
			t.Fatalf("%s: %s %v", tc.version, got, err)
		}
	}
	f := Features{}.WithPrecision(true, "1.0.157")
	for _, bad := range []string{"", "1e", "01", "1.e1", "1.1.1", "true", "124]", "1 2"} {
		if _, e := f.Marshal(json.Number(bad)); e == nil {
			t.Errorf("accepted number %q", bad)
		}
	}
	if _, e := ParseCommand([]byte("1e999")); e == nil {
		t.Error("default parser accepted overflow")
	}
}

func TestBufferPrecisionContent(t *testing.T) {
	f := Features{}.WithPrecision(true, "1.0.157")
	for _, tc := range []struct{ input, want string }{
		{"0", "0"}, {"-1", "-1"}, {"18446744073709551615", "18446744073709551615"},
		{"18446744073709551616", "u128"}, {"-9223372036854775809", "i128"},
		{"-170141183460469231731687303715884105728", "i128"},
		{"340282366920938463463374607431768211455", "u128"},
		{"340282366920938463463374607431768211456", `{"$serde_json::private::Number":"340282366920938463463374607431768211456"}`},
		{"1e-6", "1e-6"}, {"0.000001", `{"$serde_json::private::Number":"0.000001"}`},
	} {
		v, err := f.Parse([]byte(tc.input))
		if err != nil {
			t.Fatal(err)
		}
		got, err := BufferContent(v)
		if strings.HasSuffix(tc.want, "128") {
			if err == nil || !strings.Contains(err.Error(), "as "+tc.want+", expected any value") {
				t.Errorf("%s: %v", tc.input, err)
			}
		} else if err != nil {
			t.Error(err)
		} else {
			checkText(t, got, tc.want)
		}
		checkText(t, v, tc.input)
	}
}

func TestSelectedVisit(t *testing.T) {
	var order []string
	item := &Selection{Visit: func(v any) error {
		if text, ok := v.(string); ok {
			order = append(order, text)
			return nil
		}
		return errors.New("expected string")
	}}
	pair := &Selection{
		Element: func(i int) *Selection {
			if i >= 2 {
				t.Fatal("read past tuple")
			}
			return item
		},
		MaxElements: 2, Visit: func(any) error { order = append(order, "pair"); return nil },
	}
	if _, err := ParseSelected([]byte(`["a","b"]`), pair); err != nil || strings.Join(order, ",") != "a,b,pair" {
		t.Fatalf("visits %v, error %v", order, err)
	}
	for text, want := range map[string]string{
		`["a","b",bad]`: "trailing characters at line 1 column 10",
		`["a","b", ]`:   "trailing comma at line 1 column 11",
		`["a", {bad]`:   "expected string at line 1 column 6",
		`["a",7,bad]`:   "expected string at line 1 column 6",
	} {
		if _, err := ParseSelected([]byte(text), pair); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", text, err, want)
		}
	}
}

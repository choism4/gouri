// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package serdejson

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func checkText(t *testing.T, v any, want string) {
	t.Helper()
	if got, err := Marshal(v); err != nil || got != want {
		t.Fatalf("Marshal got %q, %v, want %q", got, err, want)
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
	if _, err := Struct(seq, Field{Name: "a"}, Field{Name: "b", Optional: true}); err != nil {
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

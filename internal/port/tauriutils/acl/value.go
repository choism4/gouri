// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/acl/value.rs.
// Missing: From<toml::Value> (pending internal/port/toml), schemars JsonSchema,
// and proc_macro2 ToTokens codegen impl.

package acl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// NumberKind distinguishes integer and floating-point ACL numbers.
type NumberKind uint8

const (
	NumberInt NumberKind = iota + 1
	NumberFloat
)

// Number represents a valid ACL number (i64 or f64).
type Number struct {
	Kind  NumberKind
	Int   int64
	Float float64
}

// NewInt returns an integer Number.
func NewInt(v int64) Number { return Number{Kind: NumberInt, Int: v} }

// NewFloat returns a floating-point Number.
func NewFloat(v float64) Number { return Number{Kind: NumberFloat, Float: v} }

// ValueKind identifies the concrete variant stored in a Value.
type ValueKind uint8

const (
	ValueNull ValueKind = iota
	ValueBool
	ValueNumber
	ValueString
	ValueList
	ValueMap
)

// Value represents all supported ACL values (Null, Bool, Number, String, List, Map).
type Value struct {
	Kind   ValueKind
	Bool   bool
	Number Number
	String string
	List   []Value
	Map    map[string]Value
}

// NullValue returns a Value::Null.
func NullValue() Value { return Value{Kind: ValueNull} }

// BoolValue returns a Value::Bool.
func BoolValue(b bool) Value { return Value{Kind: ValueBool, Bool: b} }

// NumberValue returns a Value::Number.
func NumberValue(n Number) Value { return Value{Kind: ValueNumber, Number: n} }

// StringValue returns a Value::String.
func StringValue(s string) Value { return Value{Kind: ValueString, String: s} }

// ListValue returns a Value::List.
func ListValue(items []Value) Value { return Value{Kind: ValueList, List: items} }

// MapValue returns a Value::Map.
func MapValue(entries map[string]Value) Value { return Value{Kind: ValueMap, Map: entries} }

// Equal reports deep equality between two ACL values, preserving Int vs Float.
func (v Value) Equal(other Value) bool {
	if v.Kind != other.Kind {
		return false
	}
	switch v.Kind {
	case ValueNull:
		return true
	case ValueBool:
		return v.Bool == other.Bool
	case ValueNumber:
		if v.Number.Kind != other.Number.Kind {
			return false
		}
		if v.Number.Kind == NumberInt {
			return v.Number.Int == other.Number.Int
		}
		return v.Number.Float == other.Number.Float
	case ValueString:
		return v.String == other.String
	case ValueList:
		if len(v.List) != len(other.List) {
			return false
		}
		for i := range v.List {
			if !v.List[i].Equal(other.List[i]) {
				return false
			}
		}
		return true
	case ValueMap:
		if len(v.Map) != len(other.Map) {
			return false
		}
		for k, val := range v.Map {
			ov, ok := other.Map[k]
			if !ok || !val.Equal(ov) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// FormatRustFloat formats f matching serde_json/ryu rules (1.0, -0.0, exponents).
func FormatRustFloat(f float64) string {
	return formatRustFloat(f)
}

func formatRustFloat(f float64) string {
	if f == 0 {
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	abs := math.Abs(f)
	if abs >= 1e-4 && abs < 1e16 {
		s := strconv.FormatFloat(f, 'f', -1, 64)
		if !strings.ContainsRune(s, '.') {
			s += ".0"
		}
		return s
	}
	s := strconv.FormatFloat(f, 'e', -1, 64)
	// Match serde_json/ryu exponent style: strip '+' and leading zeros.
	if idx := strings.IndexByte(s, 'e'); idx >= 0 {
		mant, exp := s[:idx], s[idx+1:]
		sign := ""
		if strings.HasPrefix(exp, "-") {
			sign = "-"
			exp = exp[1:]
		} else if strings.HasPrefix(exp, "+") {
			exp = exp[1:]
		}
		exp = strings.TrimLeft(exp, "0")
		if exp == "" {
			exp = "0"
		}
		return mant + "e" + sign + exp
	}
	return s
}

func marshalJSONStringNoEscape(s string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}), nil
}

// MarshalJSON implements json.Marshaler, matching Rust BTreeMap sorted keys,
// serde_json float formatting, unescaped HTML characters, and Int vs Float.
func (v Value) MarshalJSON() ([]byte, error) {
	switch v.Kind {
	case ValueNull:
		return []byte("null"), nil
	case ValueBool:
		if v.Bool {
			return []byte("true"), nil
		}
		return []byte("false"), nil
	case ValueNumber:
		if v.Number.Kind == NumberInt {
			return []byte(strconv.FormatInt(v.Number.Int, 10)), nil
		}
		if math.IsNaN(v.Number.Float) || math.IsInf(v.Number.Float, 0) {
			return nil, fmt.Errorf("ACL float value must be finite")
		}
		return []byte(formatRustFloat(v.Number.Float)), nil
	case ValueString:
		return marshalJSONStringNoEscape(v.String)
	case ValueList:
		var buf bytes.Buffer
		buf.WriteByte('[')
		for i, item := range v.List {
			if i > 0 {
				buf.WriteByte(',')
			}
			b, err := item.MarshalJSON()
			if err != nil {
				return nil, err
			}
			buf.Write(b)
		}
		buf.WriteByte(']')
		return buf.Bytes(), nil
	case ValueMap:
		keys := make([]string, 0, len(v.Map))
		for k := range v.Map {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var buf bytes.Buffer
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			kb, err := marshalJSONStringNoEscape(k)
			if err != nil {
				return nil, err
			}
			vb, err := v.Map[k].MarshalJSON()
			if err != nil {
				return nil, err
			}
			buf.Write(kb)
			buf.WriteByte(':')
			buf.Write(vb)
		}
		buf.WriteByte('}')
		return buf.Bytes(), nil
	default:
		return nil, fmt.Errorf("unknown ACL value kind %d", v.Kind)
	}
}

// UnmarshalJSON implements json.Unmarshaler using UseNumber so i64 vs f64 matches
// serde_json::Value -> acl::Value (as_i64, else as_u64 as i64, else as_f64).
func (v *Value) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	parsed, err := valueFromDecoded(raw)
	if err != nil {
		return err
	}
	*v = parsed
	return nil
}

func valueFromDecoded(raw any) (Value, error) {
	switch x := raw.(type) {
	case nil:
		return NullValue(), nil
	case bool:
		return BoolValue(x), nil
	case json.Number:
		s := x.String()
		if !bytes.ContainsAny([]byte(s), ".eE") {
			if s == "-0" {
				return NumberValue(NewFloat(math.Copysign(0, -1))), nil
			}
			if i, err := strconv.ParseInt(s, 10, 64); err == nil {
				return NumberValue(NewInt(i)), nil
			}
			if u, err := strconv.ParseUint(s, 10, 64); err == nil {
				return NumberValue(NewInt(int64(u))), nil
			}
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return Value{}, err
		}
		return NumberValue(NewFloat(f)), nil
	case string:
		return StringValue(x), nil
	case []any:
		out := make([]Value, len(x))
		for i, item := range x {
			elem, err := valueFromDecoded(item)
			if err != nil {
				return Value{}, err
			}
			out[i] = elem
		}
		return ListValue(out), nil
	case map[string]any:
		out := make(map[string]Value, len(x))
		for k, item := range x {
			elem, err := valueFromDecoded(item)
			if err != nil {
				return Value{}, err
			}
			out[k] = elem
		}
		return MapValue(out), nil
	default:
		return Value{}, fmt.Errorf("unsupported JSON value type %T", raw)
	}
}

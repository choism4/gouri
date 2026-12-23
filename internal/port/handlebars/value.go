// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/json/value.rs.

package handlebars

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
)

// Value represents a JSON value with preserved object key order (matching
// tauri-cli's serde_json `preserve_order` feature).
type Value interface {
	isValue()
}

// NullValue is JSON null.
type NullValue struct{}

func (NullValue) isValue() {}

// BoolValue is a JSON boolean.
type BoolValue bool

func (BoolValue) isValue() {}

// NumberValue is a JSON number preserving integer vs floating-point formatting.
type NumberValue struct {
	Raw string
	F64 float64
}

func (NumberValue) isValue() {}

// StringValue is a JSON string.
type StringValue string

func (StringValue) isValue() {}

// ArrayValue is a JSON array.
type ArrayValue []Value

func (ArrayValue) isValue() {}

// MapEntry is a single ordered key-value entry in an ObjectValue.
type MapEntry struct {
	Key   string
	Value Value
}

// ObjectValue is a JSON object preserving insertion order.
type ObjectValue struct {
	Entries []MapEntry
}

func (*ObjectValue) isValue() {}

// NewObjectValue returns an empty ordered ObjectValue.
func NewObjectValue() *ObjectValue {
	return &ObjectValue{}
}

// Set inserts or replaces key while preserving existing position.
func (o *ObjectValue) Set(key string, val Value) {
	for i := range o.Entries {
		if o.Entries[i].Key == key {
			o.Entries[i].Value = val
			return
		}
	}
	o.Entries = append(o.Entries, MapEntry{Key: key, Value: val})
}

// Get looks up key in o.
func (o *ObjectValue) Get(key string) (Value, bool) {
	if o == nil {
		return nil, false
	}
	for i := range o.Entries {
		if o.Entries[i].Key == key {
			return o.Entries[i].Value, true
		}
	}
	return nil, false
}

// Len returns the number of entries in o.
func (o *ObjectValue) Len() int {
	if o == nil {
		return 0
	}
	return len(o.Entries)
}

// AsString returns s, true if v is a StringValue.
func AsString(v Value) (string, bool) {
	s, ok := v.(StringValue)
	return string(s), ok
}

// AsBool returns b, true if v is a BoolValue.
func AsBool(v Value) (bool, bool) {
	b, ok := v.(BoolValue)
	return bool(b), ok
}

// AsArray returns arr, true if v is an ArrayValue.
func AsArray(v Value) (ArrayValue, bool) {
	a, ok := v.(ArrayValue)
	return a, ok
}

// AsObject returns obj, true if v is an *ObjectValue.
func AsObject(v Value) (*ObjectValue, bool) {
	o, ok := v.(*ObjectValue)
	return o, ok
}

// Render mirrors JsonRender::render in src/json/value.rs.
func Render(v Value) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case NullValue:
		return ""
	case StringValue:
		return string(x)
	case BoolValue:
		if x {
			return "true"
		}
		return "false"
	case NumberValue:
		if x.Raw != "" {
			return x.Raw
		}
		return strconv.FormatFloat(x.F64, 'g', -1, 64)
	case ArrayValue:
		var buf strings.Builder
		buf.WriteByte('[')
		for i, elem := range x {
			buf.WriteString(Render(elem))
			if i < len(x)-1 {
				buf.WriteString(", ")
			}
		}
		buf.WriteByte(']')
		return buf.String()
	case *ObjectValue:
		return "[object]"
	default:
		return ""
	}
}

// IsTruthy mirrors JsonTruthy::is_truthy in src/json/value.rs.
func IsTruthy(v Value, includeZero bool) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case BoolValue:
		return bool(x)
	case NumberValue:
		f := x.F64
		if math.IsNaN(f) {
			return false
		}
		if includeZero {
			return true
		}
		// Mirror Rust f64::is_normal(): non-zero, finite, non-subnormal.
		return f != 0 && !math.IsInf(f, 0) && math.Abs(f) >= math.Exp2(-1022)
	case NullValue:
		return false
	case StringValue:
		return len(x) > 0
	case ArrayValue:
		return len(x) > 0
	case *ObjectValue:
		return x.Len() > 0
	default:
		return false
	}
}

// ScopedValueKind tags ScopedValue.
type ScopedValueKind int

const (
	ScopedConstant ScopedValueKind = iota
	ScopedDerived
	ScopedContext
	ScopedMissing
)

// ScopedValue mirrors ScopedJson in src/json/value.rs.
type ScopedValue struct {
	Kind        ScopedValueKind
	Val         Value
	ContextPath []string
}

func (s ScopedValue) AsValue() Value {
	if s.Kind == ScopedMissing || s.Val == nil {
		return NullValue{}
	}
	return s.Val
}

func (s ScopedValue) IsMissing() bool {
	return s.Kind == ScopedMissing
}

func (s ScopedValue) Render() string {
	return Render(s.AsValue())
}

// PathAndValue mirrors PathAndJson in src/json/value.rs.
type PathAndValue struct {
	RelativePath string
	HasRelPath   bool
	Scoped       ScopedValue
}

func (p PathAndValue) Value() Value {
	return p.Scoped.AsValue()
}

func (p PathAndValue) ContextPath() ([]string, bool) {
	if p.Scoped.Kind == ScopedContext {
		return p.Scoped.ContextPath, true
	}
	return nil, false
}

func (p PathAndValue) IsValueMissing() bool {
	return p.Scoped.IsMissing()
}

func (p PathAndValue) Render() string {
	return p.Scoped.Render()
}

// ToJSON converts any Go value to a Value, preserving object key order.
// It uses encoding/json (which preserves struct field order and obeys json tags,
// and sorts Go map keys for determinism) and decodes via ParseJSON.
func ToJSON(src any) Value {
	if src == nil {
		return NullValue{}
	}
	if v, ok := src.(Value); ok {
		return v
	}
	if rv := reflect.ValueOf(src); rv.Kind() == reflect.Float64 && math.IsNaN(rv.Float()) {
		return NullValue{}
	} else if rv.Kind() == reflect.Float32 && math.IsNaN(float64(rv.Float())) {
		return NullValue{}
	}
	raw, err := json.Marshal(src)
	if err != nil {
		return NullValue{}
	}
	v, err := ParseJSON(raw)
	if err != nil {
		return NullValue{}
	}
	return v
}

// ParseJSON decodes JSON bytes into Value preserving object key order.
func ParseJSON(data []byte) (Value, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return decodeValue(dec)
}

func decodeValue(dec *json.Decoder) (Value, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	return decodeToken(dec, tok)
}

func decodeToken(dec *json.Decoder, tok json.Token) (Value, error) {
	switch t := tok.(type) {
	case nil:
		return NullValue{}, nil
	case bool:
		return BoolValue(t), nil
	case json.Number:
		s := t.String()
		f, _ := strconv.ParseFloat(s, 64)
		return NumberValue{Raw: s, F64: f}, nil
	case string:
		return StringValue(t), nil
	case json.Delim:
		switch t {
		case '{':
			obj := NewObjectValue()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := kt.(string)
				if !ok {
					return nil, fmt.Errorf("expected string key, got %T", kt)
				}
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				obj.Set(key, val)
			}
			// consume '}'
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return obj, nil
		case '[':
			arr := ArrayValue{}
			for dec.More() {
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, val)
			}
			// consume ']'
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return arr, nil
		}
	}
	return nil, fmt.Errorf("unexpected JSON token %v (%T)", tok, tok)
}

// ParseSerdeJSON decodes a strict serde_json::Value with preserve_order.
func ParseSerdeJSON(data []byte) (Value, error) {
	v, err := serdejson.Parse(data)
	if err != nil {
		return nil, err
	}
	return fromSerde(v), nil
}

// ValidateSerdeJSONIgnoreOverflow checks syntax before typed decoding.
func ValidateSerdeJSONIgnoreOverflow(data []byte) error {
	return serdejson.ValidateIgnoreOverflow(data)
}

func parseSerdeJSON(s string) (Value, error) { return ParseSerdeJSON([]byte(s)) }

func fromSerde(v any) Value {
	switch x := v.(type) {
	case nil:
		return NullValue{}
	case string:
		return StringValue(x)
	case bool:
		return BoolValue(x)
	case int64:
		return NumberValue{Raw: strconv.FormatInt(x, 10), F64: float64(x)}
	case uint64:
		return NumberValue{Raw: strconv.FormatUint(x, 10), F64: float64(x)}
	case float64:
		return NumberValue{Raw: serdejson.Float64(x), F64: x}
	case []any:
		a := make(ArrayValue, len(x))
		for i, item := range x {
			a[i] = fromSerde(item)
		}
		return a
	case *serdejson.Object:
		o := NewObjectValue()
		for _, p := range x.Pairs {
			o.Set(p.Key, fromSerde(p.Val))
		}
		return o
	default:
		panic("unreachable serde_json value")
	}
}

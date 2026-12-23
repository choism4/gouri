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
	"unicode/utf16"
	"unicode/utf8"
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

// formatSerdeJSONFloat formats a finite float64 matching Rust serde_json (ryu/zmij):
// scientific notation when exponent < -5 or exponent >= 16, ".0" suffix for
// integral values in fixed notation, and unpadded exponent digits (e.g. "1e-6", "1e+20").
func formatSerdeJSONFloat(f float64) string {
	neg := math.Signbit(f)
	if f == 0 {
		if neg {
			return "-0.0"
		}
		return "0.0"
	}
	s := strconv.FormatFloat(math.Abs(f), 'e', -1, 64)
	eIdx := strings.IndexByte(s, 'e')
	mant := s[:eIdx]
	exp, _ := strconv.Atoi(s[eIdx+1:])
	// Strip decimal point from mantissa to get significant digits.
	var digits string
	if len(mant) > 1 && mant[1] == '.' {
		digits = mant[:1] + mant[2:]
	} else {
		digits = mant
	}

	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	if exp < -5 || exp >= 16 {
		b.WriteByte(digits[0])
		if len(digits) > 1 {
			b.WriteByte('.')
			b.WriteString(digits[1:])
		}
		b.WriteByte('e')
		if exp >= 0 {
			b.WriteByte('+')
			b.WriteString(strconv.Itoa(exp))
		} else {
			b.WriteString(strconv.Itoa(exp))
		}
		return b.String()
	}
	// Fixed-point notation.
	dp := exp + 1
	if dp <= 0 {
		b.WriteString("0.")
		for i := 0; i < -dp; i++ {
			b.WriteByte('0')
		}
		b.WriteString(digits)
	} else if dp >= len(digits) {
		b.WriteString(digits)
		for i := 0; i < dp-len(digits); i++ {
			b.WriteByte('0')
		}
		b.WriteString(".0")
	} else {
		b.WriteString(digits[:dp])
		b.WriteByte('.')
		b.WriteString(digits[dp:])
	}
	return b.String()
}

// ParseSerdeJSON parses JSON bytes strictly following serde_json::from_str rules:
// rejects invalid UTF-8, raw control chars (< 0x20), unknown escapes, lone UTF-16
// surrogates, leading zeros, trailing decimal points, overflowing floats (e.g. 2e999),
// trailing/leading commas, and trailing data.
func ParseSerdeJSON(data []byte) (Value, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("invalid UTF-8 in JSON")
	}
	return parseSerdeJSON(string(data))
}

// ValidateSerdeJSONIgnoreOverflow validates JSON bytes strictly following
// serde_json::from_str::<T> rules for serde derive structs where unknown fields
// are skipped with IgnoredAny (accepts syntactically valid overflowing floats
// such as 2e999 while still rejecting invalid UTF-8, raw control chars, unknown
// escapes, lone UTF-16 surrogates, leading zeros, trailing commas, and trailing data).
func ValidateSerdeJSONIgnoreOverflow(data []byte) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("invalid UTF-8 in JSON")
	}
	p := &serdeJSONParser{s: string(data), remainingDepth: 128, allowLargeFloat: true}
	p.skipWS()
	if _, err := p.parseValue(); err != nil {
		return err
	}
	p.skipWS()
	if p.pos != len(p.s) {
		return fmt.Errorf("trailing characters at %d", p.pos)
	}
	return nil
}

// parseSerdeJSON parses a JSON literal strictly following serde_json::from_str rules:
// rejects raw control chars (< 0x20), unknown escapes, lone UTF-16 surrogates,
// leading zeros, trailing decimal points, overflowing floats (e.g. 1E400), and
// trailing/leading commas; normalizes numbers identically to serde_json::Value::Number.
func parseSerdeJSON(s string) (Value, error) {
	p := &serdeJSONParser{s: s, remainingDepth: 128}
	p.skipWS()
	v, err := p.parseValue()
	if err != nil {
		return nil, err
	}
	p.skipWS()
	if p.pos != len(p.s) {
		return nil, fmt.Errorf("trailing characters at %d", p.pos)
	}
	return v, nil
}

type serdeJSONParser struct {
	s               string
	pos             int
	remainingDepth  int
	allowLargeFloat bool
}

func (p *serdeJSONParser) skipWS() {
	for p.pos < len(p.s) {
		switch p.s[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *serdeJSONParser) parseValue() (Value, error) {
	p.skipWS()
	if p.pos >= len(p.s) {
		return nil, fmt.Errorf("unexpected EOF")
	}
	switch p.s[p.pos] {
	case '"':
		str, err := p.parseString()
		if err != nil {
			return nil, err
		}
		return StringValue(str), nil
	case '[':
		return p.parseArray()
	case '{':
		return p.parseObject()
	case 't':
		if strings.HasPrefix(p.s[p.pos:], "true") {
			p.pos += 4
			return BoolValue(true), nil
		}
		return nil, fmt.Errorf("invalid literal at %d", p.pos)
	case 'f':
		if strings.HasPrefix(p.s[p.pos:], "false") {
			p.pos += 5
			return BoolValue(false), nil
		}
		return nil, fmt.Errorf("invalid literal at %d", p.pos)
	case 'n':
		if strings.HasPrefix(p.s[p.pos:], "null") {
			p.pos += 4
			return NullValue{}, nil
		}
		return nil, fmt.Errorf("invalid literal at %d", p.pos)
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return p.parseNumber()
	default:
		return nil, fmt.Errorf("unexpected char %q at %d", p.s[p.pos], p.pos)
	}
}

func (p *serdeJSONParser) parseString() (string, error) {
	p.pos++ // skip opening '"'
	var b strings.Builder
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if c == '"' {
			p.pos++
			return b.String(), nil
		}
		if c < 0x20 {
			return "", fmt.Errorf("control character 0x%02x in string", c)
		}
		if c == '\\' {
			p.pos++
			if p.pos >= len(p.s) {
				return "", fmt.Errorf("unterminated escape")
			}
			esc := p.s[p.pos]
			p.pos++
			switch esc {
			case '"', '\\', '/':
				b.WriteByte(esc)
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'u':
				u1, err := p.parseHex4()
				if err != nil {
					return "", err
				}
				if utf16.IsSurrogate(u1) {
					if u1 >= 0xDC00 {
						return "", fmt.Errorf("lone low surrogate \\u%04x", u1)
					}
					if p.pos+2 > len(p.s) || p.s[p.pos] != '\\' || p.s[p.pos+1] != 'u' {
						return "", fmt.Errorf("lone high surrogate \\u%04x", u1)
					}
					p.pos += 2
					u2, err := p.parseHex4()
					if err != nil {
						return "", err
					}
					if u2 < 0xDC00 || u2 > 0xDFFF {
						return "", fmt.Errorf("invalid low surrogate \\u%04x", u2)
					}
					b.WriteRune(utf16.DecodeRune(u1, u2))
				} else {
					b.WriteRune(u1)
				}
			default:
				return "", fmt.Errorf("invalid escape \\%c", esc)
			}
			continue
		}
		r, sz := utf8.DecodeRuneInString(p.s[p.pos:])
		b.WriteRune(r)
		p.pos += sz
	}
	return "", fmt.Errorf("unterminated string")
}

func (p *serdeJSONParser) parseHex4() (rune, error) {
	if p.pos+4 > len(p.s) {
		return 0, fmt.Errorf("truncated \\u escape")
	}
	u, err := strconv.ParseUint(p.s[p.pos:p.pos+4], 16, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid \\u escape %q", p.s[p.pos:p.pos+4])
	}
	p.pos += 4
	return rune(u), nil
}

func (p *serdeJSONParser) parseArray() (ArrayValue, error) {
	p.remainingDepth--
	if p.remainingDepth == 0 {
		return nil, fmt.Errorf("recursion limit exceeded")
	}
	defer func() { p.remainingDepth++ }()
	p.pos++ // skip '['
	p.skipWS()
	arr := ArrayValue{}
	if p.pos < len(p.s) && p.s[p.pos] == ']' {
		p.pos++
		return arr, nil
	}
	for {
		val, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		arr = append(arr, val)
		p.skipWS()
		if p.pos >= len(p.s) {
			return nil, fmt.Errorf("unterminated array")
		}
		if p.s[p.pos] == ']' {
			p.pos++
			return arr, nil
		}
		if p.s[p.pos] != ',' {
			return nil, fmt.Errorf("expected ',' or ']' in array")
		}
		p.pos++
		p.skipWS()
	}
}

func (p *serdeJSONParser) parseObject() (*ObjectValue, error) {
	p.remainingDepth--
	if p.remainingDepth == 0 {
		return nil, fmt.Errorf("recursion limit exceeded")
	}
	defer func() { p.remainingDepth++ }()
	p.pos++ // skip '{'
	p.skipWS()
	obj := NewObjectValue()
	if p.pos < len(p.s) && p.s[p.pos] == '}' {
		p.pos++
		return obj, nil
	}
	for {
		p.skipWS()
		if p.pos >= len(p.s) || p.s[p.pos] != '"' {
			return nil, fmt.Errorf("expected string key in object")
		}
		k, err := p.parseString()
		if err != nil {
			return nil, err
		}
		p.skipWS()
		if p.pos >= len(p.s) || p.s[p.pos] != ':' {
			return nil, fmt.Errorf("expected ':' in object")
		}
		p.pos++
		val, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		obj.Set(k, val)
		p.skipWS()
		if p.pos >= len(p.s) {
			return nil, fmt.Errorf("unterminated object")
		}
		if p.s[p.pos] == '}' {
			p.pos++
			return obj, nil
		}
		if p.s[p.pos] != ',' {
			return nil, fmt.Errorf("expected ',' or '}' in object")
		}
		p.pos++
		p.skipWS()
	}
}

func (p *serdeJSONParser) parseNumber() (NumberValue, error) {
	start := p.pos
	neg := false
	if p.s[p.pos] == '-' {
		neg = true
		p.pos++
		if p.pos >= len(p.s) {
			return NumberValue{}, fmt.Errorf("lone '-'")
		}
	}
	if p.s[p.pos] == '0' {
		p.pos++
		if p.pos < len(p.s) && isASCIIDigit(p.s[p.pos]) {
			return NumberValue{}, fmt.Errorf("leading zero in number")
		}
	} else if p.s[p.pos] >= '1' && p.s[p.pos] <= '9' {
		for p.pos < len(p.s) && isASCIIDigit(p.s[p.pos]) {
			p.pos++
		}
	} else {
		return NumberValue{}, fmt.Errorf("invalid number")
	}

	isFloat := false
	if p.pos < len(p.s) && p.s[p.pos] == '.' {
		isFloat = true
		p.pos++
		dStart := p.pos
		for p.pos < len(p.s) && isASCIIDigit(p.s[p.pos]) {
			p.pos++
		}
		if p.pos == dStart {
			return NumberValue{}, fmt.Errorf("missing fraction digits")
		}
	}
	if p.pos < len(p.s) && (p.s[p.pos] == 'e' || p.s[p.pos] == 'E') {
		isFloat = true
		p.pos++
		if p.pos < len(p.s) && (p.s[p.pos] == '+' || p.s[p.pos] == '-') {
			p.pos++
		}
		eStart := p.pos
		for p.pos < len(p.s) && isASCIIDigit(p.s[p.pos]) {
			p.pos++
		}
		if p.pos == eStart {
			return NumberValue{}, fmt.Errorf("missing exponent digits")
		}
	}

	raw := p.s[start:p.pos]
	// serde_json stores -0 as Float(-0.0), non-negative int in u64, negative int in i64, else finite f64.
	if !isFloat {
		if raw == "-0" {
			return NumberValue{Raw: "-0.0", F64: math.Copysign(0, -1)}, nil
		}
		if !neg {
			if u, err := strconv.ParseUint(raw, 10, 64); err == nil {
				return NumberValue{Raw: strconv.FormatUint(u, 10), F64: float64(u)}, nil
			}
		} else {
			if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
				return NumberValue{Raw: strconv.FormatInt(i, 10), F64: float64(i)}, nil
			}
		}
	}
	f, err := strconv.ParseFloat(raw, 64)
	if math.IsInf(f, 0) || math.IsNaN(f) {
		if p.allowLargeFloat && math.IsInf(f, 0) {
			return NumberValue{Raw: raw, F64: f}, nil
		}
		return NumberValue{}, fmt.Errorf("number out of range: %s", raw)
	}
	if err != nil {
		// strconv.ErrRange with finite subnormal/0 is allowed in serde_json (e.g. 1E-400 -> 0.0).
		if ne, ok := err.(*strconv.NumError); !ok || ne.Err != strconv.ErrRange {
			return NumberValue{}, err
		}
	}
	return NumberValue{Raw: formatSerdeJSONFloat(f), F64: f}, nil
}

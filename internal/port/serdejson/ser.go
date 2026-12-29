// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Go serializer for the subset of serde_json 1.0.154 used by the port.

package serdejson

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Float64 formats a serde_json double. Nonfinite floats serialize as null.
func Float64(f float64) string { return floatText(f, 64) }

// Use the exponent of the shortest decimal, not the widened binary f32.
// For example f32(1e-6) rounds to slightly less than 1e-6 as a double.
func floatText(f float64, bits int) string {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return "null"
	}
	s := strconv.FormatFloat(f, 'e', -1, bits)
	i := strings.IndexByte(s, 'e')
	exp, _ := strconv.Atoi(s[i+1:])
	low, high := -5, 16
	if bits == 32 {
		low, high = -6, 13
	}
	if exp < low || exp >= high {
		if exp >= 0 {
			return s[:i] + "e+" + strconv.Itoa(exp)
		}
		return s[:i] + "e" + strconv.Itoa(exp)
	}
	s = strconv.FormatFloat(f, 'f', -1, bits)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// Quote quotes a Go string without HTML or U+2028/U+2029 escaping.
// Invalid Go UTF-8 is replaced by U+FFFD, as in encoding/json.
func Quote(s string) string {
	first := quotePrefix(s)
	if first == len(s) {
		return `"` + s + `"`
	}
	return string(quoteBytes(s, first))
}

// QuoteBytes returns the JSON string ready for a response body.
func QuoteBytes(s string) []byte {
	return quoteBytes(s, quotePrefix(s))
}

func quotePrefix(s string) int {
	i := 0
	for len(s)-i >= 8 && plainStringWord(binary.NativeEndian.Uint64([]byte(s[i:i+8]))) {
		i += 8
	}
	for i < len(s) {
		c := s[i]
		if c == '"' || c == '\\' || c < 0x20 {
			break
		}
		if c >= utf8.RuneSelf {
			_, size := utf8.DecodeRuneInString(s[i:])
			if size == 1 {
				break
			}
			i += size
		} else {
			i++
		}
	}
	return i
}

func quoteBytes(s string, first int) []byte {
	n := len(s) + 2
	// Escaping frequent newlines and quoted paths can otherwise allocate
	// several large buffers. Rare controls still grow the slice as needed.
	if rest := s[first:]; len(rest) >= 4096 {
		n += strings.Count(rest, `"`) + strings.Count(rest, `\`) + strings.Count(rest, "\n") + strings.Count(rest, "\r") + strings.Count(rest, "\t")
	}
	out := make([]byte, 1, n)
	out[0] = '"'
	start := 0
	const hex = "0123456789abcdef"
	for i := first; i < len(s); {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			if c < utf8.RuneSelf {
				i++
				continue
			}
			_, size := utf8.DecodeRuneInString(s[i:])
			if size > 1 {
				i += size
				continue
			}
			out = append(out, s[start:i]...)
			out = append(out, "\ufffd"...)
		} else {
			out = append(out, s[start:i]...)
			out = append(out, '\\')
			switch c {
			case '"', '\\':
				out = append(out, c)
			case '\b':
				out = append(out, 'b')
			case '\t':
				out = append(out, 't')
			case '\n':
				out = append(out, 'n')
			case '\f':
				out = append(out, 'f')
			case '\r':
				out = append(out, 'r')
			default:
				out = append(out, 'u', '0', '0', hex[c>>4], hex[c&15])
			}
		}
		i++
		start = i
	}
	out = append(out, s[start:]...)
	return append(out, '"')
}

// Marshal serializes exported struct fields in declaration order, maps in
// key order, and byte slices as sequences. JSON names, "-" and omitempty
// are honored. Custom marshalers own their internal recursion. Their JSON
// output is validated and written back without encoding/json escapes.
func Marshal(v any) (string, error) {
	return MarshalWithRyu(v, false)
}

// MarshalWithRyu selects the pre-1.0.147 exponent spelling when the
// source serde_json uses ryu instead of zmij.
func MarshalWithRyu(v any, ryu bool) (string, error) {
	return Features{Ryu: ryu}.Marshal(v)
}

// Marshal keeps arbitrary-precision tokens in raw messages and json.Number
// values. Already typed Go floats use their final precision.
func (f Features) Marshal(v any) (string, error) {
	f.FloatRoundtrip = true
	e := encoder{active: make(map[visit]bool), features: f}
	if err := e.write(reflect.ValueOf(v)); err != nil {
		return "", err
	}
	return e.String(), nil
}

type encoder struct {
	strings.Builder
	active   map[visit]bool
	features Features
	fromGo   bool
}
type visit struct {
	typ     reflect.Type
	address uintptr
	length  int
}

func (e *encoder) write(v reflect.Value) error {
	for v.IsValid() && v.Kind() == reflect.Interface {
		v = v.Elem()
	}
	if !v.IsValid() || (v.Kind() == reflect.Pointer || v.Kind() == reflect.Map) && v.IsNil() {
		e.WriteString("null")
		return nil
	}
	if e.fromGo {
		if handled, err := e.goRepresentation(v); handled {
			return err
		}
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice:
		id := visit{typ: v.Type(), address: v.Pointer()}
		if v.Kind() == reflect.Slice {
			id.length = v.Len()
		}
		if e.active[id] {
			return fmt.Errorf("cycle in %s", v.Type())
		}
		e.active[id] = true
		defer delete(e.active, id)
	}
	switch x := v.Interface().(type) {
	case *Object:
		return e.object(x)
	case Object:
		return e.object(&x)
	case Int128, Uint128, *Int128, *Uint128:
		// serde_json serializes typed integers directly. Re-parsing a
		// MarshalJSON result into a Value here would narrow it to f64.
		e.WriteString(x.(fmt.Stringer).String())
		return nil
	case Number:
		e.WriteString(x.String())
		return nil
	case json.Number:
		if strings.TrimSpace(string(x)) != string(x) {
			return fmt.Errorf("invalid JSON number")
		}
		n, err := e.features.Parse([]byte(x))
		if err != nil {
			return err
		}
		switch n.(type) {
		case int64, uint64, float64, Number:
			return e.write(reflect.ValueOf(n))
		}
		return fmt.Errorf("invalid JSON number")
	case json.Marshaler:
		b, err := x.MarshalJSON()
		if err != nil {
			return err
		}
		tree, err := e.features.Parse(b)
		if err != nil {
			return err
		}
		return e.write(reflect.ValueOf(tree))
	}
	switch v.Kind() {
	case reflect.Pointer:
		return e.write(v.Elem())
	case reflect.Bool:
		e.WriteString(strconv.FormatBool(v.Bool()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		e.WriteString(strconv.FormatInt(v.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		e.WriteString(strconv.FormatUint(v.Uint(), 10))
	case reflect.Float32, reflect.Float64:
		bits := v.Type().Bits()
		// Number::from_f32 widens its input to f64 unless the crate
		// retains a decimal token. Direct serialization still uses f32.
		if e.fromGo && !e.features.ArbitraryPrecision {
			bits = 64
		}
		text := floatText(v.Float(), bits)
		if e.features.Ryu {
			text = strings.Replace(text, "e+", "e", 1)
		}
		e.WriteString(text)
	case reflect.String:
		e.WriteString(Quote(v.String()))
	case reflect.Slice, reflect.Array:
		e.WriteByte('[')
		for i := 0; i < v.Len(); i++ {
			if i > 0 {
				e.WriteByte(',')
			}
			if err := e.write(v.Index(i)); err != nil {
				return err
			}
		}
		e.WriteByte(']')
	case reflect.Map:
		return e.mapping(v)
	case reflect.Struct:
		return e.structure(v)
	default:
		return fmt.Errorf("unsupported JSON type %s", v.Type())
	}
	return nil
}

func (e *encoder) member(i int, name string, value reflect.Value) error {
	if i > 0 {
		e.WriteByte(',')
	}
	e.WriteString(Quote(name))
	e.WriteByte(':')
	return e.write(value)
}

func (e *encoder) object(o *Object) error {
	e.WriteByte('{')
	for i, p := range o.Pairs {
		if err := e.member(i, p.Key, reflect.ValueOf(p.Val)); err != nil {
			return err
		}
	}
	e.WriteByte('}')
	return nil
}

func (e *encoder) mapping(v reflect.Value) error {
	keys := v.MapKeys()
	// Retain the original key values for lookup, including defined string types.
	var less func(i, j int) bool
	switch v.Type().Key().Kind() {
	case reflect.String:
		less = func(i, j int) bool { return keys[i].String() < keys[j].String() }
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		less = func(i, j int) bool { return keys[i].Int() < keys[j].Int() }
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		less = func(i, j int) bool { return keys[i].Uint() < keys[j].Uint() }
	case reflect.Bool:
		less = func(i, j int) bool { return !keys[i].Bool() && keys[j].Bool() }
	default:
		switch v.Type().Key() {
		case reflect.TypeFor[Int128]():
			less = func(i, j int) bool { return keys[i].Interface().(Int128).Cmp(keys[j].Interface().(Int128)) < 0 }
		case reflect.TypeFor[Uint128]():
			less = func(i, j int) bool { return keys[i].Interface().(Uint128).Cmp(keys[j].Interface().(Uint128)) < 0 }
		default:
			return fmt.Errorf("unsupported map key type %s", v.Type().Key())
		}
	}
	sort.Slice(keys, less)
	e.WriteByte('{')
	for i, k := range keys {
		// Converting through fmt.Sprint would call any String method on the key.
		name := k.String()
		switch k.Kind() {
		case reflect.Struct:
			name = k.Interface().(fmt.Stringer).String()
		case reflect.Bool:
			name = strconv.FormatBool(k.Bool())
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			name = strconv.FormatInt(k.Int(), 10)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			name = strconv.FormatUint(k.Uint(), 10)
		}
		if !utf8.ValidString(name) {
			return fmt.Errorf("invalid UTF-8 in map key")
		}
		if err := e.member(i, name, v.MapIndex(k)); err != nil {
			return err
		}
	}
	e.WriteByte('}')
	return nil
}

func (e *encoder) structure(v reflect.Value) error {
	e.WriteByte('{')
	seen := make(map[string]bool)
	count := 0
	for i := 0; i < v.NumField(); i++ {
		field := v.Type().Field(i)
		if !field.IsExported() {
			continue
		}
		name, opts, hasOpts := strings.Cut(field.Tag.Get("json"), ",")
		if hasOpts && (opts != "omitempty" || name == "-") {
			return fmt.Errorf("unsupported json options %q on %s", opts, field.Name)
		}
		if name == "-" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		value := v.Field(i)
		if !utf8.ValidString(name) {
			return fmt.Errorf("invalid UTF-8 in field name")
		}
		if seen[name] {
			return fmt.Errorf("ambiguous field %q", name)
		}
		seen[name] = true
		if opts == "omitempty" && empty(value) {
			continue
		}
		if err := e.member(count, name, value); err != nil {
			return err
		}
		count++
	}
	e.WriteByte('}')
	return nil
}

func empty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Struct:
		return false
	default:
		return v.IsZero()
	}
}

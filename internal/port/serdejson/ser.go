// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Go serializer for the subset of serde_json 1.0.154 used by the port.

package serdejson

import (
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
	var b strings.Builder
	b.WriteByte('"')
	const hex = "0123456789abcdef"
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 32 {
				b.WriteString(`\u00`)
				b.WriteByte(hex[r>>4])
				b.WriteByte(hex[r&15])
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Marshal serializes exported struct fields in declaration order, maps in
// key order, and byte slices as sequences. JSON names, "-" and omitempty
// are honored. Custom marshalers own their internal recursion. Their JSON
// output is validated and written back without encoding/json escapes.
func Marshal(v any) (string, error) {
	e := encoder{active: make(map[visit]bool)}
	if err := e.write(reflect.ValueOf(v)); err != nil {
		return "", err
	}
	return e.String(), nil
}

type encoder struct {
	strings.Builder
	active map[visit]bool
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
	case json.Number:
		if strings.TrimSpace(string(x)) != string(x) {
			return fmt.Errorf("invalid JSON number")
		}
		n, err := Parse([]byte(x))
		if err != nil {
			return err
		}
		switch n.(type) {
		case int64, uint64, float64:
			return e.write(reflect.ValueOf(n))
		}
		return fmt.Errorf("invalid JSON number")
	case json.Marshaler:
		b, err := x.MarshalJSON()
		if err != nil {
			return err
		}
		tree, err := Parse(b)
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
		e.WriteString(floatText(v.Float(), v.Type().Bits()))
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
		return fmt.Errorf("unsupported map key type %s", v.Type().Key())
	}
	sort.Slice(keys, less)
	e.WriteByte('{')
	for i, k := range keys {
		// Converting through fmt.Sprint would call any String method on the key.
		name := k.String()
		switch k.Kind() {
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

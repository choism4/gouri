// Copyright (c) Individual contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from toml 1.0.6+spec-1.1.0 (src/de/deserializer/table.rs,
// src/de/deserializer/value.rs, src/ser/) with Go-only reflection helpers for
// typed struct/map/slice decoding and encoding.
//
// Note: omitted fields in a reused destination struct retain their existing
// values (callers can seed defaults before calling Decode).

package toml

import (
	"fmt"
	"math"
	"reflect"
	"strings"
)

// DecodeOptions configures Decode behavior.
type DecodeOptions struct {
	// DenyUnknownFields mirrors #[serde(deny_unknown_fields)].
	DenyUnknownFields bool
}

// Unmarshal parses TOML data and decodes it into dst (pointer to struct, map,
// *Table, or Value).
func Unmarshal(data string, dst any) error {
	t, err := Parse(data)
	if err != nil {
		return err
	}
	return Decode(t, dst, DecodeOptions{})
}

// Decode decodes a parsed *Table into dst applying serde-style rules:
//   - struct tag `toml:"name[,omitempty][,default]"` or `toml:"-"`
//   - wrong type -> *Error naming the field path
//   - missing field -> error unless pointer (optional), tagged `,default`, or
//     tagged `,omitempty`
//   - unknown field -> error when opts.DenyUnknownFields is true
func Decode(t *Table, dst any, opts DecodeOptions) error {
	if dst == nil {
		return newCustomError("decode target must be a non-nil pointer")
	}
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return newCustomError("decode target must be a non-nil pointer")
	}
	return decodeValue(t, rv.Elem(), opts, nil, t.span, t.span.Start != 0 || t.span.End != 0, t.input)
}

// Marshal encodes a Go struct, map[string]T, or *Table into TOML text.
func Marshal(v any) (string, error) {
	if t, ok := v.(*Table); ok {
		return MarshalTable(t)
	}
	val, err := encodeValue(reflect.ValueOf(v))
	if err != nil {
		return "", err
	}
	t, ok := val.(*Table)
	if !ok {
		return "", newCustomError("top-level TOML value must be a table or struct")
	}
	return MarshalTable(t)
}

type fieldMeta struct {
	index     []int
	name      string
	omitEmpty bool
	hasDef    bool
}

func structFields(rt reflect.Type) []fieldMeta {
	var out []fieldMeta
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("toml")
		if tag == "-" {
			continue
		}
		parts := strings.Split(tag, ",")
		name := parts[0]
		if name == "" {
			name = f.Name
		}
		fm := fieldMeta{index: f.Index, name: name}
		for _, opt := range parts[1:] {
			switch opt {
			case "omitempty":
				fm.omitEmpty = true
			case "default":
				fm.hasDef = true
			}
		}
		out = append(out, fm)
	}
	return out
}

func joinPath(path []string, key string) string {
	if len(path) == 0 {
		return key
	}
	return strings.Join(path, ".") + "." + key
}

func decodeValue(v Value, dst reflect.Value, opts DecodeOptions, path []string, span Span, hasSpan bool, input string) error {
	if !dst.CanSet() {
		return newCustomError("destination value is not settable", path...)
	}
	mkErr := func(msg string) *Error {
		if hasSpan && input != "" {
			return newParseError(input, msg, span.Start, span.End)
		}
		return newCustomError(msg, path...)
	}
	// Handle direct Value / *Table / Datetime targets
	if dst.Type() == reflect.TypeOf((*Value)(nil)).Elem() {
		dst.Set(reflect.ValueOf(v))
		return nil
	}
	if dst.Type() == reflect.TypeOf((*Table)(nil)) {
		t, ok := v.(*Table)
		if !ok {
			return typeErrAt("table", v, path, span, hasSpan, input)
		}
		dst.Set(reflect.ValueOf(t))
		return nil
	}
	if dst.Type() == reflect.TypeOf(Datetime{}) {
		dt, ok := v.(DatetimeValue)
		if !ok {
			return typeErrAt("datetime", v, path, span, hasSpan, input)
		}
		dst.Set(reflect.ValueOf(Datetime(dt)))
		return nil
	}
	if dst.Kind() == reflect.Interface && dst.NumMethod() == 0 {
		dst.Set(reflect.ValueOf(v))
		return nil
	}
	if dst.Kind() == reflect.Ptr {
		elem := reflect.New(dst.Type().Elem())
		if err := decodeValue(v, elem.Elem(), opts, path, span, hasSpan, input); err != nil {
			return err
		}
		dst.Set(elem)
		return nil
	}

	switch dst.Kind() {
	case reflect.String:
		s, ok := v.(StringValue)
		if !ok {
			return typeErrAt("a string", v, path, span, hasSpan, input)
		}
		dst.SetString(string(s))
		return nil

	case reflect.Bool:
		b, ok := v.(BooleanValue)
		if !ok {
			return typeErrAt("a boolean", v, path, span, hasSpan, input)
		}
		dst.SetBool(bool(b))
		return nil

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i, ok := v.(IntegerValue)
		if !ok {
			return typeErrAt(rustIntName(dst.Kind()), v, path, span, hasSpan, input)
		}
		if dst.OverflowInt(int64(i)) {
			return mkErr(fmt.Sprintf("invalid value: integer `%d`, expected %s", i, rustIntName(dst.Kind())))
		}
		dst.SetInt(int64(i))
		return nil

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		i, ok := v.(IntegerValue)
		if !ok {
			return typeErrAt(rustIntName(dst.Kind()), v, path, span, hasSpan, input)
		}
		if i < 0 || dst.OverflowUint(uint64(i)) {
			return mkErr(fmt.Sprintf("invalid value: integer `%d`, expected %s", i, rustIntName(dst.Kind())))
		}
		dst.SetUint(uint64(i))
		return nil

	case reflect.Float32, reflect.Float64:
		switch x := v.(type) {
		case FloatValue:
			f := float64(x)
			if dst.Kind() == reflect.Float32 && !math.IsNaN(f) && !math.IsInf(f, 0) && math.Abs(f) > math.MaxFloat32 {
				return mkErr("float value out of range for float32")
			}
			dst.SetFloat(f)
			return nil
		case IntegerValue:
			dst.SetFloat(float64(x))
			return nil
		default:
			return typeErrAt("float", v, path, span, hasSpan, input)
		}

	case reflect.Slice:
		arr, ok := v.(*ArrayValue)
		if !ok {
			return typeErrAt("a sequence", v, path, span, hasSpan, input)
		}
		sl := reflect.MakeSlice(dst.Type(), len(arr.Items), len(arr.Items))
		for i, it := range arr.Items {
			sub := append(append([]string(nil), path...), fmt.Sprintf("[%d]", i))
			var itemSpan Span
			itemHasSpan := false
			if i < len(arr.itemSpans) {
				itemSpan = arr.itemSpans[i]
				itemHasSpan = true
			}
			if err := decodeValue(it, sl.Index(i), opts, sub, itemSpan, itemHasSpan, input); err != nil {
				return err
			}
		}
		dst.Set(sl)
		return nil

	case reflect.Map:
		tbl, ok := v.(*Table)
		if !ok {
			return typeErrAt("a table", v, path, span, hasSpan, input)
		}
		if dst.Type().Key().Kind() != reflect.String {
			return mkErr("map key type must be string")
		}
		m := reflect.MakeMapWithSize(dst.Type(), tbl.Len())
		keyType := dst.Type().Key()
		for _, e := range tbl.entries {
			ev := reflect.New(dst.Type().Elem()).Elem()
			sub := append(append([]string(nil), path...), e.Key)
			vs, vOk := tbl.valSpans[e.Key]
			if err := decodeValue(e.Value, ev, opts, sub, vs, vOk, input); err != nil {
				return err
			}
			kv := reflect.ValueOf(e.Key)
			if kv.Type() != keyType {
				kv = kv.Convert(keyType)
			}
			m.SetMapIndex(kv, ev)
		}
		dst.Set(m)
		return nil

	case reflect.Struct:
		tbl, ok := v.(*Table)
		if !ok {
			return typeErrAt("a table", v, path, span, hasSpan, input)
		}
		fields := structFields(dst.Type())
		byName := make(map[string]fieldMeta, len(fields))
		expected := make([]string, len(fields))
		for i, fm := range fields {
			byName[fm.name] = fm
			expected[i] = "`" + fm.name + "`"
		}
		seen := make(map[string]bool, len(fields))
		// Validate entries in source order first (matching serde + toml 1.0.6),
		// so unknown fields and value type errors report before missing fields.
		for _, e := range tbl.entries {
			fm, known := byName[e.Key]
			if !known {
				if opts.DenyUnknownFields {
					ks, kOk := tbl.keySpans[e.Key]
					msg := fmt.Sprintf("unknown field `%s`, expected one of %s", e.Key, strings.Join(expected, ", "))
					if len(expected) == 0 {
						msg = fmt.Sprintf("unknown field `%s`, there are no fields", e.Key)
					}
					if kOk && tbl.input != "" {
						return newParseError(tbl.input, msg, ks.Start, ks.End)
					}
					return newCustomError(msg, path...)
				}
				continue
			}
			seen[fm.name] = true
			fv := dst.FieldByIndex(fm.index)
			sub := append(append([]string(nil), path...), fm.name)
			vs, vOk := tbl.valSpans[e.Key]
			src := input
			if src == "" {
				src = tbl.input
			}
			if err := decodeValue(e.Value, fv, opts, sub, vs, vOk, src); err != nil {
				return err
			}
		}
		for _, fm := range fields {
			if seen[fm.name] {
				continue
			}
			fv := dst.FieldByIndex(fm.index)
			if fv.Kind() == reflect.Ptr || fm.hasDef || fm.omitEmpty {
				continue
			}
			msg := fmt.Sprintf("missing field `%s`", fm.name)
			src := input
			if src == "" {
				src = tbl.input
			}
			if src != "" && (tbl.span.Start != 0 || tbl.span.End != 0) {
				return newParseError(src, msg, tbl.span.Start, tbl.span.End)
			}
			if src != "" {
				return newParseError(src, msg, 0, 0)
			}
			return newCustomError(msg, path...)
		}
		return nil
	default:
		return mkErr(fmt.Sprintf("unsupported destination type %s", dst.Type()))
	}
}

func rustIntName(k reflect.Kind) string {
	switch k {
	case reflect.Int8:
		return "i8"
	case reflect.Int16:
		return "i16"
	case reflect.Int32:
		return "i32"
	case reflect.Int64:
		return "i64"
	case reflect.Uint8:
		return "u8"
	case reflect.Uint16:
		return "u16"
	case reflect.Uint32:
		return "u32"
	case reflect.Uint64:
		return "u64"
	default:
		return k.String()
	}
}

func typeErrAt(want string, got Value, path []string, span Span, hasSpan bool, input string) *Error {
	gotDesc := "<nil>"
	switch x := got.(type) {
	case StringValue:
		gotDesc = fmt.Sprintf("string %q", string(x))
	case IntegerValue:
		gotDesc = fmt.Sprintf("integer `%d`", int64(x))
	case FloatValue:
		var fb strings.Builder
		writeFloat(&fb, float64(x))
		gotDesc = fmt.Sprintf("floating point `%s`", fb.String())
	case BooleanValue:
		gotDesc = fmt.Sprintf("boolean `%t`", bool(x))
	case DatetimeValue:
		gotDesc = "datetime"
	case *ArrayValue:
		gotDesc = "array"
	case *Table:
		gotDesc = "table"
	}
	msg := fmt.Sprintf("invalid type: %s, expected %s", gotDesc, want)
	if hasSpan && input != "" {
		return newParseError(input, msg, span.Start, span.End)
	}
	return newCustomError(msg, path...)
}

func encodeValue(rv reflect.Value) (Value, error) {
	if !rv.IsValid() {
		return nil, newCustomError("unsupported nil value")
	}
	if rv.Type() == reflect.TypeOf(Datetime{}) {
		return DatetimeValue(rv.Interface().(Datetime)), nil
	}
	if rv.Type() == reflect.TypeOf((*Table)(nil)) {
		if rv.IsNil() {
			return nil, nil
		}
		return rv.Interface().(*Table), nil
	}
	switch rv.Kind() {
	case reflect.Interface:
		if rv.IsNil() {
			return nil, nil
		}
		return encodeValue(rv.Elem())
	case reflect.Ptr:
		if rv.IsNil() {
			return nil, nil
		}
		return encodeValue(rv.Elem())
	case reflect.String:
		return StringValue(rv.String()), nil
	case reflect.Bool:
		return BooleanValue(rv.Bool()), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return IntegerValue(rv.Int()), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u := rv.Uint()
		if u > math.MaxInt64 {
			return nil, newCustomError(fmt.Sprintf("integer out of range for TOML i64: %d", u))
		}
		return IntegerValue(int64(u)), nil
	case reflect.Float32, reflect.Float64:
		return FloatValue(rv.Float()), nil
	case reflect.Slice, reflect.Array:
		arr := &ArrayValue{Items: make([]Value, 0, rv.Len())}
		for i := 0; i < rv.Len(); i++ {
			it, err := encodeValue(rv.Index(i))
			if err != nil {
				return nil, err
			}
			if it != nil {
				arr.Items = append(arr.Items, it)
			}
		}
		return arr, nil
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return nil, newCustomError("map key type must be string")
		}
		t := NewTable()
		iter := rv.MapRange()
		for iter.Next() {
			val, err := encodeValue(iter.Value())
			if err != nil {
				return nil, err
			}
			if val != nil {
				t.Set(iter.Key().String(), val)
			}
		}
		return t, nil
	case reflect.Struct:
		t := NewTable()
		for _, fm := range structFields(rv.Type()) {
			fv := rv.FieldByIndex(fm.index)
			if fm.omitEmpty && fv.IsZero() {
				continue
			}
			val, err := encodeValue(fv)
			if err != nil {
				return nil, err
			}
			if val != nil {
				t.Set(fm.name, val)
			}
		}
		return t, nil
	default:
		return nil, newCustomError(fmt.Sprintf("unsupported type %s", rv.Type()))
	}
}

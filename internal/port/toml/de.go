// Copyright (c) 2014 Alex Crichton
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Typed serde-style decoding and encoding helpers matching toml 1.0.6+spec-1.1.0
// (wrong type, missing field, unknown field, optional pointer, and default).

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
	return decodeValue(t, rv.Elem(), opts, nil)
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

func decodeValue(v Value, dst reflect.Value, opts DecodeOptions, path []string) error {
	if !dst.CanSet() {
		return newCustomError("destination value is not settable", path...)
	}
	// Handle direct Value / *Table / Datetime targets
	if dst.Type() == reflect.TypeOf((*Table)(nil)) {
		t, ok := v.(*Table)
		if !ok {
			return typeErr("table", v, path)
		}
		dst.Set(reflect.ValueOf(t))
		return nil
	}
	if dst.Type() == reflect.TypeOf(Datetime{}) {
		dt, ok := v.(DatetimeValue)
		if !ok {
			return typeErr("datetime", v, path)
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
		if err := decodeValue(v, elem.Elem(), opts, path); err != nil {
			return err
		}
		dst.Set(elem)
		return nil
	}

	switch dst.Kind() {
	case reflect.String:
		s, ok := v.(StringValue)
		if !ok {
			return typeErr("string", v, path)
		}
		dst.SetString(string(s))
		return nil

	case reflect.Bool:
		b, ok := v.(BooleanValue)
		if !ok {
			return typeErr("boolean", v, path)
		}
		dst.SetBool(bool(b))
		return nil

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i, ok := v.(IntegerValue)
		if !ok {
			return typeErr("integer", v, path)
		}
		if dst.OverflowInt(int64(i)) {
			return newCustomError(fmt.Sprintf("invalid value: integer `%d`, expected %s", i, dst.Kind()), path...)
		}
		dst.SetInt(int64(i))
		return nil

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		i, ok := v.(IntegerValue)
		if !ok {
			return typeErr("integer", v, path)
		}
		if i < 0 || dst.OverflowUint(uint64(i)) {
			return newCustomError(fmt.Sprintf("invalid value: integer `%d`, expected %s", i, dst.Kind()), path...)
		}
		dst.SetUint(uint64(i))
		return nil

	case reflect.Float32, reflect.Float64:
		switch x := v.(type) {
		case FloatValue:
			f := float64(x)
			if dst.Kind() == reflect.Float32 && !math.IsNaN(f) && !math.IsInf(f, 0) && math.Abs(f) > math.MaxFloat32 {
				return newCustomError("float value out of range for float32", path...)
			}
			dst.SetFloat(f)
			return nil
		case IntegerValue:
			dst.SetFloat(float64(x))
			return nil
		default:
			return typeErr("float", v, path)
		}

	case reflect.Slice:
		arr, ok := v.(*ArrayValue)
		if !ok {
			return typeErr("array", v, path)
		}
		sl := reflect.MakeSlice(dst.Type(), len(arr.Items), len(arr.Items))
		for i, it := range arr.Items {
			sub := append(append([]string(nil), path...), fmt.Sprintf("[%d]", i))
			if err := decodeValue(it, sl.Index(i), opts, sub); err != nil {
				return err
			}
		}
		dst.Set(sl)
		return nil

	case reflect.Map:
		tbl, ok := v.(*Table)
		if !ok {
			return typeErr("table", v, path)
		}
		if dst.Type().Key().Kind() != reflect.String {
			return newCustomError("map key type must be string", path...)
		}
		m := reflect.MakeMapWithSize(dst.Type(), tbl.Len())
		for _, e := range tbl.entries {
			ev := reflect.New(dst.Type().Elem()).Elem()
			sub := append(append([]string(nil), path...), e.Key)
			if err := decodeValue(e.Value, ev, opts, sub); err != nil {
				return err
			}
			m.SetMapIndex(reflect.ValueOf(e.Key), ev)
		}
		dst.Set(m)
		return nil

	case reflect.Struct:
		tbl, ok := v.(*Table)
		if !ok {
			return typeErr("table", v, path)
		}
		fields := structFields(dst.Type())
		known := make(map[string]struct{}, len(fields))
		for _, fm := range fields {
			known[fm.name] = struct{}{}
			val, exists := tbl.Get(fm.name)
			fv := dst.FieldByIndex(fm.index)
			if !exists {
				// Optional pointer, omitempty, or default: leave field as-is.
				if fv.Kind() == reflect.Ptr || fm.hasDef || fm.omitEmpty {
					continue
				}
				return newCustomError(fmt.Sprintf("missing field `%s`", fm.name), path...)
			}
			sub := append(append([]string(nil), path...), fm.name)
			if err := decodeValue(val, fv, opts, sub); err != nil {
				return err
			}
		}
		if opts.DenyUnknownFields {
			for _, e := range tbl.entries {
				if _, ok := known[e.Key]; !ok {
					return newCustomError(fmt.Sprintf("unknown field `%s`", e.Key), path...)
				}
			}
		}
		return nil
	default:
		return newCustomError(fmt.Sprintf("unsupported destination type %s", dst.Type()), path...)
	}
}

func typeErr(want string, got Value, path []string) *Error {
	gotName := "<nil>"
	if got != nil {
		gotName = got.TypeName()
	}
	return newCustomError(fmt.Sprintf("invalid type: %s, expected %s", gotName, want), path...)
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

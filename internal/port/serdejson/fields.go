// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/config.rs.
// Field matching only. Go helpers expose variant selection to other ports.

package serdejson

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Object retains source order and duplicate keys until the destination type is known.
type Object struct {
	Pairs              []Pair
	arbitraryPrecision bool
}

// ArbitraryPrecision reports whether Number's map visitor is enabled
// for an object read from this document.
func (o *Object) ArbitraryPrecision() bool { return o.arbitraryPrecision }

// Pair is one decoded object member. Val uses the representation returned by Parse.
type Pair struct {
	Key string
	Val any
}

// Generic converts a Parse tree to maps and arrays using the last value of each key.
func Generic(v any) any {
	switch x := v.(type) {
	case Number:
		return json.Number(x.String())
	case *Object:
		m := make(map[string]any, len(x.Pairs))
		for _, p := range x.Pairs {
			m[p.Key] = Generic(p.Val)
		}
		return m
	case []any:
		a := make([]any, len(x))
		for i, item := range x {
			a[i] = Generic(item)
		}
		return a
	default:
		return v
	}
}

// String requires a decoded string, including the empty string.
func String(v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("expected a string, got %T", v)
	}
	return s, nil
}

// Field describes a struct field in declaration order. Optional permits
// an absent map key (Option). Default also permits omission in a sequence
// (serde(default)). The caller supplies the default and checks present values.
type Field struct {
	Name     string
	Aliases  []string
	Optional bool
	Default  bool
}

func fieldNames(fields []Field) (map[string]string, error) {
	names := make(map[string]string, len(fields))
	for _, f := range fields {
		for _, key := range append([]string{f.Name}, f.Aliases...) {
			if !utf8.ValidString(key) {
				return nil, fmt.Errorf("invalid UTF-8 in field name")
			}
			if _, ok := names[key]; ok {
				return nil, fmt.Errorf("ambiguous field %q", key)
			}
			names[key] = f.Name
		}
	}
	return names, nil
}

// DecodeStruct skips unknown object members like IgnoredAny. Known fields
// are buffered in full. Use Parse first for internally tagged enums.
func DecodeStruct(data []byte, fields ...Field) (map[string]any, error) {
	return DecodeNamedStruct(data, "", fields...)
}

// DecodeNamedStruct includes the Rust struct name in sequence diagnostics.
func DecodeNamedStruct(data []byte, name string, fields ...Field) (map[string]any, error) {
	names, err := fieldNames(fields)
	if err != nil {
		return nil, err
	}
	p := newParser(data)
	if fields == nil {
		fields = []Field{}
	}
	p.skipWS()
	v, err := p.parseValue(&Selection{Fields: fields})
	if err != nil {
		return nil, err
	}
	m, err := matchStruct(v, fields, names, name)
	if err != nil {
		return nil, p.consumed(err.Error())
	}
	if err := p.finish(); err != nil {
		return nil, err
	}
	return m, nil
}

// Struct decodes an already buffered object or sequence.
func Struct(v any, fields ...Field) (map[string]any, error) { return NamedStruct(v, "", fields...) }

// NamedStruct is Struct with the name of the struct for the error of a sequence that is too short.
func NamedStruct(v any, name string, fields ...Field) (map[string]any, error) {
	names, err := fieldNames(fields)
	if err != nil {
		return nil, err
	}
	return matchStruct(v, fields, names, name)
}

func matchStruct(v any, fields []Field, names map[string]string, name string) (map[string]any, error) {
	switch x := v.(type) {
	case *Object:
		values, err := MatchFields(x, names, "", false)
		if err != nil {
			return nil, err
		}
		for _, f := range fields {
			if _, ok := values[f.Name]; !ok && !f.Optional && !f.Default {
				return nil, fmt.Errorf("missing field `%s`", f.Name)
			}
		}
		return values, nil
	case []any:
		if len(x) > len(fields) {
			return nil, fmt.Errorf("invalid length %d, expected at most %d", len(x), len(fields))
		}
		values := make(map[string]any, len(x))
		for i, f := range fields {
			if i < len(x) {
				values[f.Name] = x[i]
				continue
			}
			if !f.Default {
				if name != "" {
					name = " " + name
				}
				noun := "elements"
				if len(fields) == 1 {
					noun = "element"
				}
				return nil, fmt.Errorf("invalid length %d, expected struct%s with %d %s", i, name, len(fields), noun)
			}
		}
		return values, nil
	default:
		return nil, fmt.Errorf("expected a struct, got %T", v)
	}
}

// Tagged matches a buffered enum. A nil field list denotes a unit variant.
// For sequences the first element is the tag and the rest are positional.
func Tagged(v any, key string, variants map[string][]Field) (string, map[string]any, error) {
	for _, fs := range variants {
		names, err := fieldNames(fs)
		if err != nil {
			return "", nil, err
		}
		if _, ok := names[key]; ok {
			return "", nil, fmt.Errorf("variant field conflicts with tag %q", key)
		}
	}
	var tag any
	var body any
	switch x := v.(type) {
	case *Object:
		raw, rest, found, err := TakeTag(x, key)
		if err != nil {
			return "", nil, err
		}
		if !found {
			return "", nil, fmt.Errorf("missing field `%s`", key)
		}
		tag, body = raw, rest
	case []any:
		if len(x) == 0 {
			return "", nil, fmt.Errorf("missing variant tag")
		}
		tag, body = x[0], x[1:]
	default:
		return "", nil, fmt.Errorf("expected a tagged object or sequence")
	}
	name, err := String(tag)
	if err != nil {
		return "", nil, err
	}
	fields, ok := variants[name]
	if !ok {
		return "", nil, fmt.Errorf("unknown variant %q", name)
	}
	values, err := Struct(body, fields...)
	return name, values, err
}

// VariantFields matches a named struct variant of an untagged enum.
// Serde derives a map-only visitor here, unlike a standalone struct.
func VariantFields(v any, fields ...Field) (map[string]any, error) {
	if _, ok := v.(*Object); !ok {
		return nil, fmt.Errorf("expected a variant object")
	}
	return Struct(v, fields...)
}

// Untagged gives each decoder the same read-only buffered input. The first
// successful decoder wins, even if later variants could also match.
func Untagged[T any](v any, variants ...func(any) (T, error)) (T, error) {
	for _, decode := range variants {
		if result, err := decode(v); err == nil {
			return result, nil
		}
	}
	var zero T
	return zero, fmt.Errorf("data did not match any untagged variant")
}

// TakeTag extracts a single tag field (e.g. "type" or "use") from an internally
// tagged enum object, rejecting duplicate occurrences of the tag key.
func TakeTag(obj *Object, tagKey string) (any, *Object, bool, error) {
	var val any
	found := false
	rest := &Object{Pairs: make([]Pair, 0, len(obj.Pairs)), arbitraryPrecision: obj.arbitraryPrecision}
	for _, kv := range obj.Pairs {
		if kv.Key == tagKey {
			if found {
				return nil, nil, false, fmt.Errorf("duplicate field `%s`", tagKey)
			}
			val = kv.Val
			found = true
			continue
		}
		rest.Pairs = append(rest.Pairs, kv)
	}
	return val, rest, found, nil
}

// MatchFields validates object keys against canonical names and aliases,
// rejects unknown fields when denyUnknown is true, and rejects duplicate keys
// mapping to the same canonical field (matching serde's derived Deserialize).
func MatchFields(obj *Object, canonicalByKey map[string]string, expectedList string, denyUnknown bool) (map[string]any, error) {
	out := make(map[string]any, len(obj.Pairs))
	for _, kv := range obj.Pairs {
		k := kv.Key
		canon, ok := canonicalByKey[k]
		if !ok {
			if denyUnknown {
				if expectedList == "" {
					return nil, fmt.Errorf("unknown field `%s`, there are no fields", k)
				}
				first, rest, multiple := strings.Cut(expectedList, "`, `")
				if !multiple {
					return nil, fmt.Errorf("unknown field `%s`, expected %s", k, expectedList)
				}
				if !strings.Contains(rest, "`, `") {
					return nil, fmt.Errorf("unknown field `%s`, expected %s` or `%s", k, first, rest)
				}
				return nil, fmt.Errorf("unknown field `%s`, expected one of %s", k, expectedList)
			}
			continue
		}
		if _, dup := out[canon]; dup {
			return nil, fmt.Errorf("duplicate field `%s`", canon)
		}
		out[canon] = kv.Val
	}
	return out, nil
}

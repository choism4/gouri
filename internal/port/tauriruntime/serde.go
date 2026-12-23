// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in tauri-runtime: what #[derive(Serialize, Deserialize)] and serde_json do for upstream, as
// far as the types of this package need it. encoding/json alone is more lenient: it ignores the case
// of keys, takes the last of two equal keys and takes null for everything. The texts of the errors
// are not those of serde.

package tauriruntime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/dpi"
)

type structField struct {
	name   string
	decode func(json.RawMessage) error
}

// decodeStruct is a derived struct whose fields are all options: an object, or an array with every
// field in order. Keys that are not known are ignored.
func decodeStruct(data []byte, fields ...structField) error {
	members, isObject, err := split(data)
	if err != nil {
		return err
	}
	if !isObject {
		if len(members) != len(fields) {
			return fmt.Errorf("invalid length %d, expected %d elements", len(members), len(fields))
		}
		for i, m := range members {
			if err := fields[i].decode(m.value); err != nil {
				return err
			}
		}
		return nil
	}
	seen := make([]bool, len(fields))
	for _, m := range members {
		i := slices.IndexFunc(fields, func(f structField) bool { return f.name == m.key })
		if i < 0 {
			continue
		}
		if seen[i] {
			return fmt.Errorf("duplicate field `%s`", m.key)
		}
		seen[i] = true
		if err := fields[i].decode(m.value); err != nil {
			return err
		}
	}
	return nil
}

// decodeVariant is a derived enum without data: "name", or {"name":null}.
func decodeVariant[T ~int](dst *T, data []byte, names ...string) error {
	name, err := decodeString(data)
	if err != nil {
		members, isObject, splitErr := split(data)
		if splitErr != nil || !isObject || len(members) != 1 || string(members[0].value) != "null" {
			return err
		}
		name = members[0].key
	}
	return setVariant(dst, name, names)
}

// decodeTagged is a derived enum without data and with #[serde(tag = "type")]: an object with the
// name in "type", whose other keys are ignored, or an array with the name alone. Unlike a struct, which
// skips a value it does not know, serde reads everything here before it knows the variant.
func decodeTagged[T ~int](dst *T, data []byte, names ...string) error {
	members, isObject, err := split(data)
	if err != nil {
		return err
	}
	var tag json.RawMessage
	for _, m := range members {
		if isObject && m.key != "type" {
			if err := checkContent(m.value); err != nil {
				return err
			}
			continue
		}
		if tag != nil {
			return fmt.Errorf("duplicate field `type`, or an array that goes on")
		}
		tag = m.value
	}
	if tag == nil {
		return fmt.Errorf("missing field `type`")
	}
	name, err := decodeString(tag)
	if err != nil {
		return err
	}
	return setVariant(dst, name, names)
}

func setVariant[T ~int](dst *T, name string, names []string) error {
	i := slices.Index(names, name)
	if i < 0 {
		return fmt.Errorf("unknown variant `%s`, expected one of `%s`", name, strings.Join(names, "`, `"))
	}
	*dst = T(i)
	return nil
}

// option is Option<T>: null is none.
func option[T any](dst **T) func(json.RawMessage) error {
	return func(data json.RawMessage) error {
		if string(data) == "null" {
			*dst = nil
			return nil
		}
		v := new(T)
		if s, ok := any(v).(*string); ok {
			var err error
			if *s, err = decodeString(data); err != nil {
				return err
			}
		} else if err := json.Unmarshal(data, v); err != nil {
			return err
		}
		*dst = v
		return nil
	}
}

// pixelUnit is Option<PixelUnit>: {"Physical":1} or {"Logical":1.0}.
func pixelUnit(dst *dpi.PixelUnit) func(json.RawMessage) error {
	return func(data json.RawMessage) error {
		if string(data) == "null" {
			*dst = nil
			return nil
		}
		members, isObject, err := split(data)
		if err != nil {
			return err
		}
		if !isObject || len(members) != 1 {
			return fmt.Errorf("expected a pixel unit with one variant")
		}
		value := members[0].value
		if string(value) == "null" {
			return fmt.Errorf("invalid type: null, expected a number")
		}
		switch members[0].key {
		case "Physical":
			var v int32
			// serde_json reads -0 as a float.
			if string(value) == "-0" {
				return fmt.Errorf("invalid type: floating point `-0.0`, expected i32")
			}
			if err := json.Unmarshal(value, &v); err != nil {
				return err
			}
			*dst = dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: v}}
		case "Logical":
			var v float64
			if err := json.Unmarshal(value, &v); err != nil {
				return err
			}
			*dst = dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: v}}
		default:
			return fmt.Errorf("unknown variant `%s`, expected `Physical` or `Logical`", members[0].key)
		}
		return nil
	}
}

type member struct {
	key   string
	value json.RawMessage
}

// split returns the members of an object, or the elements of an array, in order.
func split(data []byte) (members []member, isObject bool, err error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	start, err := dec.Token()
	if err != nil {
		return nil, false, err
	}
	isObject = start == json.Delim('{')
	if !isObject && start != json.Delim('[') {
		return nil, false, fmt.Errorf("invalid type: %v, expected an object", start)
	}
	for dec.More() {
		var m member
		if isObject {
			before := dec.InputOffset()
			key, err := dec.Token()
			if err != nil {
				return nil, false, err
			}
			if !validText(data[before:dec.InputOffset()]) {
				return nil, false, errUnicode
			}
			m.key = key.(string) // the decoder refuses anything else
		}
		if err := dec.Decode(&m.value); err != nil {
			return nil, false, err
		}
		members = append(members, m)
	}
	if _, err := dec.Token(); err != nil {
		return nil, false, err
	}
	return members, isObject, nil
}

// decodeString refuses what is not Unicode. encoding/json replaces it.
func decodeString(data []byte) (string, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '"' {
		return "", fmt.Errorf("invalid type: %s, expected a string", data)
	}
	if !validText(data) {
		return "", errUnicode
	}
	var s string
	err := json.Unmarshal(data, &s)
	return s, err
}

var errUnicode = errors.New("invalid unicode code point")

// validText says whether all strings in a piece of JSON are Unicode: escapes are only in strings.
func validText(data []byte) bool { return utf8.Valid(data) && surrogatesPaired(data) }

// checkContent refuses a member of an object that serde_json cannot read into serde's buffer: text
// that is not Unicode, a number too large for a float, and more than 126 levels, as the object itself
// is one of the 127 that serde_json allows.
func checkContent(data []byte) error {
	if !validText(data) {
		return errUnicode
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	for depth := 0; ; {
		token, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch token := token.(type) {
		case json.Number:
			if f, _ := token.Float64(); math.IsInf(f, 0) {
				return fmt.Errorf("number out of range")
			}
		case json.Delim:
			if token == '}' || token == ']' {
				depth--
			} else if depth++; depth > 126 {
				return fmt.Errorf("recursion limit exceeded")
			}
		}
	}
}

func surrogatesPaired(data []byte) bool {
	unit := func(i int) int64 { // of the escape at i, or -1
		if i+6 > len(data) || data[i] != '\\' || data[i+1] != 'u' {
			return -1
		}
		v, err := strconv.ParseInt(string(data[i+2:i+6]), 16, 32)
		if err != nil {
			return -1
		}
		return v
	}
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		switch u := unit(i); {
		case u >= 0xDC00 && u < 0xE000:
			return false
		case u >= 0xD800 && u < 0xDC00:
			if low := unit(i + 6); low < 0xDC00 || low >= 0xE000 {
				return false
			}
			i += 11
		default:
			i++ // the escaped character, which may be a backslash
		}
	}
	return true
}

// rustLowercase is str::to_lowercase, as far as the result can be ASCII. strings.ToLower drops the
// dot of a capital I with a dot, and Rust keeps it as a character of its own.
func rustLowercase(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "\u0130", "i\u0307"))
}

func appendPosition(b []byte, p dpi.Position) ([]byte, error) {
	switch p := p.(type) {
	case dpi.PhysicalPosition:
		return append(appendPhysicalPosition(append(b, `{"Physical":`...), p), '}'), nil
	case dpi.LogicalPosition:
		return append(appendLogicalPosition(append(b, `{"Logical":`...), p), '}'), nil
	}
	return nil, InvalidArgumentError{fmt.Sprintf("a position of type %T", p)}
}

func appendSize(b []byte, s dpi.Size) ([]byte, error) {
	switch s := s.(type) {
	case dpi.PhysicalSize:
		return append(appendPhysicalSize(append(b, `{"Physical":`...), s), '}'), nil
	case dpi.LogicalSize:
		return append(appendLogicalSize(append(b, `{"Logical":`...), s), '}'), nil
	}
	return nil, InvalidArgumentError{fmt.Sprintf("a size of type %T", s)}
}

func appendPixelUnit(b []byte, u dpi.PixelUnit) ([]byte, error) {
	switch u := u.(type) {
	case nil:
		return append(b, "null"...), nil
	case dpi.PhysicalPixelUnit:
		return append(strconv.AppendInt(append(b, `{"Physical":`...), int64(u.Unit.Value), 10), '}'), nil
	case dpi.LogicalPixelUnit:
		return append(appendF64(append(b, `{"Logical":`...), u.Unit.Value), '}'), nil
	}
	return nil, InvalidArgumentError{fmt.Sprintf("a pixel unit of type %T", u)}
}

func appendPhysicalPosition(b []byte, p dpi.PhysicalPosition) []byte {
	return fmt.Appendf(b, `{"x":%d,"y":%d}`, p.X, p.Y)
}

func appendPhysicalSize(b []byte, s dpi.PhysicalSize) []byte {
	return fmt.Appendf(b, `{"width":%d,"height":%d}`, s.Width, s.Height)
}

func appendLogicalPosition(b []byte, p dpi.LogicalPosition) []byte {
	b = appendF64(append(b, `{"x":`...), p.X)
	return append(appendF64(append(b, `,"y":`...), p.Y), '}')
}

func appendLogicalSize(b []byte, s dpi.LogicalSize) []byte {
	b = appendF64(append(b, `{"width":`...), s.Width)
	return append(appendF64(append(b, `,"height":`...), s.Height), '}')
}

// appendF64 writes a float as serde_json does: with a fraction unless there is an exponent, which
// starts below 1e-5 and at 1e16 (1e+16; older versions of serde_json write 1e16). What is not a
// number in JSON is null.
func appendF64(b []byte, f float64) []byte {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return append(b, "null"...)
	}
	if abs := math.Abs(f); f != 0 && (abs < 1e-5 || abs >= 1e16) {
		s := strconv.FormatFloat(f, 'e', -1, 64)
		mantissa, exponent, _ := strings.Cut(s, "e")
		n, _ := strconv.Atoi(exponent)
		b = append(append(b, mantissa...), 'e')
		if n > 0 {
			b = append(b, '+')
		}
		return strconv.AppendInt(b, int64(n), 10)
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	b = append(b, s...)
	if !strings.Contains(s, ".") {
		b = append(b, ".0"...)
	}
	return b
}

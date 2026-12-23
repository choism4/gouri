// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Shared serde_json-compatible strict decoder and serializer for internal/port/tauri
// and its subpackages (event, ipc), reusing acl.FormatRustFloat.

package tauri

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// DecodeExactObject parses a JSON object strictly, rejecting non-objects,
// trailing tokens, and duplicate keys (exact case-sensitive key matching).
func DecodeExactObject(data []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil, fmt.Errorf("expected JSON object, got %v", tok)
	}
	out := make(map[string]json.RawMessage)
	for dec.More() {
		ktok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := ktok.(string)
		if !ok {
			return nil, fmt.Errorf("expected object key string, got %T", ktok)
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("duplicate field `%s`", key)
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, err
		}
		out[key] = val
	}
	endTok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if endTok != json.Delim('}') {
		return nil, fmt.Errorf("expected '}', got %v", endTok)
	}
	if err := ensureEOF(dec); err != nil {
		return nil, err
	}
	return out, nil
}

// DecodeExactArray parses a JSON array strictly, rejecting non-arrays and
// trailing tokens.
func DecodeExactArray(data []byte) ([]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '[' {
		return nil, fmt.Errorf("expected JSON array, got %v", tok)
	}
	var out []json.RawMessage
	for dec.More() {
		var elem json.RawMessage
		if err := dec.Decode(&elem); err != nil {
			return nil, err
		}
		out = append(out, elem)
	}
	endTok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if endTok != json.Delim(']') {
		return nil, fmt.Errorf("expected ']', got %v", endTok)
	}
	if err := ensureEOF(dec); err != nil {
		return nil, err
	}
	return out, nil
}

// DecodeStrictString parses a JSON string strictly (rejecting null, numbers,
// booleans, arrays, objects, and trailing tokens).
func DecodeStrictString(data []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return "", err
	}
	s, ok := tok.(string)
	if !ok {
		return "", fmt.Errorf("invalid type: expected a string, got %v", tok)
	}
	if err := ensureEOF(dec); err != nil {
		return "", err
	}
	return s, nil
}

// DecodeInternallyTagged decodes a serde internally tagged enum
// (`#[serde(tag = tagField)]`) in either object form (rejecting duplicate keys
// and keeping exact key casing while allowing irrelevant extra fields) or
// sequence form (`["Variant"]` / `["Variant", ...]`).
func DecodeInternallyTagged(data []byte, tagField string) (tag string, fields map[string]json.RawMessage, seqRest []json.RawMessage, err error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return "", nil, nil, errors.New("unexpected end of JSON input")
	}
	switch trimmed[0] {
	case '{':
		obj, err := DecodeExactObject(trimmed)
		if err != nil {
			return "", nil, nil, err
		}
		rawTag, ok := obj[tagField]
		if !ok {
			return "", nil, nil, fmt.Errorf("missing field `%s`", tagField)
		}
		t, err := DecodeStrictString(rawTag)
		if err != nil {
			return "", nil, nil, fmt.Errorf("invalid field `%s`: %w", tagField, err)
		}
		return t, obj, nil, nil
	case '[':
		elems, err := DecodeExactArray(trimmed)
		if err != nil {
			return "", nil, nil, err
		}
		if len(elems) == 0 {
			return "", nil, nil, errors.New("invalid length 0, expected at least 1 element")
		}
		t, err := DecodeStrictString(elems[0])
		if err != nil {
			return "", nil, nil, fmt.Errorf("invalid variant tag: %w", err)
		}
		return t, nil, elems[1:], nil
	default:
		return "", nil, nil, fmt.Errorf("expected JSON object or array for tagged enum")
	}
}

func ensureEOF(dec *json.Decoder) error {
	if tok, err := dec.Token(); err != io.EOF {
		if err != nil {
			return err
		}
		return fmt.Errorf("trailing characters: %v", tok)
	}
	return nil
}

// MarshalSerdeJSON serializes v to compact JSON matching serde_json::to_string:
//   - No HTML escaping (<, >, &).
//   - Literal UTF-8 U+2028 and U+2029.
//   - Floats formatted with acl.FormatRustFloat (1.0, -0.0, ryu exponents; NaN/Inf -> null).
//   - []byte serialized as a JSON array of unsigned integers ([1,2,255]), matching Vec<u8>.
//   - nil slices serialized as [], matching Vec::new().
func MarshalSerdeJSON(v any) (string, error) {
	var buf bytes.Buffer
	if err := writeSerdeValue(&buf, reflect.ValueOf(v)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

var (
	jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	rawMessageType    = reflect.TypeOf(json.RawMessage(nil))
)

func writeSerdeValue(buf *bytes.Buffer, rv reflect.Value) error {
	if !rv.IsValid() {
		buf.WriteString("null")
		return nil
	}
	if rv.Type() == rawMessageType {
		raw := rv.Bytes()
		if len(bytes.TrimSpace(raw)) == 0 {
			buf.WriteString("null")
			return nil
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, raw); err != nil {
			return err
		}
		buf.Write(unescapeLineSeparators(compact.Bytes()))
		return nil
	}
	// Honor json.Marshaler (e.g. EventTarget, EventName) when non-nil pointer/value.
	if rv.Type().Implements(jsonMarshalerType) && (rv.Kind() != reflect.Pointer || !rv.IsNil()) {
		if rv.Kind() == reflect.Interface && rv.IsNil() {
			buf.WriteString("null")
			return nil
		}
		b, err := rv.Interface().(json.Marshaler).MarshalJSON()
		if err != nil {
			return err
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, b); err != nil {
			return err
		}
		buf.Write(unescapeLineSeparators(compact.Bytes()))
		return nil
	}

	switch rv.Kind() {
	case reflect.Interface, reflect.Pointer:
		if rv.IsNil() {
			buf.WriteString("null")
			return nil
		}
		return writeSerdeValue(buf, rv.Elem())
	case reflect.Bool:
		if rv.Bool() {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		buf.Write(strconv.AppendInt(nil, rv.Int(), 10))
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		buf.Write(strconv.AppendUint(nil, rv.Uint(), 10))
		return nil
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			buf.WriteString("null")
			return nil
		}
		buf.WriteString(acl.FormatRustFloat(f))
		return nil
	case reflect.String:
		return writeSerdeString(buf, rv.String())
	case reflect.Slice:
		if rv.IsNil() {
			buf.WriteString("[]")
			return nil
		}
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			// Match Rust Vec<u8> ([1,2,255]), NOT Go base64 ("AQL/").
			buf.WriteByte('[')
			for i := 0; i < rv.Len(); i++ {
				if i > 0 {
					buf.WriteByte(',')
				}
				buf.Write(strconv.AppendUint(nil, rv.Index(i).Uint(), 10))
			}
			buf.WriteByte(']')
			return nil
		}
		buf.WriteByte('[')
		for i := 0; i < rv.Len(); i++ {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeSerdeValue(buf, rv.Index(i)); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	case reflect.Array:
		buf.WriteByte('[')
		for i := 0; i < rv.Len(); i++ {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeSerdeValue(buf, rv.Index(i)); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	case reflect.Map:
		if rv.IsNil() {
			buf.WriteString("null")
			return nil
		}
		if rv.Type().Key().Kind() != reflect.String {
			return fmt.Errorf("unsupported map key type %s", rv.Type().Key())
		}
		keys := make([]string, 0, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			keys = append(keys, iter.Key().String())
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeSerdeString(buf, k); err != nil {
				return err
			}
			buf.WriteByte(':')
			if err := writeSerdeValue(buf, rv.MapIndex(reflect.ValueOf(k))); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
		return nil
	case reflect.Struct:
		buf.WriteByte('{')
		first := true
		t := rv.Type()
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			if !sf.IsExported() {
				continue
			}
			name, omitEmpty, skip := parseJSONTag(sf)
			if skip {
				continue
			}
			fv := rv.Field(i)
			if omitEmpty && isEmptyValue(fv) {
				continue
			}
			if !first {
				buf.WriteByte(',')
			}
			first = false
			if err := writeSerdeString(buf, name); err != nil {
				return err
			}
			buf.WriteByte(':')
			if err := writeSerdeValue(buf, fv); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
		return nil
	default:
		var tmp bytes.Buffer
		enc := json.NewEncoder(&tmp)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(rv.Interface()); err != nil {
			return err
		}
		buf.Write(unescapeLineSeparators(bytes.TrimSuffix(tmp.Bytes(), []byte{'\n'})))
		return nil
	}
}

func writeSerdeString(buf *bytes.Buffer, s string) error {
	var tmp bytes.Buffer
	enc := json.NewEncoder(&tmp)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return err
	}
	buf.Write(unescapeLineSeparators(bytes.TrimSuffix(tmp.Bytes(), []byte{'\n'})))
	return nil
}

func unescapeLineSeparators(in []byte) []byte {
	if !bytes.Contains(in, []byte(`\u202`)) {
		return in
	}
	var out bytes.Buffer
	out.Grow(len(in))
	for i := 0; i < len(in); i++ {
		if in[i] == '\\' && i+1 < len(in) {
			if in[i+1] == '\\' {
				out.WriteByte('\\')
				out.WriteByte('\\')
				i++
				continue
			}
			if i+5 < len(in) && in[i+1] == 'u' && in[i+2] == '2' && in[i+3] == '0' && in[i+4] == '2' {
				switch in[i+5] {
				case '8':
					out.WriteString("\u2028")
					i += 5
					continue
				case '9':
					out.WriteString("\u2029")
					i += 5
					continue
				}
			}
		}
		out.WriteByte(in[i])
	}
	return out.Bytes()
}

func parseJSONTag(sf reflect.StructField) (name string, omitEmpty bool, skip bool) {
	tag := sf.Tag.Get("json")
	if tag == "-" {
		return "", false, true
	}
	if tag == "" {
		return sf.Name, false, false
	}
	parts := strings.Split(tag, ",")
	name = parts[0]
	if name == "" {
		name = sf.Name
	}
	for _, opt := range parts[1:] {
		if opt == "omitempty" {
			omitEmpty = true
		}
	}
	return name, omitEmpty, false
}

func isEmptyValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Interface, reflect.Pointer:
		return v.IsNil()
	}
	return false
}

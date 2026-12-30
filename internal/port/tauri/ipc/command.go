// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/ipc/command.rs.
//
// Deserialize error wording (exact match vs Go differences):
//   - Matched verbatim:
//     * empty key (non-optional):
//       "command {name} has an argument with no name with a non-optional value"
//     * bytes (Raw) payload:
//       "command {name} expected a value for key {key} but the IPC call used a bytes payload"
//     * missing key (or non-object JSON payload, matching serde_json::Value::get):
//       "command {name} missing required key {key}"
//     * outer CommandArg wrapper (error.rs:59):
//       "invalid args `{key}` for command `{name}`: {err}"
//   - Primitive visitors use serde_json type descriptions. Struct and custom
//     enum errors may differ in wording, including Rust debug escaping of
//     characters with different Unicode versions.
//   - Rust i128 and u128 use comparable decimal-backed values.
//     * The Rust-only autoref specialization module `private` (command.rs:195-332)
//       is a compile-time macro dispatch aid with no runtime representation in Go.
//       It is represented here as comment-documented ledger entries.

package ipc

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// CommandItem mirrors crate::ipc::CommandItem<'a, R>.
type CommandItem struct {
	Plugin  *string
	Name    string
	Key     string
	Message *InvokeMessage
	ACL     []acl.ResolvedCommand
	HasACL  bool
}

// CommandArg mirrors crate::ipc::CommandArg<'de, R>.
type CommandArg[T any] interface {
	FromCommand(command CommandItem) (T, InvokeError)
}

// formatInvalidArgs mirrors crate::Error::InvalidArgs Display (error.rs:59).
func formatInvalidArgs(name, arg string, err error) string {
	return fmt.Sprintf("invalid args `%s` for command `%s`: %s", arg, name, err.Error())
}

// invalidArgsError wraps a deserialization error as an InvokeError with the
// exact upstream InvalidArgs message.
func invalidArgsError(name, arg string, err error) InvokeError {
	return InvokeErrorFromString(formatInvalidArgs(name, arg, err))
}

// DeserializeJSON mirrors CommandItem::deserialize_json (command.rs:96-117).
//
// Upstream quirks preserved:
//   - Empty key is checked before payload kind.
//   - Non-object JSON values (null, bool, number, string, array) behave like
//     missing keys because serde_json::Value::get returns None on non-objects.
func (c CommandItem) DeserializeJSON() (json.RawMessage, error) {
	value, err := c.value(false)
	if err != nil {
		return nil, err
	}
	text, err := serdejson.MarshalWithRyu(value, c.jsonFeatures().Ryu)
	return json.RawMessage(text), err
}

// DeserializeOption mirrors Deserializer::deserialize_option for CommandItem
// (command.rs:146-157).
//
// Upstream quirks preserved:
//   - Unlike DeserializeJSON, deserialize_option does NOT check for an empty key.
//   - On InvokeBodyRaw, it returns the bytes-payload error even when Key is "".
//   - On InvokeBodyJSON, missing key, non-object payload, or literal JSON null
//     all return (nil, false, nil).
func (c CommandItem) DeserializeOption() (json.RawMessage, bool, error) {
	value, err := c.value(true)
	if err != nil || value == nil {
		return nil, false, err
	}
	text, err := serdejson.MarshalWithRyu(value, c.jsonFeatures().Ryu)
	return json.RawMessage(text), err == nil, err
}

func (c CommandItem) jsonFeatures() serdejson.Features {
	if c.Message != nil {
		if w, ok := c.Message.webview.(interface{ JSONFeatures() serdejson.Features }); ok {
			return w.JSONFeatures()
		}
	}
	return serdejson.Features{}
}

// Read a member of the decoded serde_json::Value. Keep ordered objects and
// floats intact for the command visitor without encoding and parsing again.
func (c CommandItem) value(optional bool) (any, error) {
	if !optional && c.Key == "" {
		return nil, fmt.Errorf("command %s has an argument with no name with a non-optional value", c.Name)
	}
	if c.Message != nil {
		body := c.Message.payload
		switch body.Kind {
		case InvokeBodyRaw:
			return nil, fmt.Errorf("command %s expected a value for key %s but the IPC call used a bytes payload", c.Name, c.Key)
		case InvokeBodyJSON:
			if len(bytes.TrimSpace(body.JSON)) != 0 {
				tree, err := c.jsonFeatures().ParseValue(body.JSON)
				if err != nil {
					return nil, err
				}
				if obj, ok := tree.(*serdejson.Object); ok {
					value, found, err := c.lookupJSONObjectKey(obj)
					if err != nil || found {
						return value, err
					}
				}
			}
		}
	}
	if optional {
		return nil, nil
	}
	return nil, fmt.Errorf("command %s missing required key %s", c.Name, c.Key)
}

func (c CommandItem) lookupJSONObjectKey(obj *serdejson.Object) (any, bool, error) {
	// The application may already have checked an argument using Go's
	// case-insensitive JSON field matching. Keep ambiguous names rejected.
	var value any
	found := false
	for _, member := range obj.Pairs {
		if member.Key == c.Key {
			value, found = member.Val, true
		} else if strings.EqualFold(member.Key, c.Key) {
			return nil, false, fmt.Errorf("the name is written `%s`", member.Key)
		}
	}
	return value, found, nil
}

// JSONValue receives an untyped serde_json::Value, retaining the order
// of nested object members. Ordinary interface{} arguments use Go maps.
type JSONValue struct{ Value any }

// CommandArgTypeError checks the entry point before looking up the key.
// Tauri's CommandItem does not override Serde's deserialize_i128 or
// deserialize_u128. A nested value (including Some) is deserialized by
// serde_json::Value instead and supports both methods.
func CommandArgTypeError(dst any) error {
	switch dst.(type) {
	case *serdejson.Int128:
		return errors.New("i128 is not supported")
	case *serdejson.Uint128:
		return errors.New("u128 is not supported")
	}
	return nil
}

// CommandArgFromJSON mirrors impl<D: Deserialize> CommandArg for D.
// Pointer destinations represent Option. Decode into fresh storage so a bad
// nested field cannot partially overwrite the caller's previous argument.
func CommandArgFromJSON(c CommandItem, dst any) *InvokeError {
	out := reflect.ValueOf(dst)
	if out.Kind() != reflect.Pointer || out.IsNil() {
		e := invalidArgsError(c.Name, c.Key, fmt.Errorf("expected a destination pointer"))
		return &e
	}
	if err := CommandArgTypeError(dst); err != nil {
		e := invalidArgsError(c.Name, c.Key, err)
		return &e
	}
	next := reflect.New(out.Elem().Type()).Elem()
	optional := next.Kind() == reflect.Pointer
	value, err := c.value(optional)
	if err == nil && (!optional || value != nil) {
		err = decodeArg(value, next)
	}
	if err != nil {
		e := invalidArgsError(c.Name, c.Key, err)
		return &e
	}
	out.Elem().Set(next)
	return nil
}

// DecodeValue decodes a value that serdejson.Parse returned into dst, which is a pointer, with the
// errors that serde_json has for a Value.
func DecodeValue(v any, dst any) error {
	return decodeArg(v, reflect.ValueOf(dst).Elem())
}

// DecodeValueWithInteger preserves Rust integer widths and distinguishes
// char from String. The hint follows pointers, sequence
// elements and map values. A colon separates each map's key hint from
// the remaining value hint. Struct fields supply their own hints.
func DecodeValueWithInteger(v any, dst any, integer string) error {
	return decodeTypedArg(v, reflect.ValueOf(dst).Elem(), integer)
}

// MissingElement formats Serde positional record and tuple length errors.
func MissingElement(index int, name string, count int) error {
	noun := "elements"
	if count == 1 {
		noun = "element"
	}
	return fmt.Errorf("invalid length %d, expected %s with %d %s", index, name, count, noun)
}

// InvalidType is the error of serde_json for a Value of the wrong type.
func InvalidType(v any, expected string) error {
	if _, ok := v.(serdejson.Number); ok {
		return fmt.Errorf("invalid type: number, expected %s", expected)
	}
	if f, ok := v.(float64); ok && !math.IsInf(f, 0) && !math.IsNaN(f) {
		return &floatMismatch{value: f, expected: expected}
	}
	text, err := serdejson.Marshal(v)
	if err != nil {
		return err
	}
	return invalidTypeErr([]byte(text), expected)
}

func structFields(typ reflect.Type) ([]serdejson.Field, []int) {
	var fields []serdejson.Field
	var indices []int
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		fields = append(fields, serdejson.Field{Name: name, Optional: f.Type.Kind() == reflect.Pointer})
		indices = append(indices, i)
	}
	return fields, indices
}

// A serde struct visitor sees all present keys in map order, then
// checks for missing fields in declaration order.
func decodeFields(out reflect.Value, fields []serdejson.Field, indices []int, obj *serdejson.Object) error {
	lookup := make(map[string]int, len(fields))
	for i, f := range fields {
		if !utf8.ValidString(f.Name) {
			return errors.New("invalid UTF-8 in field name")
		}
		if _, ok := lookup[f.Name]; ok {
			return fmt.Errorf("ambiguous field %q", f.Name)
		}
		lookup[f.Name] = i
	}
	for _, pair := range obj.Pairs {
		i, known := lookup[pair.Key]
		if !known {
			continue
		}
		if i < 0 {
			return fmt.Errorf("duplicate field `%s`", pair.Key)
		}
		index := indices[i]
		hint := out.Type().Field(index).Tag.Get("tauriInt")
		if err := decodeTypedArg(pair.Val, out.Field(index), hint); err != nil {
			return err
		}
		lookup[pair.Key] = -1
	}
	for _, f := range fields {
		if !f.Optional && lookup[f.Name] >= 0 {
			return fmt.Errorf("missing field `%s`", f.Name)
		}
	}
	return nil
}

// decodeArg maps the buffered Value into Go types. Custom enum visitors
// implement json.Unmarshaler. Sequence elements use the same rules as fields.
func decodeArg(v any, out reflect.Value) error {
	return decodeTypedArg(v, out, "")
}

func decodeTypedArg(v any, out reflect.Value, integer string) error {
	typ := out.Type()
	if out.Kind() == reflect.Pointer {
		if v == nil {
			return nil
		}
		seen := make(map[reflect.Type]bool)
		for p := typ; p.Kind() == reflect.Pointer; p = p.Elem() {
			if seen[p] {
				return errors.New("recursive pointer has no concrete destination")
			}
			seen[p] = true
		}
		out.Set(reflect.New(typ.Elem()))
		return decodeTypedArg(v, out.Elem(), integer)
	}
	if out.Kind() == reflect.Interface && typ.NumMethod() == 0 {
		if v != nil {
			out.Set(reflect.ValueOf(serdejson.Generic(v)))
		}
		return nil
	}
	dst := out.Addr().Interface()
	switch value := dst.(type) {
	case *json.Number:
		switch n := v.(type) {
		case int64:
			*value = json.Number(strconv.FormatInt(n, 10))
		case uint64:
			*value = json.Number(strconv.FormatUint(n, 10))
		case float64:
			*value = json.Number(serdejson.Float64(n))
		case serdejson.Number:
			*value = json.Number(serdejson.RevisitValue(n).(serdejson.Number).String())
		case *serdejson.Object:
			// With arbitrary_precision the Number visitor tries to read its
			// private field name before examining a map's contents.
			if n.ArbitraryPrecision() && len(n.Pairs) != 0 {
				return errors.New("expected field with custom name")
			}
			return InvalidType(v, "a JSON number")
		default:
			return InvalidType(v, "a JSON number")
		}
		return nil
	case *JSONValue:
		value.Value = serdejson.RevisitValue(v)
		return nil

	case *serdejson.Int128, *serdejson.Uint128:
		return decodeInteger128(v, out, integer)
	case *Color:
		return decodeColor(v, value, integer)
	case *netip.Addr, *netip.AddrPort:
		text, ok := v.(string)
		if !ok {
			return InvalidType(v, stringExpectation(integer))
		}
		var err error
		switch dst := value.(type) {
		case *netip.Addr:
			*dst, err = ipArgument(text, integer)
		case *netip.AddrPort:
			*dst, err = socketArgument(text, integer)
		}
		return err
	}
	if decoder, ok := dst.(interface{ UnmarshalTauriValue(JSONValue) error }); ok {
		return decoder.UnmarshalTauriValue(JSONValue{Value: v})
	}
	// A versioned record may contain a field whose visitor is chosen
	// by the source Cargo.lock, even inside a sequence or map.
	if decoder, ok := dst.(interface{ UnmarshalTauriValueWithHint(JSONValue, string) error }); ok {
		return decoder.UnmarshalTauriValueWithHint(JSONValue{Value: v}, integer)
	}
	if _, ok := out.Addr().Interface().(*json.RawMessage); ok {
		v = serdejson.RevisitValue(v)
	}
	if u, ok := dst.(json.Unmarshaler); ok {
		text, err := serdejson.Marshal(v)
		if err != nil {
			return err
		}
		return u.UnmarshalJSON([]byte(text))
	}
	if out.Kind() == reflect.Int64 && (strings.HasPrefix(integer, "ts_") || strings.HasPrefix(integer, "naive_ts_")) {
		n, err := chronoTimestamp(v, integer)
		if err == nil {
			out.SetInt(n)
		}
		return err
	}
	if n, ok := v.(serdejson.Number); ok {
		if handled, err := decodeNumber(n.String(), out, integer); handled {
			return err
		}
	}
	mismatch := func(expected string) error {
		return InvalidType(v, expected)
	}
	switch out.Kind() {
	case reflect.Struct:
		// Serde reports the declared name of a generic struct without type arguments.
		name, _, _ := strings.Cut(typ.Name(), "[")
		fields, indices := structFields(typ)
		// Option fields may be absent from a map. In a positional struct
		// the slot itself is required and null represents None.
		switch x := v.(type) {
		case []any:
			// A serde visitor reads fields from the sequence in declaration
			// order. An invalid present field precedes a length error.
			for i, index := range indices {
				if i == len(x) {
					return MissingElement(i, "struct "+name, len(fields))
				}
				hint := typ.Field(index).Tag.Get("tauriInt")
				if err := decodeTypedArg(x[i], out.Field(index), hint); err != nil {
					return err
				}
			}
			if len(x) > len(fields) {
				return fmt.Errorf("invalid length %d, expected fewer elements in array", len(x))
			}
			return nil
		case *serdejson.Object:
			return decodeFields(out, fields, indices, x)
		default:
			return mismatch("struct " + name)
		}
	case reflect.Array:
		seq, ok := v.([]any)
		if !ok {
			if out.Len() == 0 {
				return mismatch("an empty array")
			}
			return mismatch(fmt.Sprintf("an array of length %d", out.Len()))
		}
		// Serde reads the expected elements before checking for extras.
		for i := 0; i < out.Len(); i++ {
			if i == len(seq) {
				return fmt.Errorf("invalid length %d, expected an array of length %d", i, out.Len())
			}
			if err := decodeTypedArg(seq[i], out.Index(i), integer); err != nil {
				return err
			}
		}
		if len(seq) > out.Len() {
			return fmt.Errorf("invalid length %d, expected fewer elements in array", len(seq))
		}
	case reflect.Slice:
		seq, ok := v.([]any)
		if !ok {
			if visitor, ok := out.Addr().Interface().(interface{ sequenceExpectation() string }); ok {
				return mismatch(visitor.sequenceExpectation())
			}
			return mismatch("a sequence")
		}
		out.Set(reflect.MakeSlice(typ, len(seq), len(seq)))
		bytes := typ.Elem().Kind() == reflect.Uint8
		for i, x := range seq {
			if bytes { // a page writes large files this way
				if n, ok := x.(uint64); ok && n < 256 {
					out.Index(i).SetUint(n)
					continue
				}
			}
			if err := decodeTypedArg(x, out.Index(i), integer); err != nil {
				return err
			}
		}
		// Keep the ordinary element decoder (and its Rust width hints)
		// before sets discard duplicates or order their values.
		if set, ok := out.Addr().Interface().(interface{ finishSet() }); ok {
			set.finishSet()
		}
	case reflect.Map:
		obj, ok := v.(*serdejson.Object)
		if !ok {
			return mismatch("a map")
		}
		keyHint, valueHint, split := strings.Cut(integer, ":")
		if !split {
			keyHint, valueHint = "", integer
		}
		out.Set(reflect.MakeMapWithSize(typ, len(obj.Pairs)))
		validator, _ := out.Interface().(interface{ ValidateTauriKey(string) error })
		var paths map[PathBuf]string
		if (keyHint == "PathBuf" || typ.Key() == reflect.TypeFor[PathBuf]()) && typ.Key().Kind() == reflect.String {
			paths = make(map[PathBuf]string, len(obj.Pairs))
		}
		for _, p := range obj.Pairs {
			if validator != nil {
				if err := validator.ValidateTauriKey(p.Key); err != nil {
					return err
				}
			}
			key := reflect.New(typ.Key()).Elem()
			if err := decodeMapKey(p.Key, key, keyHint); err != nil {
				return err
			}
			if paths != nil {
				// Rust map insertion replaces the value, but keeps the
				// spelling of the first equal path in visitation order.
				token := CollectionKey(PathBuf(key.String()))
				if first, ok := paths[token]; ok {
					key.SetString(first)
				} else {
					paths[token] = key.String()
				}
			}
			item := reflect.New(typ.Elem()).Elem()
			if err := decodeTypedArg(p.Val, item, valueHint); err != nil {
				return err
			}
			out.SetMapIndex(key, item)
		}
	case reflect.String:
		text, err := stringArgument(v, integer)
		if err != nil {
			return err
		}
		out.SetString(text)
	case reflect.Bool:
		x, ok := v.(bool)
		if !ok {
			return mismatch("a boolean")
		}
		out.SetBool(x)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		bits, name, nonzero := integerType(typ, integer)
		if _, ok := v.(float64); ok {
			return mismatch(name)
		}
		text, _ := serdejson.Marshal(v)
		n, err := parseSignedInt([]byte(text), bits, name)
		if err != nil {
			return err
		}
		if nonzero && n == 0 {
			return fmt.Errorf("invalid value: integer `0`, expected %s", name)
		}
		out.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		bits, name, nonzero := integerType(typ, integer)
		if _, ok := v.(float64); ok {
			return mismatch(name)
		}
		text, _ := serdejson.Marshal(v)
		n, err := parseUnsignedInt([]byte(text), bits, name)
		if err != nil {
			return err
		}
		if nonzero && n == 0 {
			return fmt.Errorf("invalid value: integer `0`, expected %s", name)
		}
		out.SetUint(n)
	case reflect.Float32, reflect.Float64:
		switch n := v.(type) {
		case int64:
			out.SetFloat(float64(n))
		case uint64:
			out.SetFloat(float64(n))
		case float64:
			out.SetFloat(n)
		default:
			return mismatch(fmt.Sprintf("f%d", typ.Bits()))
		}
	default:
		return fmt.Errorf("unsupported argument type %s", typ)
	}
	return nil
}

// A default Value supplies only i64, u64 or f64. Even if a float
// represents an exact integer, Serde does not coerce it to i128/u128.
func decodeInteger128(v any, out reflect.Value, hint string) error {
	signed := out.Type() == reflect.TypeFor[serdejson.Int128]()
	expected := "u128"
	if signed {
		expected = "i128"
	}
	if strings.HasPrefix(hint, "NonZero") {
		expected = "a nonzero " + expected
	}
	var token string
	switch n := v.(type) {
	case int64:
		if n < 0 && !signed {
			return fmt.Errorf("invalid value: integer `%d`, expected %s", n, expected)
		}
		token = strconv.FormatInt(n, 10)
	case uint64:
		token = strconv.FormatUint(n, 10)
	case serdejson.Number:
		token = n.String()
	default:
		return InvalidType(v, expected)
	}
	return setInteger128(out, token, hint)
}

func setInteger128(out reflect.Value, token, hint string) error {
	var err error
	switch dst := out.Addr().Interface().(type) {
	case *serdejson.Int128:
		*dst, err = serdejson.ParseInt128(token)
	case *serdejson.Uint128:
		*dst, err = serdejson.ParseUint128(token)
	}
	if err == nil && strings.HasPrefix(hint, "NonZero") && out.IsZero() {
		return fmt.Errorf("invalid value: integer `0`, expected a nonzero %s", strings.ToLower(strings.TrimPrefix(hint, "NonZero")))
	}
	return err
}

// With arbitrary_precision, serde_json::Number deserializes directly to
// the requested Rust type. A parse error carries no copy of the number.
func decodeNumber(token string, out reflect.Value, integer string) (bool, error) {
	if kind := out.Kind(); kind == reflect.Float32 || kind == reflect.Float64 {
		// Rust accepts an infinite result when the requested float width
		// overflows. The input token itself has already been validated.
		n, err := strconv.ParseFloat(token, out.Type().Bits())
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return true, errors.New("invalid number")
		}
		out.SetFloat(n)
		return true, nil
	}
	var bits int
	var name string
	var nonzero bool
	switch out.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		bits, name, nonzero = integerType(out.Type(), integer)
		n, err := strconv.ParseInt(token, 10, bits)
		if err != nil {
			return true, errors.New("invalid number")
		}
		out.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		bits, name, nonzero = integerType(out.Type(), integer)
		n, err := strconv.ParseUint(token, 10, bits)
		if err != nil {
			return true, errors.New("invalid number")
		}
		out.SetUint(n)
	default:
		return false, nil
	}
	if nonzero && out.IsZero() {
		return true, fmt.Errorf("invalid value: integer `0`, expected %s", name)
	}
	return true, nil
}

// SetScalar lists the Go scalars used by generated set bindings.
// Named Rust aliases are Go aliases of these types.
type SetScalar interface {
	bool | byte | int | uint | int64 | uint64 | string | PathBuf | serdejson.Int128 | serdejson.Uint128 | netip.Addr | netip.AddrPort
}

type BTreeSet[T SetScalar] []T

func compactOrdered[T cmp.Ordered](values []T) int {
	slices.Sort(values)
	return len(slices.Compact(values))
}

func (s *BTreeSet[T]) finishSet() {
	*s = SortedUnique([]T(*s))
}

// SortedUnique sorts a scratch slice of BTreeSet elements or BTreeMap
// keys in Rust Ord order, retaining the first spelling of equal paths.
func SortedUnique[T SetScalar](items []T) []T {
	if len(items) < 2 {
		return items
	}
	var n int
	switch values := any(items).(type) {
	case []bool:
		low, high := slices.Contains(values, false), slices.Contains(values, true)
		values = values[:0]
		if low {
			values = append(values, false)
		}
		if high {
			values = append(values, true)
		}
		n = len(values)
	case []byte:
		n = compactOrdered(values)
	case []int:
		n = compactOrdered(values)
	case []uint:
		n = compactOrdered(values)
	case []int64:
		n = compactOrdered(values)
	case []uint64:
		n = compactOrdered(values)
	case []string:
		n = compactOrdered(values)
	case []PathBuf:
		n = orderedPaths(values)
	case []netip.Addr:
		slices.SortFunc(values, netip.Addr.Compare)
		n = len(slices.Compact(values))
	case []netip.AddrPort:
		slices.SortFunc(values, compareSocket)
		n = len(slices.Compact(values))
	case []serdejson.Int128:
		slices.SortFunc(values, serdejson.Int128.Cmp)
		n = len(slices.Compact(values))
	case []serdejson.Uint128:
		slices.SortFunc(values, serdejson.Uint128.Cmp)
		n = len(slices.Compact(values))
	}
	return items[:n]
}

// A Go implementation can build a result from an unsorted slice. Do not
// reorder the caller's backing array or encode a set of u8 as base64.
func (s BTreeSet[T]) MarshalJSON() ([]byte, error) {
	values := slices.Clone(s)
	values.finishSet()
	return marshalSet([]T(values))
}

func marshalSet[T SetScalar](values []T) ([]byte, error) {
	if len(values) == 0 {
		return []byte("[]"), nil
	}
	switch any(values).(type) {
	case []netip.Addr, []netip.AddrPort:
		return json.Marshal(values)
	}
	text, err := serdejson.Marshal(values)
	return []byte(text), err
}

// DecodeMapKey applies the same key visitor to insertion-ordered maps
// as to the ordinary Go map representation.
func DecodeMapKey[K comparable](text, hint string) (K, error) {
	var key K
	err := decodeMapKey(text, reflect.ValueOf(&key).Elem(), hint)
	return key, err
}

func decodeMapKey(text string, key reflect.Value, hint string) error {
	if key.Type() == reflect.TypeFor[json.Number]() {
		return InvalidType(text, "a JSON number")
	}
	if key.Type() == reflect.TypeFor[serdejson.Int128]() || key.Type() == reflect.TypeFor[serdejson.Uint128]() {
		return serdejson.VisitInteger128Key(text, key.Type() == reflect.TypeFor[serdejson.Int128](), func(token string) error {
			return setInteger128(key, token, hint)
		})
	}
	switch key.Kind() {
	case reflect.String:
		value, err := stringArgument(text, hint)
		if err != nil {
			return err
		}
		key.SetString(value)
	case reflect.Bool:
		switch text {
		case "true", "false":
			key.SetBool(text == "true")
		default:
			return fmt.Errorf("invalid type: string %s, expected a boolean", debugString(text))
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return serdejson.VisitNumericKey(text, func(v any) error {
			return decodeTypedArg(v, key, hint)
		})
	default:
		return fmt.Errorf("unsupported map key %v", key.Type())
	}
	return nil
}

func integerType(typ reflect.Type, hint string) (int, string, bool) {
	if base, ok := strings.CutPrefix(hint, "NonZero"); ok {
		bits, name := integerWidth(typ, strings.ToLower(base))
		return bits, "a nonzero " + name, true
	}
	bits, name := integerWidth(typ, hint)
	return bits, name, false
}

func integerWidth(typ reflect.Type, hint string) (int, string) {
	switch typ.Kind() {
	case reflect.Int:
		switch hint {
		case "i8":
			return 8, hint
		case "i16":
			return 16, hint
		case "i32":
			return 32, hint
		case "isize":
			return typ.Bits(), hint
		}
	case reflect.Uint:
		switch hint {
		case "u8":
			return 8, hint
		case "u16":
			return 16, hint
		case "u32":
			return 32, hint
		}
		return typ.Bits(), "usize"
	case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return typ.Bits(), fmt.Sprintf("u%d", typ.Bits())
	}
	return typ.Bits(), fmt.Sprintf("i%d", typ.Bits())
}

// describeJSONType matches serde_json::Value's Unexpected::Display wording.
func describeJSONType(raw json.RawMessage) string {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return "null"
	}
	switch t[0] {
	case 'n':
		return "null"
	case 't':
		return "boolean `true`"
	case 'f':
		return "boolean `false`"
	case '"':
		var s string
		if err := json.Unmarshal(t, &s); err == nil {
			return "string " + debugString(s)
		}
		return "string"
	case '[':
		return "sequence"
	case '{':
		return "map"
	default:
		s := string(t)
		if bytes.ContainsAny(t, ".eE") {
			if f, err := strconv.ParseFloat(s, 64); err == nil {
				return fmt.Sprintf("floating point `%s`", formatSerdeFloatUnexpected(f))
			}
		}
		return fmt.Sprintf("integer `%s`", s)
	}
}

type floatMismatch struct {
	value    float64
	expected string
	ryu      bool
}

func (e *floatMismatch) Error() string {
	n := formatSerdeFloatUnexpected(e.value)
	if e.ryu {
		n = strings.Replace(n, "e+", "e", 1)
	}
	return fmt.Sprintf("invalid type: floating point `%s`, expected %s", n, e.expected)
}

// RyuFloatDiagnostic adjusts only a numeric mismatch from the serde
// visitor. Custom error text and rejected strings remain unchanged.
func RyuFloatDiagnostic(err error) error {
	if key, ok := err.(*serdejson.NumericKeyError); ok {
		out := *key
		out.Err = RyuFloatDiagnostic(key.Err)
		return &out
	}
	if mismatch, ok := err.(*floatMismatch); ok {
		out := *mismatch
		out.ryu = true
		return &out
	}
	return err
}

func formatSerdeFloatUnexpected(f float64) string {
	return serdejson.Float64(f)
}

func invalidTypeErr(raw json.RawMessage, expected string) error {
	return fmt.Errorf("invalid type: %s, expected %s", describeJSONType(raw), expected)
}

// DeserializeBool mirrors CommandItem::deserialize_bool.
func (c CommandItem) DeserializeBool() (bool, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return false, &ie
	}
	t := bytes.TrimSpace(raw)
	if bytes.Equal(t, []byte("true")) {
		return true, nil
	}
	if bytes.Equal(t, []byte("false")) {
		return false, nil
	}
	ie := invalidArgsError(c.Name, c.Key, invalidTypeErr(t, "a boolean"))
	return false, &ie
}

func parseSignedInt(raw json.RawMessage, bits int, expected string) (int64, error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || (t[0] != '-' && (t[0] < '0' || t[0] > '9')) {
		return 0, invalidTypeErr(t, expected)
	}
	if bytes.ContainsAny(t, ".eE") {
		return 0, invalidTypeErr(t, expected)
	}
	s := string(t)
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		// Overflow beyond i64: if it's a valid u64 or negative integer, match serde_json invalid value.
		if t[0] == '-' {
			return 0, fmt.Errorf("invalid value: integer `%s`, expected %s", s, expected)
		}
		if _, uerr := strconv.ParseUint(s, 10, 64); uerr == nil {
			return 0, fmt.Errorf("invalid value: integer `%s`, expected %s", s, expected)
		}
		return 0, invalidTypeErr(t, expected)
	}
	minV := -(int64(1) << (bits - 1))
	maxV := (int64(1) << (bits - 1)) - 1
	if bits == 64 {
		minV = math.MinInt64
		maxV = math.MaxInt64
	}
	if v < minV || v > maxV {
		return 0, fmt.Errorf("invalid value: integer `%s`, expected %s", s, expected)
	}
	return v, nil
}

func parseUnsignedInt(raw json.RawMessage, bits int, expected string) (uint64, error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || (t[0] != '-' && (t[0] < '0' || t[0] > '9')) {
		return 0, invalidTypeErr(t, expected)
	}
	if bytes.ContainsAny(t, ".eE") {
		return 0, invalidTypeErr(t, expected)
	}
	s := string(t)
	if t[0] == '-' {
		return 0, fmt.Errorf("invalid value: integer `%s`, expected %s", s, expected)
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, invalidTypeErr(t, expected)
	}
	var maxV uint64 = math.MaxUint64
	if bits < 64 {
		maxV = (uint64(1) << bits) - 1
	}
	if v > maxV {
		return 0, fmt.Errorf("invalid value: integer `%s`, expected %s", s, expected)
	}
	return v, nil
}

func (c CommandItem) DeserializeI8() (int8, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	v, err := parseSignedInt(raw, 8, "i8")
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	return int8(v), nil
}

func (c CommandItem) DeserializeI16() (int16, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	v, err := parseSignedInt(raw, 16, "i16")
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	return int16(v), nil
}

func (c CommandItem) DeserializeI32() (int32, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	v, err := parseSignedInt(raw, 32, "i32")
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	return int32(v), nil
}

func (c CommandItem) DeserializeI64() (int64, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	v, err := parseSignedInt(raw, 64, "i64")
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	return v, nil
}

func (c CommandItem) DeserializeU8() (uint8, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	v, err := parseUnsignedInt(raw, 8, "u8")
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	return uint8(v), nil
}

func (c CommandItem) DeserializeU16() (uint16, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	v, err := parseUnsignedInt(raw, 16, "u16")
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	return uint16(v), nil
}

func (c CommandItem) DeserializeU32() (uint32, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	v, err := parseUnsignedInt(raw, 32, "u32")
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	return uint32(v), nil
}

func (c CommandItem) DeserializeU64() (uint64, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	v, err := parseUnsignedInt(raw, 64, "u64")
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	return v, nil
}

func (c CommandItem) DeserializeF64() (float64, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || (t[0] != '-' && (t[0] < '0' || t[0] > '9')) {
		ie := invalidArgsError(c.Name, c.Key, invalidTypeErr(t, "f64"))
		return 0, &ie
	}
	v, err := strconv.ParseFloat(string(t), 64)
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, invalidTypeErr(t, "f64"))
		return 0, &ie
	}
	return v, nil
}

func (c CommandItem) DeserializeF32() (float32, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || (t[0] != '-' && (t[0] < '0' || t[0] > '9')) {
		ie := invalidArgsError(c.Name, c.Key, invalidTypeErr(t, "f32"))
		return 0, &ie
	}
	v, err := strconv.ParseFloat(string(t), 64)
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, invalidTypeErr(t, "f32"))
		return 0, &ie
	}
	return float32(v), nil
}

// DeserializeString mirrors CommandItem::deserialize_string / deserialize_str.
func (c CommandItem) DeserializeString() (string, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return "", &ie
	}
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '"' {
		ie := invalidArgsError(c.Name, c.Key, invalidTypeErr(t, "a string"))
		return "", &ie
	}
	var s string
	if err := json.Unmarshal(t, &s); err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return "", &ie
	}
	return s, nil
}

// DeserializeChar mirrors CommandItem::deserialize_char.
func (c CommandItem) DeserializeChar() (rune, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '"' {
		ie := invalidArgsError(c.Name, c.Key, invalidTypeErr(t, "a character"))
		return 0, &ie
	}
	var s string
	if err := json.Unmarshal(t, &s); err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	r, err := rustChar(s)
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return 0, &ie
	}
	return r, nil
}

// A Rust char is one Unicode scalar value, independent of its UTF-8
// length or the number of scalars used to display a single grapheme.
func rustChar(s string) (rune, error) {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || n != len(s) || (r == utf8.RuneError && n == 1) {
		return 0, fmt.Errorf("invalid value: string %s, expected a character", debugString(s))
	}
	return r, nil
}

// DeserializeBytes mirrors CommandItem::deserialize_bytes / deserialize_byte_buf.
// serde_json::Value deserializes bytes from either a string or a sequence of u8.
func (c CommandItem) DeserializeBytes() ([]byte, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return nil, &ie
	}
	t := bytes.TrimSpace(raw)
	if len(t) > 0 && t[0] == '"' {
		var s string
		if err := json.Unmarshal(t, &s); err != nil {
			ie := invalidArgsError(c.Name, c.Key, err)
			return nil, &ie
		}
		return []byte(s), nil
	}
	if len(t) > 0 && t[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(t, &items); err != nil {
			ie := invalidArgsError(c.Name, c.Key, err)
			return nil, &ie
		}
		out := make([]byte, len(items))
		for i, item := range items {
			v, err := parseUnsignedInt(item, 8, "u8")
			if err != nil {
				ie := invalidArgsError(c.Name, c.Key, err)
				return nil, &ie
			}
			out[i] = byte(v)
		}
		return out, nil
	}
	ie := invalidArgsError(c.Name, c.Key, invalidTypeErr(t, "byte array"))
	return nil, &ie
}

// DeserializeUnit mirrors CommandItem::deserialize_unit.
func (c CommandItem) DeserializeUnit() *InvokeError {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return &ie
	}
	t := bytes.TrimSpace(raw)
	if !bytes.Equal(t, []byte("null")) {
		ie := invalidArgsError(c.Name, c.Key, invalidTypeErr(t, "unit"))
		return &ie
	}
	return nil
}

// DeserializeAny mirrors CommandItem::deserialize_any (returns raw JSON value).
func (c CommandItem) DeserializeAny() (json.RawMessage, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return nil, &ie
	}
	return raw, nil
}

// DeserializeIgnoredAny mirrors CommandItem::deserialize_ignored_any.
// Still checks empty key / Raw payload / missing key via DeserializeJSON.
func (c CommandItem) DeserializeIgnoredAny() *InvokeError {
	if _, err := c.DeserializeJSON(); err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return &ie
	}
	return nil
}

// DeserializeSeq mirrors CommandItem::deserialize_seq.
func (c CommandItem) DeserializeSeq() ([]json.RawMessage, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return nil, &ie
	}
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '[' {
		ie := invalidArgsError(c.Name, c.Key, invalidTypeErr(t, "a sequence"))
		return nil, &ie
	}
	var out []json.RawMessage
	if err := json.Unmarshal(t, &out); err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return nil, &ie
	}
	return out, nil
}

// DeserializeMap mirrors CommandItem::deserialize_map.
func (c CommandItem) DeserializeMap() (map[string]json.RawMessage, *InvokeError) {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return nil, &ie
	}
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '{' {
		ie := invalidArgsError(c.Name, c.Key, invalidTypeErr(t, "a map"))
		return nil, &ie
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(t, &out); err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return nil, &ie
	}
	return out, nil
}

// DebugString formats s using Rust's str Debug escaping, including \0 and \u{...}.
func DebugString(s string) string { return debugString(s) }

// Serde's Unexpected::Str uses Rust Debug, including \0 and \u{...}.
func debugString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case 0:
			b.WriteString(`\0`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			if unicode.IsPrint(r) && !unicode.In(r, unicode.Mn, unicode.Me) {
				b.WriteRune(r)
			} else {
				fmt.Fprintf(&b, `\u{%x}`, r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

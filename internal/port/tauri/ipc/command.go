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
//     * primitive type mismatches produced by the typed Deserialize* helpers:
//       "invalid type: {got}, expected {expected}"
//     * integer out-of-range produced by the typed Deserialize* helpers:
//       "invalid value: integer `{n}`, expected {expected}"
//   - Cannot match verbatim in generic Go decoding:
//     * Arbitrary struct/enum/tuple/map decoding through encoding/json.Unmarshal
//       produces Go's error wording (e.g. "json: cannot unmarshal ...") rather
//       than serde_json's derived visitor messages (missing field, unknown
//       variant, trailing characters, or line/column suffixes).
//     * serde_json accepts arbitrary-precision i128/u128; Go helpers stop at
//       int64/uint64.
//     * The Rust-only autoref specialization module `private` (command.rs:195-332)
//       is a compile-time macro dispatch aid with no runtime representation in Go.
//       It is represented here as comment-documented ledger entries.

package ipc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"unicode/utf8"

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
	if c.Key == "" {
		return nil, fmt.Errorf("command %s has an argument with no name with a non-optional value", c.Name)
	}
	if c.Message == nil {
		return nil, fmt.Errorf("command %s missing required key %s", c.Name, c.Key)
	}
	switch c.Message.payload.Kind {
	case InvokeBodyRaw:
		return nil, fmt.Errorf("command %s expected a value for key %s but the IPC call used a bytes payload", c.Name, c.Key)
	case InvokeBodyJSON:
		raw := c.Message.payload.JSON
		if len(bytes.TrimSpace(raw)) == 0 {
			return nil, fmt.Errorf("command %s missing required key %s", c.Name, c.Key)
		}
		val, ok := lookupJSONObjectKey(raw, c.Key)
		if !ok {
			return nil, fmt.Errorf("command %s missing required key %s", c.Name, c.Key)
		}
		return val, nil
	default:
		return nil, fmt.Errorf("command %s missing required key %s", c.Name, c.Key)
	}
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
	if c.Message == nil {
		return nil, false, nil
	}
	switch c.Message.payload.Kind {
	case InvokeBodyRaw:
		return nil, false, fmt.Errorf("command %s expected a value for key %s but the IPC call used a bytes payload", c.Name, c.Key)
	case InvokeBodyJSON:
		raw := c.Message.payload.JSON
		if len(bytes.TrimSpace(raw)) == 0 {
			return nil, false, nil
		}
		val, ok := lookupJSONObjectKey(raw, c.Key)
		if !ok {
			return nil, false, nil
		}
		if bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
			return nil, false, nil
		}
		return val, true, nil
	default:
		return nil, false, nil
	}
}

// lookupJSONObjectKey extracts key from raw if raw is a valid JSON object
// containing key. Returns (nil, false) for non-objects or missing keys,
// matching serde_json::Value::get.
func lookupJSONObjectKey(raw json.RawMessage, key string) (json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, false
	}
	val, ok := obj[key]
	if !ok {
		return nil, false
	}
	return val, true
}

// CommandArgFromJSON mirrors impl<D: Deserialize> CommandArg for D (command.rs:74-81).
// For arbitrary structs/maps/enums, Go's encoding/json error text replaces
// serde_json's derived error text (see file header).
func CommandArgFromJSON(c CommandItem, dst any) *InvokeError {
	raw, err := c.DeserializeJSON()
	if err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return &ie
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		ie := invalidArgsError(c.Name, c.Key, err)
		return &ie
	}
	return nil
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
			return fmt.Sprintf("string %q", s)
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

func formatSerdeFloatUnexpected(f float64) string {
	return strconv.FormatFloat(f, 'g', -1, 64)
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
	if utf8.RuneCountInString(s) != 1 {
		ie := invalidArgsError(c.Name, c.Key, fmt.Errorf("invalid value: string %q, expected a character", s))
		return 0, &ie
	}
	r, _ := utf8.DecodeRuneInString(s)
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

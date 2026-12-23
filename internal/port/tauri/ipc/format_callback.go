// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// Copyright (c) 2021 Chip Reed
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/ipc/format_callback.rs and
// serialize-to-javascript 0.1.2, src/lib.rs::escape_json_parse.

package ipc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// MaxJSONStrLen mirrors MAX_JSON_STR_LEN (2^30 - 2).
const MaxJSONStrLen = (1 << 30) - 2

// MinJSONParseLen mirrors MIN_JSON_PARSE_LEN (10 KiB).
const MinJSONParseLen = 10_240

// FreezeReviver mirrors serialize_to_javascript::FREEZE_REVIVER.
const FreezeReviver = ",(_,v)=>Object.freeze(v)"

// CallbackFn mirrors crate::ipc::CallbackFn(u32).
type CallbackFn uint32

// SerializeOptions mirrors serialize_to_javascript::Options.
type SerializeOptions struct {
	Freeze bool
}

// EscapeJSONParse translates serialize_to_javascript::escape_json_parse.
// Escapes only '\\' and '\” inside a single-quoted JSON.parse('...') call.
// Literal U+2028/U+2029 are NOT escaped, matching serialize-to-javascript 0.1.2.
func EscapeJSONParse(rawJSON string, opts SerializeOptions) string {
	var b strings.Builder
	b.Grow(14 + len(rawJSON))
	b.WriteString("JSON.parse('")
	last := 0
	for i := 0; i < len(rawJSON); i++ {
		if rawJSON[i] == '\\' || rawJSON[i] == '\'' {
			b.WriteString(rawJSON[last:i])
			b.WriteByte('\\')
			last = i
		}
	}
	b.WriteString(rawJSON[last:])
	b.WriteByte('\'')
	if opts.Freeze {
		b.WriteString(FreezeReviver)
	}
	b.WriteByte(')')
	return b.String()
}

// SerializeJSWith translates serialize_js_with.
func SerializeJSWith(jsonString string, opts SerializeOptions, cb func(string) string) (string, error) {
	if !json.Valid([]byte(jsonString)) {
		return "", fmt.Errorf("invalid JSON value")
	}
	// serde_json::value::RawValue::from_string keeps raw JSON after trimming whitespace.
	trimmed := strings.TrimSpace(jsonString)
	if len(trimmed) == 0 {
		return "", fmt.Errorf("empty JSON value")
	}
	first := trimmed[0]
	if len(trimmed) > MinJSONParseLen && (first == '{' || first == '[') {
		serialized := EscapeJSONParse(trimmed, opts)
		if len(serialized) < MaxJSONStrLen {
			return cb(serialized), nil
		}
		return cb(trimmed), nil
	}
	return cb(trimmed), nil
}

// Format translates format_callback::format using compact JSON without HTML escaping
// and with literal UTF-8 U+2028/U+2029.
//
// Known differences from Rust's serde_json::to_string:
//   - NaN / Inf: Rust emits null; Go encoding/json returns an error.
//   - []byte: Rust emits a JSON array of numbers ([1,2,3]); Go emits base64 ("AQID").
//   - nil slice: Rust Vec::new() emits []; Go emits null.
//   - Whole-number floats (e.g. float64(1.0)): Rust emits 1.0; Go emits 1.
//   - Deeply nested raw JSON (>10,000 levels) in FormatRaw: Rust accepts it; Go's
//     encoding/json.Valid rejects it.
func Format(fn CallbackFn, arg any) (string, error) {
	raw, err := marshalSerdeCompatible(arg)
	if err != nil {
		return "", err
	}
	return FormatRaw(fn, raw)
}

// FormatRaw translates format_callback::format_raw.
func FormatRaw(fn CallbackFn, jsonString string) (string, error) {
	id := uint32(fn)
	return SerializeJSWith(jsonString, SerializeOptions{}, func(arg string) string {
		return FormatRawJS(id, arg)
	})
}

// FormatRawJS translates format_callback::format_raw_js.
func FormatRawJS(callbackID uint32, js string) string {
	return fmt.Sprintf("window.__TAURI_INTERNALS__.runCallback(%d, %s)", callbackID, js)
}

// FormatResult translates format_callback::format_result.
func FormatResult(ok bool, res any, errVal any, successCallback, errorCallback CallbackFn) (string, error) {
	if ok {
		return Format(successCallback, res)
	}
	return Format(errorCallback, errVal)
}

// FormatResultRaw translates format_callback::format_result_raw.
func FormatResultRaw(ok bool, resJSON string, errJSON string, successCallback, errorCallback CallbackFn) (string, error) {
	if ok {
		return FormatRaw(successCallback, resJSON)
	}
	return FormatRaw(errorCallback, errJSON)
}

// marshalSerdeCompatible matches serde_json::to_string (no HTML escaping of <, >, &,
// no trailing newline, and literal UTF-8 for U+2028/U+2029).
func marshalSerdeCompatible(arg any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(arg); err != nil {
		return "", err
	}
	b := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	// Go's encoding/json escapes U+2028 and U+2029 unconditionally; serde_json emits them literally.
	b = unescapeLineSeparators(b)
	return string(b), nil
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

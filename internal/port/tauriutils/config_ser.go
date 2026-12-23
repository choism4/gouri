// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Deterministic serde_json-compatible serialization for tauri-utils 2.10.4
// config types (no HTML escaping, exact Rust struct field order,
// skip_serializing_none, BTreeMap sorting for Csp/HeaderSource/PluginConfig,
// and `.0` suffix on integral f64 values).

package tauriutils

import (
	"bytes"
	"encoding/json"
	"math"
	"sort"
	"strconv"
)

type jsonBuf struct {
	b bytes.Buffer
}

func (j *jsonBuf) writeByte(c byte)  { j.b.WriteByte(c) }
func (j *jsonBuf) writeRaw(s string) { j.b.WriteString(s) }

func (j *jsonBuf) writeString(s string) {
	// Use encoding/json with SetEscapeHTML(false) to match serde_json's string escaping.
	var tmp bytes.Buffer
	enc := json.NewEncoder(&tmp)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	out := tmp.Bytes()
	// Strip trailing newline added by Encode.
	if len(out) > 0 && out[len(out)-1] == '\n' {
		out = out[:len(out)-1]
	}
	j.b.Write(out)
}

func (j *jsonBuf) writeBool(v bool) {
	if v {
		j.b.WriteString("true")
	} else {
		j.b.WriteString("false")
	}
}

func (j *jsonBuf) writeUint64(v uint64) {
	j.b.WriteString(strconv.FormatUint(v, 10))
}

func (j *jsonBuf) writeInt64(v int64) {
	j.b.WriteString(strconv.FormatInt(v, 10))
}

func formatSerdeFloat64(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "null"
	}
	if f == 0 {
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	abs := math.Abs(f)
	// Match serde_json 1.0.157 / zmij 1.0.23 formatting thresholds:
	// decimal for 1e-5 <= |f| < 1e16, scientific with explicit '+' on
	// non-negative exponents otherwise (e.g. 1e+20, 0.00001).
	if abs >= 1e-5 && abs < 1e16 {
		s := strconv.FormatFloat(f, 'f', -1, 64)
		if !bytes.ContainsRune([]byte(s), '.') {
			s += ".0"
		}
		return s
	}
	s := strconv.FormatFloat(f, 'e', -1, 64)
	eIdx := bytes.IndexByte([]byte(s), 'e')
	if eIdx < 0 {
		if !bytes.ContainsRune([]byte(s), '.') {
			s += ".0"
		}
		return s
	}
	mant := s[:eIdx]
	exp := s[eIdx+1:]
	neg := false
	if len(exp) > 0 && exp[0] == '+' {
		exp = exp[1:]
	} else if len(exp) > 0 && exp[0] == '-' {
		neg = true
		exp = exp[1:]
	}
	for len(exp) > 1 && exp[0] == '0' {
		exp = exp[1:]
	}
	if neg {
		return mant + "e-" + exp
	}
	return mant + "e+" + exp
}

func (j *jsonBuf) writeF64(f float64) {
	j.b.WriteString(formatSerdeFloat64(f))
}

func (j *jsonBuf) writeFieldPrefix(first *bool, name string) {
	if !*first {
		j.writeByte(',')
	}
	*first = false
	j.writeString(name)
	j.writeByte(':')
}

func (j *jsonBuf) writeStringSlice(sl []string) {
	j.writeByte('[')
	for i, s := range sl {
		if i > 0 {
			j.writeByte(',')
		}
		j.writeString(s)
	}
	j.writeByte(']')
}

func (j *jsonBuf) writeStringMapSorted(m map[string]string) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	j.writeByte('{')
	for i, k := range keys {
		if i > 0 {
			j.writeByte(',')
		}
		j.writeString(k)
		j.writeByte(':')
		j.writeString(m[k])
	}
	j.writeByte('}')
}

func (j *jsonBuf) writeAnySorted(v any) {
	switch x := v.(type) {
	case nil:
		j.writeRaw("null")
	case bool:
		j.writeBool(x)
	case int64:
		j.writeInt64(x)
	case uint64:
		j.writeUint64(x)
	case float64:
		j.writeF64(x)
	case string:
		j.writeString(x)
	case []any:
		j.writeByte('[')
		for i, item := range x {
			if i > 0 {
				j.writeByte(',')
			}
			j.writeAnySorted(item)
		}
		j.writeByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		j.writeByte('{')
		for i, k := range keys {
			if i > 0 {
				j.writeByte(',')
			}
			j.writeString(k)
			j.writeByte(':')
			j.writeAnySorted(x[k])
		}
		j.writeByte('}')
	default:
		// Fallback for typed slices/values.
		var tmp bytes.Buffer
		enc := json.NewEncoder(&tmp)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(v)
		out := tmp.Bytes()
		if len(out) > 0 && out[len(out)-1] == '\n' {
			out = out[:len(out)-1]
		}
		j.b.Write(out)
	}
}

func (j *jsonBuf) writeOptString(first *bool, name string, p *string, skipNone bool) {
	if p == nil {
		if !skipNone {
			j.writeFieldPrefix(first, name)
			j.writeRaw("null")
		}
		return
	}
	j.writeFieldPrefix(first, name)
	j.writeString(*p)
}

func (j *jsonBuf) writeOptBool(first *bool, name string, p *bool, skipNone bool) {
	if p == nil {
		if !skipNone {
			j.writeFieldPrefix(first, name)
			j.writeRaw("null")
		}
		return
	}
	j.writeFieldPrefix(first, name)
	j.writeBool(*p)
}

func (j *jsonBuf) writeOptF64(first *bool, name string, p *float64, skipNone bool) {
	if p == nil {
		if !skipNone {
			j.writeFieldPrefix(first, name)
			j.writeRaw("null")
		}
		return
	}
	j.writeFieldPrefix(first, name)
	j.writeF64(*p)
}

func (j *jsonBuf) writeOptU32(first *bool, name string, p *uint32, skipNone bool) {
	if p == nil {
		if !skipNone {
			j.writeFieldPrefix(first, name)
			j.writeRaw("null")
		}
		return
	}
	j.writeFieldPrefix(first, name)
	j.writeUint64(uint64(*p))
}

func (j *jsonBuf) writeOptStringSlice(first *bool, name string, p *[]string, skipNone bool) {
	if p == nil {
		if !skipNone {
			j.writeFieldPrefix(first, name)
			j.writeRaw("null")
		}
		return
	}
	j.writeFieldPrefix(first, name)
	j.writeStringSlice(*p)
}

func (j *jsonBuf) writeOptStringMap(first *bool, name string, p *map[string]string, skipNone bool) {
	if p == nil {
		if !skipNone {
			j.writeFieldPrefix(first, name)
			j.writeRaw("null")
		}
		return
	}
	j.writeFieldPrefix(first, name)
	j.writeStringMapSorted(*p)
}

// MarshalJSONValue marshals a generic JSON value deterministically (sorted keys,
// no HTML escaping, serde_json float formatting).
func MarshalJSONValue(v any) string {
	var j jsonBuf
	j.writeAnySorted(v)
	return j.b.String()
}

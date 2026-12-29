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
	"sort"
	"strconv"

	"github.com/choism4/gouri/internal/port/serdejson"
)

type jsonBuf struct {
	b           bytes.Buffer
	context     *ConfigSchema
	pluginOrder *PluginKeyOrder
}

func (j *jsonBuf) writeByte(c byte)  { j.b.WriteByte(c) }
func (j *jsonBuf) writeRaw(s string) { j.b.WriteString(s) }

func (j *jsonBuf) writeString(s string) { j.b.WriteString(serdejson.Quote(s)) }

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

func formatSerdeFloat64(f float64) string { return serdejson.Float64(f) }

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

func (j *jsonBuf) writeAnySorted(v any) { j.writeAny(v, nil) }

// PluginKeyOrder records only non-default key order, never plugin values.
// A numeric child identifies an array element when the parent is an array.
type PluginKeyOrder struct {
	Keys     []string                   `json:"keys,omitempty"`
	Children map[string]*PluginKeyOrder `json:"children,omitempty"`
}

func (o *PluginKeyOrder) child(key string) *PluginKeyOrder {
	if o == nil {
		return nil
	}
	return o.Children[key]
}

// The generated configuration may have been edited. Emit existing keys
// once, omit deleted keys and sort any additions after the original keys.
func (o *PluginKeyOrder) keys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	var seen map[string]bool
	if o != nil && len(o.Keys) > 0 {
		seen = make(map[string]bool, len(o.Keys))
		for _, key := range o.Keys {
			if _, exists := m[key]; exists && !seen[key] {
				keys = append(keys, key)
				seen[key] = true
			}
		}
	}
	n := len(keys)
	for key := range m {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys[n:])
	return keys
}

func (j *jsonBuf) writeAny(v any, order *PluginKeyOrder) {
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
			var child *PluginKeyOrder
			if order != nil {
				child = order.child(strconv.Itoa(i))
			}
			j.writeAny(item, child)
		}
		j.writeByte(']')
	case map[string]any:
		keys := order.keys(x)
		j.writeByte('{')
		for i, k := range keys {
			if i > 0 {
				j.writeByte(',')
			}
			j.writeString(k)
			j.writeByte(':')
			j.writeAny(x[k], order.child(k))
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

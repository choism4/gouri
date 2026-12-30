// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package acl

import (
	"encoding/json"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/toml"
)

// DocumentTOMLParser adapts internal/port/toml to TOMLParser by decoding
// parsed TOML tables through JSON so acl json tags and custom unmarshalers apply.
type DocumentTOMLParser struct{}

func (DocumentTOMLParser) ParseTOML(data []byte, dst any) error {
	tbl, err := toml.Parse(string(data))
	if err != nil {
		return err
	}
	s, err := serdejson.Marshal(tomlValueToAny(tbl))
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(s), dst)
}

func tomlValueToAny(v toml.Value) any {
	switch x := v.(type) {
	case toml.StringValue:
		return string(x)
	case toml.IntegerValue:
		return int64(x)
	case toml.FloatValue:
		return float64(x)
	case toml.BooleanValue:
		return bool(x)
	case toml.DatetimeValue:
		return toml.Datetime(x).String()
	case *toml.ArrayValue:
		out := make([]any, len(x.Items))
		for i, item := range x.Items {
			out[i] = tomlValueToAny(item)
		}
		return out
	case *toml.Table:
		out := make(map[string]any, x.Len())
		for _, e := range x.Entries() {
			out[e.Key] = tomlValueToAny(e.Value)
		}
		return out
	default:
		return nil
	}
}

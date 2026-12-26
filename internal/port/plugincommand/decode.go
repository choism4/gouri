// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package plugincommand

import (
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Field is a field of a struct, with the place it goes to.
type Field struct {
	name     string
	optional bool
	place    any
}

// Option is a field of the type Option.
func Option(name string, place any) Field { return Field{name, true, place} }

// Default is a field with serde(default).
func Default(name string, place any) Field { return Field{name, false, place} }

// DecodeStruct does what #[derive(Deserialize)] generates for a struct whose fields may all be missing. The value of a
// missing field stays as it is.
func DecodeStruct(data []byte, name string, fields ...Field) error {
	names := make([]serdejson.Field, len(fields))
	for i, f := range fields {
		names[i] = serdejson.Field{Name: f.name, Optional: f.optional, Default: !f.optional}
	}
	if v, err := serdejson.Parse(data); err != nil {
		return err
	} else if _, object := v.(*serdejson.Object); !object {
		if _, sequence := v.([]any); !sequence {
			return ipc.InvalidType(v, "struct "+name)
		}
	}
	values, err := serdejson.DecodeNamedStruct(data, name, names...)
	if err != nil {
		return err
	}
	for _, f := range fields {
		if v, ok := values[f.name]; ok {
			if err := ipc.DecodeValue(v, f.place); err != nil {
				return err
			}
		}
	}
	return nil
}

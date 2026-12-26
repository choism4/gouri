// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package plugincommand

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Field is a field of a struct, with the place it goes to.
type Field struct {
	name               string
	optional, required bool
	place              any
}

// Required is a field that must be there.
func Required(name string, place any) Field { return Field{name, false, true, place} }

// Option is a field of the type Option.
func Option(name string, place any) Field { return Field{name, true, false, place} }

// Default is a field with serde(default).
func Default(name string, place any) Field { return Field{name, false, false, place} }

// DecodeStruct does what #[derive(Deserialize)] generates for a struct. The value of a missing field stays as it is.
func DecodeStruct(data []byte, name string, fields ...Field) error {
	names := make([]serdejson.Field, len(fields))
	for i, f := range fields {
		names[i] = serdejson.Field{Name: f.name, Optional: f.optional, Default: !f.optional && !f.required}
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

// Variant reads the variant of an enum as serde_json does from a Value: a string, or a map with one key. The
// content is nil for a string.
func Variant(data []byte) (name string, content any, unit bool, err error) {
	v, err := serdejson.Parse(data)
	if err != nil {
		return "", nil, false, err
	}
	switch v := v.(type) {
	case string:
		return v, nil, true, nil
	case *serdejson.Object:
		if len(v.Pairs) != 1 {
			return "", nil, false, errors.New("invalid value: map, expected map with a single key")
		}
		return v.Pairs[0].Key, v.Pairs[0].Val, false, nil
	default:
		return "", nil, false, ipc.InvalidType(v, "string or map")
	}
}

// UnknownVariant is the error of a name that no variant has.
func UnknownVariant(name string, known []string) error {
	quoted := make([]string, len(known))
	for i, k := range known {
		quoted[i] = "`" + k + "`"
	}
	expected := "one of " + strings.Join(quoted, ", ")
	if len(known) == 2 {
		expected = quoted[0] + " or " + quoted[1]
	}
	return fmt.Errorf("unknown variant `%s`, expected %s", name, expected)
}

// DecodeUnit reads an enum that has only unit variants.
func DecodeUnit(data []byte, dst *string, known ...string) error {
	name, content, _, err := Variant(data)
	if err != nil {
		return err
	}
	if !slices.Contains(known, name) {
		return UnknownVariant(name, known)
	}
	if content != nil {
		return ipc.InvalidType(content, "unit")
	}
	*dst = name
	return nil
}

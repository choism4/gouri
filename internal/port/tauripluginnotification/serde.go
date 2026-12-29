// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauripluginnotification

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// decodeStruct is what #[derive(Deserialize)] generates for the struct of Rust called name, reading a
// serde_json::Value. A pointer is an Option, and `serde:"default"` is #[serde(default)]: out already
// holds the default.
func decodeStruct(data []byte, name string, out any) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return decodeStructValue(v, name, out)
}

func decodeStructValue(v any, name string, out any) error {
	return decodeStructFields(v, name, out, reflect.TypeOf(out).Elem().NumField())
}

func decodeStructFields(v any, name string, out any, count int) error {
	dst := reflect.ValueOf(out).Elem()
	typ := dst.Type()
	fields := make(map[string]int, count)
	for i := range count {
		fields[typ.Field(i).Tag.Get("json")] = i
	}
	hasDefault := func(i int) bool { return typ.Field(i).Tag.Get("serde") == "default" }
	switch x := v.(type) {
	case []any:
		for i := range count {
			if i < len(x) {
				if err := ipc.DecodeValue(x[i], dst.Field(i).Addr().Interface()); err != nil {
					return err
				}
			} else if !hasDefault(i) {
				plural := "s"
				if count == 1 {
					plural = ""
				}
				return fmt.Errorf("invalid length %d, expected struct %s with %d element%s", i, name, count, plural)
			}
		}
		if len(x) > count {
			return fmt.Errorf("invalid length %d, expected fewer elements in array", len(x))
		}
	case *serdejson.Object:
		seen := make(map[int]bool, len(x.Pairs))
		for _, p := range x.Pairs {
			i, known := fields[p.Key]
			if !known {
				continue
			}
			if seen[i] {
				return fmt.Errorf("duplicate field `%s`", p.Key)
			}
			seen[i] = true
			if err := ipc.DecodeValue(p.Val, dst.Field(i).Addr().Interface()); err != nil {
				return err
			}
		}
		for i := range count {
			if !seen[i] && !hasDefault(i) && typ.Field(i).Type.Kind() != reflect.Pointer {
				return fmt.Errorf("missing field `%s`", typ.Field(i).Tag.Get("json"))
			}
		}
	default:
		return ipc.InvalidType(v, "struct "+name)
	}
	return nil
}

// decodeVariant is what #[derive(Deserialize)] generates for an enum whose variants all have named
// fields, with the variant as the only key. It returns the variant and its fields.
func decodeVariant(v any, variants ...string) (string, *serdejson.Object, error) {
	known := func(name string) error {
		for _, variant := range variants {
			if name == variant {
				return nil
			}
		}
		return fmt.Errorf("unknown variant `%s`, expected one of `%s`", name, strings.Join(variants, "`, `"))
	}
	switch x := v.(type) {
	case string:
		if err := known(x); err != nil {
			return "", nil, err
		}
		return "", nil, errors.New("invalid type: unit variant, expected struct variant")
	case *serdejson.Object:
		if len(x.Pairs) != 1 {
			return "", nil, errors.New("invalid value: map, expected map with a single key")
		}
		p := x.Pairs[0]
		if err := known(p.Key); err != nil {
			return "", nil, err
		}
		content, ok := p.Val.(*serdejson.Object)
		if !ok {
			return "", nil, ipc.InvalidType(p.Val, "struct variant")
		}
		return p.Key, content, nil
	default:
		return "", nil, ipc.InvalidType(v, "string or map")
	}
}

// toValue is serde_json::to_value.
func toValue(v any) (any, error) {
	text, err := serdejson.Marshal(v)
	if err != nil {
		return nil, err
	}
	tree, err := serdejson.Parse([]byte(text))
	return serdejson.Generic(tree), err
}

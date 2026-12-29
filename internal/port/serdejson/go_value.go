// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package serdejson

import (
	"encoding"
	"encoding/json"
	"reflect"
	"strings"
)

// ValueFromGo constructs a serde_json::Value from native application
// values. A file parser may round a decimal differently, but a typed
// float is already rounded and must not go through that conversion.
// Keep the shape of encoding/json for byte slices, nil slices, custom
// codecs and structs with Go-specific field resolution.
func (f Features) ValueFromGo(v any) (any, error) {
	f.FloatRoundtrip = true
	e := encoder{active: make(map[visit]bool), features: f, fromGo: true}
	if err := e.write(reflect.ValueOf(v)); err != nil {
		return nil, err
	}
	return f.ParseValue([]byte(e.String()))
}

func goCodec(t reflect.Type) bool {
	return t.NumMethod() != 0 && (t.Implements(reflect.TypeFor[json.Marshaler]()) || t.Implements(reflect.TypeFor[encoding.TextMarshaler]()))
}

// Write a Go-specific representation verbatim, then let ValueFromGo
// parse it together with the rest of the value. Call custom codecs once.
func (e *encoder) goRepresentation(v reflect.Value) (bool, error) {
	if v.Kind() != reflect.Pointer && v.CanAddr() && goCodec(v.Addr().Type()) {
		v = v.Addr()
	} else if !goCodec(v.Type()) && !goShape(v) {
		return false, nil
	}
	b, err := json.Marshal(v.Interface())
	if err == nil {
		e.Write(b)
	}
	return true, err
}

func goShape(v reflect.Value) bool {
	if v.Type() == reflect.TypeFor[json.Number]() {
		return true
	}
	switch v.Kind() {
	case reflect.Slice:
		return v.IsNil() || v.Type().Elem().Kind() == reflect.Uint8
	case reflect.Map:
		return v.Type().Key().Kind() != reflect.String
	case reflect.Struct:
		names := map[string]bool{}
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if f.Anonymous {
				return true
			}
			if !f.IsExported() {
				continue
			}
			name, opts, hasOpts := strings.Cut(f.Tag.Get("json"), ",")
			if hasOpts && (opts != "omitempty" || name == "-") {
				return true
			}
			if name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			if names[name] || strings.ContainsAny(name, "\\\"") {
				return true
			}
			names[name] = true
		}
	}
	return false
}

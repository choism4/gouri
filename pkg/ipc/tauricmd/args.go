// Package tauricmd decodes arguments for migrated application commands using
// Tauri's CommandItem rules. Native Go bindings keep their own JSON contract.
package tauricmd

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/taurierr"
)

// Args holds the original JSON message for one call. The diagnostic name
// comes from the command macro and can include a quoted rename literal.
type Args struct {
	name   string
	fields map[string]any
	err    error
}

// NewArgs reads the message once, using exact keys as in serde_json::Value.
// These application arguments have no competing case-insensitive Go binding.
func NewArgs(name string, payload json.RawMessage) Args {
	a := Args{name: name}
	if len(payload) == 0 {
		return a
	}
	value, err := serdejson.Parse(payload)
	a.err = err
	if obj, ok := value.(*serdejson.Object); ok {
		a.fields = make(map[string]any, len(obj.Pairs))
		for _, pair := range obj.Pairs {
			a.fields[pair.Key] = pair.Val
		}
	}
	return a
}

// Decode reads one named argument, preserving the distinction between a
// required value and a missing or null Option. The generated code calls it
// in source order, so a bad call reports the same first error as Rust.
func (a *Args) Decode(key, rustType string, dst any) error {
	invalid := func(err error) error {
		return &taurierr.Error{Kind: taurierr.ErrKindInvalidArgs, Arg0: a.name, Arg1: key, Cause: err}
	}
	if a.err != nil {
		return invalid(a.err)
	}
	out := reflect.ValueOf(dst)
	if out.Kind() != reflect.Pointer || out.IsNil() {
		return invalid(fmt.Errorf("expected a destination pointer"))
	}
	field := out.Elem()
	value, ok := a.fields[key]
	if !ok && field.Kind() != reflect.Pointer {
		return invalid(fmt.Errorf("command %s missing required key %s", a.name, key))
	}
	// The generated signatures use Go int and uint for the smaller Rust
	// integers. Deserialize at the original width before widening the value.
	typ := wireInteger(rustType, field.Type())
	if typ == nil {
		typ = field.Type()
	}
	tmp := reflect.New(typ)
	if err := port.DecodeValue(value, tmp.Interface()); err != nil {
		return invalid(err)
	}
	val := tmp.Elem()
	if typ == field.Type() {
		field.Set(val)
		return nil
	}
	if typ.Kind() == reflect.Pointer {
		if val.IsNil() {
			field.SetZero()
			return nil
		}
		field.Set(reflect.New(field.Type().Elem()))
		field = field.Elem()
		val = val.Elem()
	}
	field.Set(val.Convert(field.Type()))
	return nil
}

func wireInteger(rustType string, t reflect.Type) reflect.Type {
	raw := strings.TrimSpace(rustType)
	optional := t.Kind() == reflect.Pointer
	if optional {
		t = t.Elem()
		_, inner, found := strings.Cut(raw, "<")
		if !found {
			return nil
		}
		raw = strings.TrimSpace(strings.TrimSuffix(inner, ">"))
	}
	var typ reflect.Type
	switch raw {
	case "i8":
		typ = reflect.TypeFor[int8]()
	case "i16":
		typ = reflect.TypeFor[int16]()
	case "i32":
		typ = reflect.TypeFor[int32]()
	case "u8":
		typ = reflect.TypeFor[uint8]()
	case "u16":
		typ = reflect.TypeFor[uint16]()
	case "u32":
		typ = reflect.TypeFor[uint32]()
	default:
		return nil
	}
	if !(t.Kind() == reflect.Int || t.Kind() == reflect.Uint) || !typ.ConvertibleTo(t) {
		return nil
	}
	if optional {
		return reflect.PointerTo(typ)
	}
	return typ
}

// ByteVector keeps a serialized Vec<u8> a JSON sequence, including when the
// Go slice is nil. A raw IPC response is a different Rust return type.
func ByteVector(data []byte) json.RawMessage {
	b := make([]byte, 1, 2+len(data)*4)
	b[0] = '['
	for i, n := range data {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendUint(b, uint64(n), 10)
	}
	return append(b, ']')
}

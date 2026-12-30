package tauricmd

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Field describes a deserializable field in a generated struct. Dest points
// into a new value. DefaultJSON, when present, is a serialized Rust literal.
type Field struct {
	Name        string
	Dest        any
	Aliases     []string
	Integer     string // Original integer widths or char, including map key hints.
	Default     bool
	Required    bool // a custom deserializer requires the key even for an Option
	DefaultJSON string
	Flatten     bool
	Keys        []string // named keys consumed by a flattened struct
}

func (f Field) decode(value any) error {
	return port.DecodeValueWithInteger(value, f.Dest, f.Integer)
}

func (f Field) missing() error {
	if f.DefaultJSON != "" {
		value, err := serdejson.Parse([]byte(f.DefaultJSON))
		if err != nil {
			return err
		}
		return f.decode(value)
	}
	v := reflect.ValueOf(f.Dest).Elem()
	if !f.Default {
		if v.Kind() == reflect.Pointer && !f.Required {
			return nil
		}
		return fmt.Errorf("missing field `%s`", f.Name)
	}
	// Rust's empty collections must remain [] and {} on the way back.
	switch v.Kind() {
	case reflect.String:
		switch f.Integer {
		case "char":
			v.SetString("\x00")
		case "NaiveDate":
			v.SetString("1970-01-01")
		case "NaiveTime":
			v.SetString("00:00:00")
		case "NaiveDateTime":
			v.SetString("1970-01-01T00:00:00")
		case "DateTimeUtc", "DateTimeFixedOffset", "DateTimeLocal":
			// chrono defaults to the Unix epoch, expressed in the field's zone.
			return f.decode("1970-01-01T00:00:00Z")
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 0, 0))
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
	}
	return nil
}

// Value carries a parsed command argument through generated Serde visitors.
// Its members can include numbers outside the range of a Go float64.
type Value = port.JSONValue

// Unmarshal parses JSON supplied to a generated type outside a command.
// In a command the visitor instead receives the original parsed Value.
func Unmarshal(data []byte, dst interface{ UnmarshalTauriValue(Value) error }) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return dst.UnmarshalTauriValue(Value{Value: v})
}

// DecodeTuple reads the positional fields of a Rust tuple. Even an
// Option occupies one slot. Decode supplied values before checking for
// missing or excess elements, as in Serde's tuple visitor.
func DecodeTuple(data []byte, fields ...Field) error {
	return decodeSequence(data, "", fields)
}

// DecodeTupleStruct accepts an array, with Serde defaults for missing
// trailing fields. A tuple struct with no fields is still an array.
func DecodeTupleStruct(data []byte, name string, fields ...Field) error {
	return decodeSequence(data, "tuple struct "+name, fields)
}

// DecodeNewtype decodes the inner value of a one-field tuple struct or
// a transparent struct directly, with no intervening object or array.
func DecodeNewtype(data []byte, field Field) error {
	value, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return DecodeNewtypeValue(Value{Value: value}, field)
}

// DecodeNewtypeValue is DecodeNewtype for a parsed command argument.
func DecodeNewtypeValue(input Value, field Field) error {
	value := input.Value
	if dst := reflect.ValueOf(field.Dest); dst.Kind() != reflect.Pointer || dst.IsNil() {
		return fmt.Errorf("newtype field needs a destination pointer")
	}
	return field.decode(value)
}

// DecodeUnitStruct accepts only JSON null, as for Rust's `struct Marker;`.
func DecodeUnitStruct(data []byte, name string) error {
	value, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return DecodeUnitStructValue(Value{Value: value}, name)
}

// DecodeUnitStructValue is DecodeUnitStruct for a parsed command argument.
func DecodeUnitStructValue(input Value, name string) error {
	value := input.Value
	if value != nil {
		return port.InvalidType(value, "unit struct "+name)
	}
	return nil
}

func decodeSequence(data []byte, name string, fields []Field) error {
	value, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return decodeSequenceValue(value, name, fields)
}

// DecodeTupleValue is DecodeTuple for a parsed command argument.
func DecodeTupleValue(input Value, fields ...Field) error {
	return decodeSequenceValue(input.Value, "", fields)
}

// DecodeTupleStructValue is DecodeTupleStruct for a parsed command argument.
func DecodeTupleStructValue(input Value, name string, fields ...Field) error {
	return decodeSequenceValue(input.Value, "tuple struct "+name, fields)
}

func decodeSequenceValue(value any, name string, fields []Field) error {
	seq, ok := value.([]any)
	if !ok {
		if name == "" {
			name = fmt.Sprintf("a tuple of size %d", len(fields))
		}
		return port.InvalidType(value, name)
	}
	return decodeElements(seq, name, fields)
}

func decodeElements(seq []any, name string, fields []Field) error {
	for i, f := range fields {
		dst := reflect.ValueOf(f.Dest)
		if dst.Kind() != reflect.Pointer || dst.IsNil() {
			return fmt.Errorf("tuple field %d needs a destination pointer", i)
		}
		if i < len(seq) {
			if err := f.decode(seq[i]); err != nil {
				return err
			}
		} else if name == "" {
			return fmt.Errorf("invalid length %d, expected a tuple of size %d", i, len(fields))
		} else if !f.Default {
			return missingElement(i, name, len(fields))
		} else if err := f.missing(); err != nil {
			return err
		}
	}
	if len(seq) > len(fields) {
		return fmt.Errorf("invalid length %d, expected fewer elements in array", len(seq))
	}
	return nil
}

func missingElement(index int, name string, count int) error {
	noun := "elements"
	if count == 1 {
		noun = "element"
	}
	return fmt.Errorf("invalid length %d, expected %s with %d %s", index, name, count, noun)
}

// DecodeStruct handles serde's field aliases and defaults, including
// positional input. A value explicitly set to null still goes through its
// type's decoder. Assignment to the live struct is left to the caller.
func DecodeStruct(data []byte, name string, denyUnknown bool, fields ...Field) error {
	value, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return DecodeStructValue(Value{Value: value}, name, denyUnknown, fields...)
}

// DecodeStructValue is DecodeStruct for a parsed command argument.
func DecodeStructValue(input Value, name string, denyUnknown bool, fields ...Field) error {
	value := input.Value
	return decodeStruct(value, "struct "+name, denyUnknown, fields, false)
}

func decodeStruct(value any, expectedType string, denyUnknown bool, fields []Field, variant bool) error {
	names := make(map[string]int, len(fields))
	var expected []string
	var flat []Field
	var regular []Field
	for _, f := range fields {
		dst := reflect.ValueOf(f.Dest)
		if dst.Kind() != reflect.Pointer || dst.IsNil() {
			return fmt.Errorf("field %s needs a destination pointer", f.Name)
		}
		if f.Flatten {
			flat = append(flat, f)
			continue
		}
		keys := append([]string{f.Name}, f.Aliases...)
		slices.Sort(keys)
		for _, key := range keys {
			names[key] = len(regular)
			if denyUnknown {
				expected = append(expected, "`"+key+"`")
			}
		}
		regular = append(regular, f)
	}
	if seq, ok := value.([]any); ok && len(flat) == 0 {
		if variant && len(seq) > len(regular) {
			if err := decodeElements(seq[:len(regular)], expectedType, regular); err != nil {
				return err
			}
			return excessSequence(len(seq), len(regular))
		}
		return decodeElements(seq, expectedType, regular)
	}
	obj, ok := value.(*serdejson.Object)
	if !ok {
		return port.InvalidType(value, expectedType)
	}
	seen := make([]bool, len(regular))
	var rest serdejson.Object
	for _, pair := range obj.Pairs {
		i, ok := names[pair.Key]
		if !ok {
			if len(flat) > 0 {
				rest.Pairs = append(rest.Pairs, pair)
			} else if denyUnknown {
				_, err := serdejson.MatchFields(&serdejson.Object{Pairs: []serdejson.Pair{pair}}, nil, strings.Join(expected, ", "), true)
				return err
			}
			continue
		}
		f := regular[i]
		if seen[i] {
			return fmt.Errorf("duplicate field `%s`", f.Name)
		}
		seen[i] = true
		if err := f.decode(pair.Val); err != nil {
			return err
		}
	}
	for i, f := range regular {
		if !seen[i] {
			if err := f.missing(); err != nil {
				return err
			}
		}
	}
	for _, f := range flat {
		if err := f.decode(&rest); err != nil {
			return err
		}
		if len(f.Keys) > 0 {
			rest.Pairs = slices.DeleteFunc(rest.Pairs, func(p serdejson.Pair) bool { return slices.Contains(f.Keys, p.Key) })
		}
	}
	return nil
}

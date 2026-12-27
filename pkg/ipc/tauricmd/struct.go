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
	Integer     string
	Default     bool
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
		if v.Kind() == reflect.Pointer {
			return nil
		}
		return fmt.Errorf("missing field `%s`", f.Name)
	}
	// Rust's empty collections must remain [] and {} on the way back.
	switch v.Kind() {
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 0, 0))
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
	}
	return nil
}

// DecodeTuple reads the positional fields of a Rust tuple. Even an
// Option occupies one slot. Decode supplied values before checking for
// missing or excess elements, as in Serde's tuple visitor.
func DecodeTuple(data []byte, fields ...Field) error {
	value, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	seq, ok := value.([]any)
	if !ok {
		return port.InvalidType(value, fmt.Sprintf("a tuple of size %d", len(fields)))
	}
	for i, f := range fields {
		if i == len(seq) {
			return fmt.Errorf("invalid length %d, expected a tuple of size %d", i, len(fields))
		}
		dst := reflect.ValueOf(f.Dest)
		if dst.Kind() != reflect.Pointer || dst.IsNil() {
			return fmt.Errorf("tuple field %d needs a destination pointer", i)
		}
		if err := f.decode(seq[i]); err != nil {
			return err
		}
	}
	if len(seq) > len(fields) {
		return fmt.Errorf("invalid length %d, expected fewer elements in array", len(seq))
	}
	return nil
}

// DecodeStruct handles serde's field aliases and defaults, including
// positional input. A value explicitly set to null still goes through its
// type's decoder. Assignment to the live struct is left to the caller.
func DecodeStruct(data []byte, name string, denyUnknown bool, fields ...Field) error {
	value, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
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
		for i, f := range regular {
			if i < len(seq) {
				if err := f.decode(seq[i]); err != nil {
					return err
				}
			} else if !f.Default {
				noun := "elements"
				if len(regular) == 1 {
					noun = "element"
				}
				return fmt.Errorf("invalid length %d, expected struct %s with %d %s", i, name, len(regular), noun)
			} else if err := f.missing(); err != nil {
				return err
			}
		}
		if len(seq) > len(regular) {
			return fmt.Errorf("invalid length %d, expected fewer elements in array", len(seq))
		}
		return nil
	}
	obj, ok := value.(*serdejson.Object)
	if !ok {
		return port.InvalidType(value, "struct "+name)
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

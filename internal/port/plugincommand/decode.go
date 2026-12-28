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

// PathBuf decodes a Rust PathBuf argument with Serde's path-specific errors.
type PathBuf string

func (p *PathBuf) UnmarshalJSON(data []byte) error {
	return decodeString(data, (*string)(p), "path string")
}

// BorrowedStr follows Serde's &str diagnostics for plugin arguments.
type BorrowedStr string

func (s *BorrowedStr) UnmarshalJSON(data []byte) error {
	return decodeString(data, (*string)(s), "a borrowed string")
}

func decodeString(data []byte, dst *string, expected string) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	s, ok := v.(string)
	if !ok {
		return ipc.InvalidType(v, expected)
	}
	*dst = s
	return nil
}

// Field is a field of a struct, with the place it goes to.
type Field struct {
	name               string
	optional, required bool
	place              any
	aliases            []string
}

// Alias is a field with serde(alias).
func (f Field) Alias(names ...string) Field {
	f.aliases = names
	return f
}

// Required is a field that must be there.
func Required(name string, place any) Field { return Field{name: name, required: true, place: place} }

// Option is a field of the type Option.
func Option(name string, place any) Field { return Field{name: name, optional: true, place: place} }

// Default is a field with serde(default).
func Default(name string, place any) Field { return Field{name: name, place: place} }

// DecodeStruct does what #[derive(Deserialize)] generates for a struct. The value of a missing field stays as it is.
func DecodeStruct(data []byte, name string, fields ...Field) error {
	return decodeStruct(data, name, false, fields)
}

// DecodeStrictStruct is DecodeStruct with serde(deny_unknown_fields).
func DecodeStrictStruct(data []byte, name string, fields ...Field) error {
	return decodeStruct(data, name, true, fields)
}

func decodeStruct(data []byte, name string, strict bool, fields []Field) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	switch v := v.(type) {
	case *serdejson.Object:
		return decodeObject(v, strict, fields)
	case []any:
		// Serde visits the values in order, before checking for trailing
		// elements. Option still needs a slot. Only #[serde(default)] can
		// leave a trailing field out of the sequence.
		for i, f := range fields {
			if i >= len(v) {
				if !f.required && !f.optional {
					continue
				}
				noun := "elements"
				if len(fields) == 1 {
					noun = "element"
				}
				return fmt.Errorf("invalid length %d, expected struct %s with %d %s", len(v), name, len(fields), noun)
			}
			if err := ipc.DecodeValue(v[i], f.place); err != nil {
				return err
			}
		}
		if len(v) > len(fields) {
			return fmt.Errorf("invalid length %d, expected fewer elements in array", len(v))
		}
		return nil
	default:
		return ipc.InvalidType(v, "struct "+name)
	}
}

// decodeObject takes the fields in the order of their names, as a Value of serde_json has them. So of several mistakes it
// names the one of Rust.
func decodeObject(object *serdejson.Object, strict bool, fields []Field) error {
	seen := make([]bool, len(fields))
	pairs := slices.Clone(object.Pairs)
	slices.SortStableFunc(pairs, func(a, b serdejson.Pair) int { return strings.Compare(a.Key, b.Key) })
	for _, p := range pairs {
		i := slices.IndexFunc(fields, func(f Field) bool { return f.name == p.Key || slices.Contains(f.aliases, p.Key) })
		if i < 0 {
			if strict {
				return fmt.Errorf("unknown field `%s`, expected %s", p.Key, oneOf(keys(fields)))
			}
			continue
		}
		if seen[i] {
			return fmt.Errorf("duplicate field `%s`", fields[i].name)
		}
		seen[i] = true
		if err := ipc.DecodeValue(p.Val, fields[i].place); err != nil {
			return err
		}
	}
	for i, f := range fields {
		if f.required && !seen[i] {
			return fmt.Errorf("missing field `%s`", f.name)
		}
	}
	return nil
}

// keys are the names of the fields with their aliases. serde sorts those of one field.
func keys(fields []Field) []string {
	var all []string
	for _, f := range fields {
		names := append([]string{f.name}, f.aliases...)
		slices.Sort(names)
		all = append(all, names...)
	}
	return all
}

func oneOf(names []string) string {
	quoted := "`" + strings.Join(names, "`, `") + "`"
	switch len(names) {
	case 1:
		return quoted
	case 2:
		return "`" + names[0] + "` or `" + names[1] + "`"
	}
	return "one of " + quoted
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
	return fmt.Errorf("unknown variant `%s`, expected %s", name, oneOf(known))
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

// StringPair decodes a Rust (String, String) tuple. Serde reports different
// length errors for tuples and fixed arrays.
type StringPair [2]string

func (p *StringPair) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	list, ok := v.([]any)
	if !ok {
		return ipc.InvalidType(v, "a tuple of size 2")
	}
	for i := range p {
		if i == len(list) {
			return fmt.Errorf("invalid length %d, expected a tuple of size 2", i)
		}
		if err := ipc.DecodeValue(list[i], &p[i]); err != nil {
			return err
		}
	}
	if len(list) > 2 {
		return fmt.Errorf("invalid length %d, expected fewer elements in array", len(list))
	}
	return nil
}

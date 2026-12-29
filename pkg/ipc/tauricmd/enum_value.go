package tauricmd

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/choism4/gouri/internal/port/serdejson"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/pkg/ipc"
)

// Enum describes the tag layout of a Serde enum. Empty Tag selects the
// default external representation. Content selects an adjacent payload.
type Enum struct {
	Name              string
	Tag               string
	Content           string
	DenyUnknownFields bool
}

// EnumValue is the variant selected by Decode. Name is canonical even
// for aliases and #[serde(other)]. A missing payload differs from null.
type EnumValue struct {
	Name     string
	enum     Enum
	value    any
	supplied bool
	untagged bool
	trailing error
}

// Decode reads the discriminant before asking generated code to decode
// the payload. This keeps type checking and errors in Serde visitor order.
func (e Enum) Decode(data []byte, variants ...Variant) (EnumValue, error) {
	raw, err := serdejson.Parse(data)
	if err != nil {
		return EnumValue{}, err
	}
	return e.DecodeValue(Value{Value: raw}, variants...)
}

// DecodeValue selects a variant in a parsed command argument.
func (e Enum) DecodeValue(input Value, variants ...Variant) (EnumValue, error) {
	raw := input.Value
	var err error
	v := EnumValue{enum: e}
	switch {
	case e.Tag == "":
		err = v.external(raw, variants)
	case e.Content == "":
		err = v.internal(raw, variants)
	default:
		err = v.adjacent(raw, variants)
	}
	return v, err
}

// Untagged parses a payload once for all untagged alternatives. Each
// trial must supply fresh destinations. A fallback on a tagged enum sees
// the original input, including any tag and content keys.
func (e Enum) Untagged(data []byte) (EnumValue, error) {
	raw, err := serdejson.Parse(data)
	if err != nil {
		return EnumValue{}, err
	}
	return e.UntaggedValue(Value{Value: raw})
}

// UntaggedValue makes the same parsed input available to each variant.
func (e Enum) UntaggedValue(input Value) (EnumValue, error) {
	e.Tag, e.Content = "", ""
	buffered, err := serdejson.BufferContent(input.Value)
	return EnumValue{enum: e, value: buffered, supplied: true, untagged: true}, err
}

func (v *EnumValue) external(raw any, variants []Variant) error {
	var key string
	switch item := raw.(type) {
	case string:
		key = item
	case *serdejson.Object:
		if len(item.Pairs) != 1 {
			return fmt.Errorf("invalid value: map, expected map with a single key")
		}
		key, v.value, v.supplied = item.Pairs[0].Key, item.Pairs[0].Val, true
	default:
		return port.InvalidType(raw, "string or map")
	}
	var err error
	v.Name, err = selectVariant(key, variants)
	return err
}

func (v *EnumValue) internal(raw any, variants []Variant) error {
	e := v.enum
	var found bool
	var tag any
	switch item := raw.(type) {
	case *serdejson.Object:
		var rest serdejson.Object
		for _, p := range item.Pairs {
			if p.Key != e.Tag {
				value, err := serdejson.BufferContent(p.Val)
				if err != nil {
					return err
				}
				p.Val = value
				rest.Pairs = append(rest.Pairs, p)
				continue
			}
			if found {
				return fmt.Errorf("duplicate field `%s`", e.Tag)
			}
			tag, found = p.Val, true
		}
		v.value = &rest
	case []any:
		if len(item) > 0 {
			value, err := serdejson.BufferContent(item[1:])
			if err != nil {
				return err
			}
			tag, found, v.value = item[0], true, value
		}
	default:
		return port.InvalidType(raw, "internally tagged enum "+e.Name)
	}
	if !found {
		return fmt.Errorf("missing field `%s`", e.Tag)
	}
	key, ok := tag.(string)
	if !ok {
		return port.InvalidType(tag, "variant identifier")
	}
	var err error
	v.Name, err = selectVariant(key, variants)
	v.supplied = true
	return err
}

func (v *EnumValue) adjacent(raw any, variants []Variant) error {
	e := v.enum
	expected := "adjacently tagged enum " + e.Name
	readTag := func(tag any) error {
		var disc EnumValue
		if err := disc.external(tag, variants); err != nil {
			return err
		}
		if err := disc.Unit(""); err != nil {
			return err
		}
		v.Name = disc.Name
		return nil
	}
	switch item := raw.(type) {
	case *serdejson.Object:
		var found bool
		for _, p := range item.Pairs {
			var err error
			switch p.Key {
			case e.Tag:
				if found {
					err = fmt.Errorf("duplicate field `%s`", e.Tag)
				} else {
					if err = readTag(p.Val); err != nil {
						return err
					}
					found = true
				}
			case e.Content:
				if v.supplied {
					err = fmt.Errorf("duplicate field `%s`", e.Content)
				} else {
					v.value, v.supplied = p.Val, true
					// With the tag first Serde knows which concrete type to
					// request. Content preceding its tag is buffered instead.
					if !found {
						v.value, err = serdejson.BufferContent(p.Val)
					}
				}
			default:
				if e.DenyUnknownFields {
					err = fmt.Errorf("invalid value: string %q, expected %q or %q", p.Key, e.Tag, e.Content)
				}
			}
			if err != nil {
				if !found || !v.supplied {
					return err
				}
				v.trailing = err
				break
			}
		}
		if !found {
			return fmt.Errorf("missing field `%s`", e.Tag)
		}
	case []any:
		if len(item) > 0 {
			if err := readTag(item[0]); err != nil {
				return err
			}
		}
		if len(item) < 2 {
			return fmt.Errorf("invalid length %d, expected %s", len(item), expected)
		}
		v.value, v.supplied = item[1], true
		if len(item) > 2 {
			v.trailing = fmt.Errorf("invalid length %d, expected fewer elements in array", len(item))
		}
	default:
		return port.InvalidType(raw, expected)
	}
	return nil
}

func (v EnumValue) expected(kind, rustName string) string {
	return kind + " variant " + v.enum.Name + "::" + rustName
}

func (v EnumValue) missing(kind string) error {
	if v.enum.Content != "" {
		return fmt.Errorf("missing field `%s`", v.enum.Content)
	}
	return fmt.Errorf("invalid type: unit variant, expected %s variant", kind)
}

func (v EnumValue) finish(err error) error {
	if err != nil {
		return err
	}
	return v.trailing
}

// Unit accepts a variant with no fields.
func (v EnumValue) Unit(rustName string) error {
	if v.enum.Tag != "" && v.enum.Content == "" {
		if seq, ok := v.value.([]any); ok && len(seq) > 0 {
			return excessSequence(len(seq), 0)
		}
	} else if v.value != nil {
		expected := "unit"
		if v.enum.Content != "" {
			expected = v.expected("unit", rustName)
		}
		return port.InvalidType(v.value, expected)
	}
	return v.trailing
}

// Newtype reads the value of a one-field variant without a sequence wrapper.
func (v EnumValue) Newtype(field Field) error {
	dst := reflect.ValueOf(field.Dest)
	if dst.Kind() != reflect.Pointer || dst.IsNil() {
		return fmt.Errorf("newtype variant needs a destination pointer")
	}
	if !v.supplied {
		if v.enum.Content != "" && dst.Elem().Kind() == reflect.Pointer {
			return v.trailing
		}
		return v.missing("newtype")
	}
	return v.finish(field.decode(v.value))
}

// Tuple decodes positional fields in order. The external enum visitor
// feeds an empty sequence to the tuple visitor as a unit.
func (v EnumValue) Tuple(rustName string, fields ...Field) error {
	if !v.supplied {
		return v.missing("tuple")
	}
	expected := v.expected("tuple", rustName)
	seq, ok := v.value.([]any)
	if !ok {
		if v.enum.Tag == "" {
			expected = "tuple variant"
		}
		return port.InvalidType(v.value, expected)
	}
	if len(seq) == 0 && v.enum.Tag == "" && !v.untagged {
		return port.InvalidType(nil, expected)
	}
	return v.finish(decodeElements(seq, expected, fields))
}

// Struct decodes the fields of a named-field variant. Only an internal
// tag allows the remaining elements of a sequence as the struct.
func (v EnumValue) Struct(rustName string, fields ...Field) error {
	if !v.supplied {
		return v.missing("struct")
	}
	expected := v.expected("struct", rustName)
	if v.enum.Tag == "" || v.enum.Content != "" {
		if _, ok := v.value.(*serdejson.Object); !ok {
			if v.enum.Tag == "" {
				expected = "struct variant"
			}
			return port.InvalidType(v.value, expected)
		}
	}
	return v.finish(decodeStruct(v.value, expected, v.enum.DenyUnknownFields, fields, true))
}

func excessSequence(n, used int) error {
	noun := "elements"
	if used == 1 {
		noun = "element"
	}
	return fmt.Errorf("invalid length %d, expected %d %s in sequence", n, used, noun)
}

// Marshal writes a canonical variant name. Omit the payload for a unit
// variant, and pass an explicit nil for a newtype wrapping a null value.
func (e Enum) Marshal(name string, payload ...any) ([]byte, error) {
	if len(payload) > 1 {
		return nil, fmt.Errorf("variant %s::%s has more than one payload", e.Name, name)
	}
	if e.Tag == "" {
		if len(payload) == 0 {
			return json.Marshal(name)
		}
		return ipc.MarshalTauriJSON(map[string]any{name: payload[0]})
	}
	// Serde emits the tag first, even when the content name sorts first.
	var object ipc.TauriObject
	object.Field(e.Tag, name)
	if len(payload) == 0 {
		return object.MarshalJSON()
	}
	if e.Content != "" {
		object.Field(e.Content, payload[0])
		return object.MarshalJSON()
	}
	raw, err := ipc.MarshalTauriJSON(payload[0])
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, fmt.Errorf("internally tagged variant %s::%s needs an object", e.Name, name)
	}
	if _, ok := fields[e.Tag]; ok {
		return nil, fmt.Errorf("duplicate tag `%s`", e.Tag)
	}
	object.Flatten(json.RawMessage(raw))
	return object.MarshalJSON()
}

package tauricmd

import (
	"fmt"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Variant describes a unit variant of a serde enum. Name is its serialized
// name. Aliases are accepted on input only.
type Variant struct {
	Name    string
	Aliases []string
	Other   bool
}

// UnitVariant decodes serde_json's externally tagged unit variants. The
// string and the equivalent one-key map both serialize as the same string.
func UnitVariant(data []byte, variants ...Variant) (string, error) {
	value, err := serdejson.Parse(data)
	if err != nil {
		return "", err
	}
	var key string
	var payload any
	switch v := value.(type) {
	case string:
		key = v
	case *serdejson.Object:
		if len(v.Pairs) != 1 {
			return "", fmt.Errorf("invalid value: map, expected map with a single key")
		}
		key, payload = v.Pairs[0].Key, v.Pairs[0].Val
	default:
		return "", port.InvalidType(value, "string or map")
	}
	var other *Variant
	for i, v := range variants {
		if v.Name == key || slices.Contains(v.Aliases, key) {
			other = &variants[i]
			break
		}
		if v.Other {
			other = &variants[i]
		}
	}
	if other == nil {
		// serde_derive lists variants in declaration order. Each variant's
		// accepted spellings form a sorted set, including the canonical one.
		var expected []string
		for _, v := range variants {
			names := append([]string{v.Name}, v.Aliases...)
			slices.Sort(names)
			for _, name := range slices.Compact(names) {
				expected = append(expected, "`"+name+"`")
			}
		}
		var desc string
		switch len(expected) {
		case 0:
			desc = "there are no variants"
		case 1:
			desc = "expected " + expected[0]
		case 2:
			desc = "expected " + expected[0] + " or " + expected[1]
		default:
			desc = "expected one of " + strings.Join(expected, ", ")
		}
		return "", fmt.Errorf("unknown variant `%s`, %s", key, desc)
	}
	if payload != nil {
		return "", port.InvalidType(payload, "unit")
	}
	return other.Name, nil
}

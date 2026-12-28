package tauricmd

import (
	"fmt"
	"slices"
	"strings"
)

// Variant describes a variant of a Serde enum. Name is its serialized
// name. Aliases are accepted on input only.
type Variant struct {
	Name    string
	Aliases []string
	Other   bool
}

// UnitVariant decodes serde_json's externally tagged unit variants. The
// string and the equivalent one-key map both serialize as the same string.
func UnitVariant(data []byte, variants ...Variant) (string, error) {
	return unitName((Enum{}).Decode(data, variants...))
}

// UnitVariantValue is UnitVariant for a parsed command argument.
func UnitVariantValue(input Value, variants ...Variant) (string, error) {
	return unitName((Enum{}).DecodeValue(input, variants...))
}
func unitName(v EnumValue, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if err := v.Unit(""); err != nil {
		return "", err
	}
	return v.Name, nil
}

func selectVariant(key string, variants []Variant) (string, error) {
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
	return other.Name, nil
}

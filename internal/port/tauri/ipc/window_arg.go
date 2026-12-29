// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
)

// UnknownName returns Serde's diagnostic for an unknown field or variant.
func UnknownName(kind, name string, known []string) error {
	list := "`" + strings.Join(known, "`, `") + "`"
	switch len(known) {
	case 1:
		return fmt.Errorf("unknown %s `%s`, expected %s", kind, name, list)
	case 2:
		return fmt.Errorf("unknown %s `%s`, expected `%s` or `%s`", kind, name, known[0], known[1])
	}
	return fmt.Errorf("unknown %s `%s`, expected one of %s", kind, name, list)
}

// UnitVariant accepts either a variant name or a one-entry map with a unit payload.
func UnitVariant(v any, names []string) (string, error) {
	name, ok := v.(string)
	var content any
	if !ok {
		obj, ok := v.(*serdejson.Object)
		if !ok {
			return "", InvalidType(v, "string or map")
		}
		if len(obj.Pairs) != 1 {
			return "", errors.New("invalid value: map, expected map with a single key")
		}
		name, content = obj.Pairs[0].Key, obj.Pairs[0].Val
	}
	if !slices.Contains(names, name) {
		return "", UnknownName("variant", name, names)
	}
	if content != nil {
		return "", InvalidType(content, "unit")
	}
	return name, nil
}

// AttentionType is internally tagged and accepts an object or sequence.
func AttentionType(v any) (string, error) {
	const expected = "internally tagged enum UserAttentionType"
	if n, ok := v.(serdejson.Number); ok {
		value, err := n.VisitAny(expected)
		if err != nil {
			return "", err
		}
		v = value
	}
	var tag any
	var rest int
	switch x := v.(type) {
	case *serdejson.Object:
		value, fields, ok, err := serdejson.TakeTag(x, "type")
		if err != nil {
			return "", err
		}
		if _, err := serdejson.BufferContent(fields); err != nil {
			return "", err
		}
		if !ok {
			return "", errors.New("missing field `type`")
		}
		tag = value
	case []any:
		if len(x) == 0 {
			return "", errors.New("missing field `type`")
		}
		if _, err := serdejson.BufferContent(x[1:]); err != nil {
			return "", err
		}
		tag, rest = x[0], len(x)-1
	default:
		return "", InvalidType(v, expected)
	}
	name, ok := tag.(string)
	if !ok {
		return "", InvalidType(tag, "variant identifier")
	}
	if name != "Critical" && name != "Informational" {
		return "", UnknownName("variant", name, []string{"Critical", "Informational"})
	}
	if rest > 0 {
		return "", fmt.Errorf("invalid length %d, expected 0 elements in sequence", rest)
	}
	return name, nil
}

// WindowEffects lists the variants in diagnostic order for tauri-utils.
func WindowEffects(liquidGlass bool) []string {
	names := []string{"appearanceBased", "light", "dark", "mediumLight", "ultraDark", "titlebar", "selection", "menu", "popover",
		"sidebar", "headerView", "sheet", "windowBackground", "hudWindow", "fullScreenUI", "tooltip",
		"contentBackground", "underWindowBackground", "underPageBackground"}
	if liquidGlass {
		names = append(names, "liquidGlassRegular", "liquidGlassClear")
	}
	names = append(names, "mica", "micaDark", "micaLight", "tabbed", "tabbedDark", "tabbedLight", "blur", "acrylic")

	return names
}

func ProgressBarStatuses() []string {
	return []string{"none", "normal", "indeterminate", "paused", "error"}
}

func EffectStates() []string { return []string{"followsWindowActiveState", "active", "inactive"} }

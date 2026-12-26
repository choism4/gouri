// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-dialog 2.8.4, src/models.rs.

package tauriplugindialog

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// MessageDialogKind is models::MessageDialogKind, and From<MessageDialogKind> for rfd::MessageLevel.
type MessageDialogKind rfd.MessageLevel

// UnmarshalJSON is Deserialize::deserialize: a kind that nobody knows is information.
func (k *MessageDialogKind) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	var s string
	if err := ipc.DecodeValue(v, &s); err != nil {
		return err
	}
	switch strings.ToLower(strings.ReplaceAll(s, "\u0130", "i\u0307")) { // as Rust does it
	case "warning":
		*k = MessageDialogKind(rfd.Warning)
	case "error":
		*k = MessageDialogKind(rfd.Error)
	default:
		*k = MessageDialogKind(rfd.Info)
	}
	return nil
}

// MessageDialogButtons is models::MessageDialogButtons, which has the variants of rfd::MessageButtons.
type MessageDialogButtons rfd.MessageButtons

var buttonVariants = []struct {
	name   string
	kind   rfd.ButtonsKind
	labels int
}{
	{"Ok", rfd.Ok, 0},
	{"OkCancel", rfd.OkCancel, 0},
	{"YesNo", rfd.YesNo, 0},
	{"YesNoCancel", rfd.YesNoCancel, 0},
	{"OkCustom", rfd.OkCustom, 1},
	{"OkCancelCustom", rfd.OkCancelCustom, 2},
	{"YesNoCancelCustom", rfd.YesNoCancelCustom, 3},
}

// variant reads the variant of an enum as serde_json does from a Value: a string, or a map with one key. The
// content is nil for a string.
func variant(data []byte) (name string, content any, unit bool, err error) {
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

func unknownVariant(name string, known []string) error {
	quoted := make([]string, len(known))
	for i, k := range known {
		quoted[i] = "`" + k + "`"
	}
	expected := "one of " + strings.Join(quoted, ", ")
	if len(known) == 2 {
		expected = quoted[0] + " or " + quoted[1]
	}
	return fmt.Errorf("unknown variant `%s`, expected %s", name, expected)
}

// decodeUnit reads an enum that has only unit variants.
func decodeUnit(data []byte, dst *string, known ...string) error {
	name, content, _, err := variant(data)
	if err != nil {
		return err
	}
	if !slices.Contains(known, name) {
		return unknownVariant(name, known)
	}
	if content != nil {
		return ipc.InvalidType(content, "unit")
	}
	*dst = name
	return nil
}

// UnmarshalJSON is what serde derives, with the errors of serde_json for a Value.
func (b *MessageDialogButtons) UnmarshalJSON(data []byte) error {
	name, content, unit, err := variant(data)
	if err != nil {
		return err
	}
	names := make([]string, len(buttonVariants))
	for i, variant := range buttonVariants {
		names[i] = variant.name
		if variant.name != name {
			continue
		}
		b.Kind = variant.kind
		switch {
		case variant.labels == 0 && content != nil:
			return ipc.InvalidType(content, "unit")
		case variant.labels == 0:
			return nil
		case variant.labels == 1 && unit:
			return errors.New("invalid type: unit variant, expected newtype variant")
		case variant.labels == 1:
			return ipc.DecodeValue(content, &b.Labels[0])
		case unit:
			return errors.New("invalid type: unit variant, expected tuple variant")
		}
		labels, ok := content.([]any)
		if !ok {
			return ipc.InvalidType(content, "tuple variant")
		}
		if len(labels) == 0 {
			return errors.New("invalid type: unit value, expected tuple variant MessageDialogButtons::" + name)
		}
		for n := range variant.labels {
			if n >= len(labels) {
				return fmt.Errorf("invalid length %d, expected tuple variant MessageDialogButtons::%s with %d elements", n, name, variant.labels)
			}
			if err := ipc.DecodeValue(labels[n], &b.Labels[n]); err != nil {
				return err
			}
		}
		if len(labels) > variant.labels {
			return fmt.Errorf("invalid length %d, expected fewer elements in array", len(labels))
		}
		return nil
	}
	return unknownVariant(name, names)
}

// messageDialogResult is From<rfd::MessageDialogResult> and Serialize for models::MessageDialogResult.
func messageDialogResult(result rfd.MessageDialogResult) string {
	if result.Kind == rfd.ResultCustom {
		return result.Label
	}
	return result.String()
}

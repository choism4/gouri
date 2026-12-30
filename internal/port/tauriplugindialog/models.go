// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-dialog 2.8.4, src/models.rs.

package tauriplugindialog

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/port/plugincommand"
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

// UnmarshalJSON is what serde derives, with the errors of serde_json for a Value.
func (b *MessageDialogButtons) UnmarshalJSON(data []byte) error {
	name, content, unit, err := plugincommand.Variant(data)
	if err != nil {
		return err
	}
	names := make([]string, len(buttonVariants))
	for i, variant := range buttonVariants {
		names[i] = variant.name
		if variant.name != name {
			continue
		}
		*b = MessageDialogButtons{Kind: variant.kind}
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
			return errors.New("invalid type: null, expected tuple variant MessageDialogButtons::" + name)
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
	return plugincommand.UnknownVariant(name, names)
}

// messageDialogResult is From<rfd::MessageDialogResult> and Serialize for models::MessageDialogResult.
func messageDialogResult(result rfd.MessageDialogResult) string {
	if result.Kind == rfd.ResultCustom {
		return result.Label
	}
	return result.String()
}

// MarshalJSON writes the same lower-case levels accepted by the guest API.
func (k MessageDialogKind) MarshalJSON() ([]byte, error) {
	switch rfd.MessageLevel(k) {
	case rfd.Info:
		return []byte(`"info"`), nil
	case rfd.Warning:
		return []byte(`"warning"`), nil
	case rfd.Error:
		return []byte(`"error"`), nil
	default:
		return nil, fmt.Errorf("invalid dialog kind %d", k)
	}
}

// MessageDialogButtons is externally tagged. A newtype variant carries a
// single string while tuple variants carry precisely two or three labels.
func (b MessageDialogButtons) MarshalJSON() ([]byte, error) {
	for _, v := range buttonVariants {
		if b.Kind != v.kind {
			continue
		}
		switch v.labels {
		case 0:
			return json.Marshal(v.name)
		case 1:
			return json.Marshal(map[string]string{v.name: b.Labels[0]})
		default:
			return json.Marshal(map[string][]string{v.name: b.Labels[:v.labels]})
		}
	}
	return nil, fmt.Errorf("invalid dialog buttons %d", b.Kind)
}

// Serde tries the unit variants before the untagged custom label. An
// object tagged Custom is not a string and must fail the last attempt.
func (r *MessageDialogResult) UnmarshalJSON(data []byte) error {
	name, content, unit, err := plugincommand.Variant(data)
	var result MessageDialogResult
	if err == nil && content == nil {
		switch name {
		case "Yes":
			result.Kind = rfd.ResultYes
		case "No":
			result.Kind = rfd.ResultNo
		case "Ok":
			result.Kind = rfd.ResultOk
		case "Cancel":
			result.Kind = rfd.ResultCancel
		default:
			if !unit {
				return errDialogResult
			}
			result.Kind, result.Label = rfd.ResultCustom, name
		}
		*r = result
		return nil
	}
	return errDialogResult
}

var errDialogResult = errors.New("data did not match any variant of untagged enum MessageDialogResult")

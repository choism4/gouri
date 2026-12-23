// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/tray_icon_id.rs.

package trayicon

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
)

// TrayIconId is a unique identifier associated with a tray icon.
// Mirrors pub struct TrayIconId(pub String), serializing as a bare JSON string.
type TrayIconId struct {
	Value string
}

// NewTrayIconId creates a new tray icon id.
func NewTrayIconId(id string) TrayIconId {
	return TrayIconId{Value: id}
}

// DefaultTrayIconId returns TrayIconId::default() (empty string).
func DefaultTrayIconId() TrayIconId { return TrayIconId{} }

// newUniqueTrayIconId generates "<pid>-<counter>" matching TrayIconId::new_unique.
func newUniqueTrayIconId() TrayIconId {
	return TrayIconId{Value: fmt.Sprintf("%d-%d", os.Getpid(), defaultCounter.Next())}
}

// String returns the raw identifier string (AsRef<str>).
func (id TrayIconId) String() string { return id.Value }

// Equal reports whether id and other have the same string value.
func (id TrayIconId) Equal(other TrayIconId) bool { return id.Value == other.Value }

// EqualString reports whether id equals s.
func (id TrayIconId) EqualString(s string) bool { return id.Value == s }

// Compare orders two TrayIconIds lexicographically.
func (id TrayIconId) Compare(other TrayIconId) int { return cmp.Compare(id.Value, other.Value) }

// MarshalJSON encodes TrayIconId as a bare JSON string, matching serde's newtype struct encoding.
func (id TrayIconId) MarshalJSON() ([]byte, error) {
	return json.Marshal(id.Value)
}

// UnmarshalJSON decodes a bare JSON string into TrayIconId.
func (id *TrayIconId) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	id.Value = s
	return nil
}

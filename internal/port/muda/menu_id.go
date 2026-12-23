// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/menu_id.rs.

package muda

import "cmp"

// MenuId is a unique identifier associated with a menu or a menu item.
type MenuId struct {
	Value string
}

// NewMenuId creates a new menu id.
func NewMenuId(id string) MenuId {
	return MenuId{Value: id}
}

// DefaultMenuId returns MenuId::default() (empty string).
func DefaultMenuId() MenuId { return MenuId{} }

// String returns the raw identifier string.
func (id MenuId) String() string { return id.Value }

// Equal reports whether id and other have the same string value.
func (id MenuId) Equal(other MenuId) bool { return id.Value == other.Value }

// Compare orders two MenuIds lexicographically.
func (id MenuId) Compare(other MenuId) int { return cmp.Compare(id.Value, other.Value) }

// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/bicycle/json_map.rs.

package bicycle

import "github.com/choism4/gouri/internal/port/handlebars"

// JsonMap mirrors cargo_mobile2::bicycle::JsonMap, preserving insertion order.
type JsonMap struct {
	inner *handlebars.ObjectValue
}

// NewJsonMap returns an empty JsonMap.
func NewJsonMap() *JsonMap {
	return &JsonMap{inner: handlebars.NewObjectValue()}
}

// Insert sets name to the JSON representation of value.
func (m *JsonMap) Insert(name string, value any) {
	m.inner.Set(name, handlebars.ToJSON(value))
}

// Clone returns a shallow copy of m's entry list.
func (m *JsonMap) Clone() *JsonMap {
	cp := NewJsonMap()
	if m != nil && m.inner != nil {
		cp.inner.Entries = append(cp.inner.Entries, m.inner.Entries...)
	}
	return cp
}

// Inner exposes the underlying ordered handlebars.ObjectValue.
func (m *JsonMap) Inner() *handlebars.ObjectValue {
	if m == nil {
		return handlebars.NewObjectValue()
	}
	return m.inner
}

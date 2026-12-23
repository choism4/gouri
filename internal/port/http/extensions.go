// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/extensions.rs.

package http

import "reflect"

// Extensions models http::Extensions (a type-keyed map attached to Request/Response parts).
type Extensions struct {
	items map[reflect.Type]any
}

// NewExtensions creates an empty Extensions map.
func NewExtensions() *Extensions {
	return &Extensions{items: make(map[reflect.Type]any)}
}

// Insert stores val under its dynamic type and returns any previous value.
func (e *Extensions) Insert(val any) (any, bool) {
	if e.items == nil {
		e.items = make(map[reflect.Type]any)
	}
	t := reflect.TypeOf(val)
	prev, ok := e.items[t]
	e.items[t] = val
	return prev, ok
}

// GetExtension retrieves the value stored under the type T.
func GetExtension[T any](e *Extensions) (T, bool) {
	var zero T
	if e == nil || e.items == nil {
		return zero, false
	}
	t := reflect.TypeOf((*T)(nil)).Elem()
	v, ok := e.items[t]
	if !ok {
		return zero, false
	}
	out, ok := v.(T)
	return out, ok
}

// Clone returns a shallow copy of the type map (nil stays nil).
func (e *Extensions) Clone() *Extensions {
	if e == nil {
		return nil
	}
	cp := &Extensions{items: make(map[reflect.Type]any, len(e.items))}
	for k, v := range e.items {
		cp.items[k] = v
	}
	return cp
}

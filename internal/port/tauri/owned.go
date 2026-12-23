// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in tauri: a value that moves, as self does in the builders of upstream.

package tauri

import "sync/atomic"

// owned is a handle to a value that every call moves on. Copies of a handle share it, so the first
// one that takes the value leaves all of them empty. The call then returns a handle from newOwned, which
// no older copy can reach: not with a setter, and not with Close.
type owned[T any] struct{ p *atomic.Pointer[T] }

// newOwned puts v behind a handle of its own.
func newOwned[T any](v *T) owned[T] {
	o := owned[T]{new(atomic.Pointer[T])}
	o.p.Store(v)
	return o
}

// take moves the value out. It is nil if a copy of the handle was used before.
func (o owned[T]) take() *T {
	if o.p == nil {
		return nil
	}
	return o.p.Swap(nil)
}

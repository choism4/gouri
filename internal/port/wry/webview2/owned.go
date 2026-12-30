// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not a translation: what the ownership rules of Rust do for the interface pointers of
// the windows crate.

package webview2

import "unsafe"

// Owned is one reference to a COM object. Copies of the value are the same
// reference: whichever is released first gives it back, the others do nothing. The
// zero value is empty.
type Owned[T COMObject] struct {
	ref *ownedRef[T]
}

type ownedRef[T COMObject] struct {
	object   T
	released bool
}

// Own takes over a reference the caller has.
func Own[T COMObject](object T) Owned[T] {
	return Owned[T]{&ownedRef[T]{object: object}}
}

// Retain adds a reference to a borrowed object.
func Retain[T COMObject](object T) Owned[T] {
	object.AddRef()
	return Own(object)
}

// IsEmpty reports whether there is no reference, or not anymore.
func (o Owned[T]) IsEmpty() bool { return o.ref == nil || o.ref.released }

// Get returns the object, borrowed. It must not be called on an empty Owned.
func (o Owned[T]) Get() T {
	if o.IsEmpty() {
		panic("webview2: use of a released COM reference")
	}
	return o.ref.object
}

// BorrowedPointer returns the COM interface pointer while this reference
// is live. It does not retain the object. Empty references and objects
// without a native COM representation return zero.
func (o Owned[T]) BorrowedPointer() uintptr {
	if o.IsEmpty() {
		return 0
	}
	if p, ok := any(o.Get()).(interface{ Pointer() unsafe.Pointer }); ok {
		return uintptr(p.Pointer())
	}
	return 0
}

// Clone returns a new reference, or an empty one if o is empty.
func (o Owned[T]) Clone() Owned[T] {
	if o.IsEmpty() {
		return Owned[T]{}
	}
	return Retain(o.ref.object)
}

// Release gives the reference back, once.
func (o Owned[T]) Release() {
	if o.IsEmpty() {
		return
	}
	o.ref.released = true
	o.ref.object.Release()
}

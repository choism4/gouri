// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in muda: what Rc, Arc and Weak of the Rust standard library do for upstream.

package muda

import "sync/atomic"

// shared is the allocation behind an Rc or Arc: a value, the number of its owners, and what
// happens to the value when the last owner goes.
type shared[T any] struct {
	owners atomic.Int64
	value  T
	drop   func(*T)
}

// retain adds an owner. It never brings back a value that has none left.
func (s *shared[T]) retain() bool {
	for {
		n := s.owners.Load()
		if n <= 0 {
			return false
		}
		if s.owners.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

// release removes an owner. The last one drops the value: through via if that is set, otherwise
// before release returns.
func (s *shared[T]) release(via func(func())) {
	if s.owners.Add(-1) != 0 || s.drop == nil {
		return
	}
	if via != nil {
		via(func() { s.drop(&s.value) })
		return
	}
	s.drop(&s.value)
}

// owner is one owner of a shared value, and the one release flag of a handle. Every handle type of
// this package is a struct around a *owner, so a plain Go copy of a handle is the same owner:
// closing either copy releases one reference, once. Only clone makes another owner.
type owner[T any] struct {
	shared   *shared[T]
	released atomic.Bool
	// via runs the drop on the owner thread. It is set for owners that other goroutines may close.
	via func(func())
}

func newOwner[T any](value T, drop func(*T)) *owner[T] {
	s := &shared[T]{value: value, drop: drop}
	s.owners.Store(1)
	return &owner[T]{shared: s}
}

// clone returns another owner, or nil if this one is closed.
func (o *owner[T]) clone() *owner[T] {
	if o == nil {
		return nil
	}
	return o.cloneVia(o.via)
}

// cloneVia is clone for an owner whose drop has to run through via.
func (o *owner[T]) cloneVia(via func(func())) *owner[T] {
	if o == nil || o.released.Load() || !o.shared.retain() {
		return nil
	}
	return &owner[T]{shared: o.shared, via: via}
}

// with calls fn with the value and keeps it alive until fn returns, as the borrow behind &self does.
// fn may close the handle; the drop then waits for the end of with. A closed owner gives false.
func (o *owner[T]) with(fn func(*T)) bool {
	if o == nil || o.released.Load() || !o.shared.retain() {
		return false
	}
	defer o.shared.release(o.via)
	fn(&o.shared.value)
	return true
}

// close gives up the reference. Only the first call on an owner does anything.
func (o *owner[T]) close() {
	if o == nil || o.released.Swap(true) {
		return
	}
	o.shared.release(o.via)
}

func (o *owner[T]) closed() bool { return o == nil || o.released.Load() }

// sameValue is Rc::ptr_eq.
func (o *owner[T]) sameValue(other *owner[T]) bool {
	return o != nil && other != nil && o.shared == other.shared
}

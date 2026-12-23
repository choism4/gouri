// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/state_cell.rs, with the snapshot feature, where the state is an
// Arc<Mutex<T>>.
//
// Every mutable borrow sends a MenuChangeEvent. Without the feature upstream has no such event and
// no way to receive one, so an application that does not ask for them cannot tell the difference.

package muda

import "sync"

type stateValue[T any] struct {
	mu    sync.Mutex
	value T
}

// StateCell is an owner of shared state. Close it when done; the state is dropped with its last
// owner. The value must not be used after Close: Read and Mut then do nothing.
type StateCell[T any] struct {
	ref *owner[stateValue[T]]
}

// WeakStateCell refers to a state without keeping it or what it holds alive. It needs no Close.
type WeakStateCell[T any] struct {
	state *shared[stateValue[T]]
}

// NewStateCell returns the only owner of a new state.
func NewStateCell[T any](state T) StateCell[T] {
	return newStateCell(state, nil)
}

// newStateCell is NewStateCell for a state that owns something, which drop closes. The last owner also
// empties the state, because a weak reference still points to it.
func newStateCell[T any](state T, drop func(*T)) StateCell[T] {
	return StateCell[T]{ref: newOwner(stateValue[T]{value: state}, func(s *stateValue[T]) {
		// No lock: nothing reads a state without owners.
		last := s.value
		s.value = *new(T)
		if drop != nil {
			drop(&last)
		}
	})}
}

// Clone returns another owner of the same state.
func (c StateCell[T]) Clone() StateCell[T] { return StateCell[T]{ref: c.ref.clone()} }

// cloneVia is Clone for an owner that other goroutines may close: if it is the last one, the state is
// dropped through dispatch.
func (c StateCell[T]) cloneVia(dispatch func(func())) StateCell[T] {
	return StateCell[T]{ref: c.ref.cloneVia(dispatch)}
}

// Close gives up this owner.
func (c StateCell[T]) Close() { c.ref.close() }

// Read is borrow. fn must not use the same state again: the lock is not reentrant.
func (c StateCell[T]) Read(fn func(*T)) {
	c.ref.with(func(s *stateValue[T]) {
		s.mu.Lock()
		defer s.mu.Unlock()
		fn(&s.value)
	})
}

// Mut is borrow_mut. As upstream, it sends a change event even if fn changes nothing. The same
// restriction as for Read holds.
func (c StateCell[T]) Mut(fn func(*T)) {
	c.ref.with(func(s *stateValue[T]) {
		s.mu.Lock()
		defer s.mu.Unlock()
		defer sendMenuChangeEvent()
		fn(&s.value)
	})
}

// Downgrade returns a reference that does not own the state.
func (c StateCell[T]) Downgrade() WeakStateCell[T] {
	if c.ref == nil {
		return WeakStateCell[T]{}
	}
	return WeakStateCell[T]{state: c.ref.shared}
}

// PtrEq reports whether both refer to the same state.
func (c StateCell[T]) PtrEq(other StateCell[T]) bool { return c.ref.sameValue(other.ref) }

// Upgrade returns a new owner, to be closed, or false if the state has none left.
func (w WeakStateCell[T]) Upgrade() (StateCell[T], bool) {
	if w.state == nil || !w.state.retain() {
		return StateCell[T]{}, false
	}
	return StateCell[T]{ref: &owner[stateValue[T]]{shared: w.state}}, true
}

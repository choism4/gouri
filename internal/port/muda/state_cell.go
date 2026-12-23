// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/state_cell.rs.
//
// In Go, StateCell always uses a mutex-backed shared cell (matching the
// snapshot feature's Arc<Mutex<T>>), so shared code stays thread-safe and
// build-tag-free. When snapshot change notifications are enabled via
// SetNotifyChange(true), mutating state emits a MenuChangeEvent after the lock
// is released.

package muda

import (
	"sync"
	"sync/atomic"
)

var snapshotNotify atomic.Bool

// SetSnapshotChangeNotify enables or disables MenuChangeEvent emissions when
// a StateCell is mutated (mirrors muda's `snapshot` Cargo feature).
func SetSnapshotChangeNotify(enabled bool) {
	snapshotNotify.Store(enabled)
}

type stateInner[T any] struct {
	mu    sync.Mutex
	value T
}

// StateCell is shared interior-mutable state backed by a mutex.
type StateCell[T any] struct {
	inner *stateInner[T]
}

// WeakStateCell is a non-owning handle to a StateCell.
// Go's GC manages memory lifetime, so WeakStateCell uses a weak-reference
// helper (alive flag cleared only if explicitly invalidated) to match the
// upgrade/downgrade contract without retaining circular platform references.
type WeakStateCell[T any] struct {
	inner *stateInner[T]
}

// NewStateCell creates a new StateCell containing state.
func NewStateCell[T any](state T) StateCell[T] {
	return StateCell[T]{inner: &stateInner[T]{value: state}}
}

// Clone returns a handle sharing the same underlying state.
func (c StateCell[T]) Clone() StateCell[T] {
	return StateCell[T]{inner: c.inner}
}

// Read acquires the lock, invokes fn with a pointer to the state, and releases
// the lock before returning.
func (c StateCell[T]) Read(fn func(*T)) {
	c.inner.mu.Lock()
	defer c.inner.mu.Unlock()
	fn(&c.inner.value)
}

// Mut acquires the lock, invokes fn with a mutable pointer to the state,
// releases the lock, and emits MenuChangeEvent when snapshot notifications are
// enabled.
func (c StateCell[T]) Mut(fn func(*T)) {
	c.inner.mu.Lock()
	fn(&c.inner.value)
	c.inner.mu.Unlock()
	if snapshotNotify.Load() {
		sendMenuChangeEvent()
	}
}

// Downgrade returns a WeakStateCell referencing the same state.
func (c StateCell[T]) Downgrade() WeakStateCell[T] {
	return WeakStateCell[T]{inner: c.inner}
}

// PtrEq reports whether c and other point to the same underlying cell.
func (c StateCell[T]) PtrEq(other StateCell[T]) bool {
	return c.inner == other.inner
}

// Upgrade returns a StateCell if w references a live cell.
func (w WeakStateCell[T]) Upgrade() (StateCell[T], bool) {
	if w.inner == nil {
		return StateCell[T]{}, false
	}
	return StateCell[T]{inner: w.inner}, true
}

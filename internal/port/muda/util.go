// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/util.rs.
// Also provides sharedRef, an atomic reference counter used by Icon, Menu,
// Submenu, and menu item handles so copies share one native handle and release
// it exactly once when the last owner closes.

package muda

import (
	"strconv"
	"sync/atomic"
)

// AddOpKind identifies whether an item is appended or inserted at a position.
type AddOpKind int

const (
	// AddOpAppend appends an item to the end.
	AddOpAppend AddOpKind = iota
	// AddOpInsert inserts an item at Position.
	AddOpInsert
)

// AddOp corresponds to muda::util::AddOp.
type AddOp struct {
	Kind     AddOpKind
	Position int
}

// NewAppendOp returns AddOp::Append.
func NewAppendOp() AddOp { return AddOp{Kind: AddOpAppend} }

// NewInsertOp returns AddOp::Insert(position).
func NewInsertOp(position int) AddOp { return AddOp{Kind: AddOpInsert, Position: position} }

// Counter is an atomic monotonic counter (muda::util::Counter).
type Counter struct {
	n atomic.Uint32
}

// NewCounter creates a Counter starting at 1.
func NewCounter() *Counter {
	return NewCounterWithStart(1)
}

// NewCounterWithStart creates a Counter starting at start.
func NewCounterWithStart(start uint32) *Counter {
	c := &Counter{}
	c.n.Store(start)
	return c
}

// Next returns the current value and increments the counter.
func (c *Counter) Next() uint32 {
	return c.n.Add(1) - 1
}

// idCounter matches static ID_COUNTER starting at 0.
var idCounter = NewCounterWithStart(0)

// NextId returns *id if non-nil, otherwise the next generated MenuId.
func NextId(id *MenuId) MenuId {
	if id != nil {
		return *id
	}
	return MenuId{Value: strconv.FormatUint(uint64(idCounter.Next()), 10)}
}

// handleState stores the per-handle closed flag on the heap so plain Go copies
// of a value handle (Icon) share the same flag and cannot release someone
// else's reference. NewIcon and Clone each allocate a fresh handleState.
type handleState struct {
	released atomic.Bool
}

// sharedRef tracks shared ownership of a handle (like Rust Rc / Arc).
// retain uses a CAS loop and refuses to raise count from zero.
type sharedRef struct {
	count     atomic.Int64
	destroyed atomic.Bool
}

func newSharedRef() *sharedRef {
	r := &sharedRef{}
	r.count.Store(1)
	return r
}

func (r *sharedRef) retain() bool {
	if r == nil {
		return false
	}
	for {
		n := r.count.Load()
		if n <= 0 {
			return false
		}
		if r.count.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

func (r *sharedRef) release(destroy func()) {
	if r == nil {
		return
	}
	if r.count.Add(-1) == 0 {
		r.destroyed.Store(true)
		if destroy != nil {
			destroy()
		}
	}
}

func (r *sharedRef) isDestroyed() bool {
	return r == nil || r.destroyed.Load()
}

func (r *sharedRef) strongCount() int64 {
	if r == nil {
		return 0
	}
	return r.count.Load()
}

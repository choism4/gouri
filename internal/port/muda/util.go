// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/util.rs.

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

// idCounter is ID_COUNTER.
var idCounter = newIDCounter()

func newIDCounter() *Counter { return NewCounterWithStart(0) }

// NextId returns *id if non-nil, otherwise the next generated MenuId.
func NextId(id *MenuId) MenuId {
	if id != nil {
		return *id
	}
	return MenuId{Value: strconv.FormatUint(uint64(idCounter.Next()), 10)}
}

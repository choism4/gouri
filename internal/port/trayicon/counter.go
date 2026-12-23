// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/counter.rs.

package trayicon

import "sync/atomic"

// Counter produces monotonically increasing uint32 values starting at 1,
// matching tray-icon's AtomicU32::new(1).fetch_add(1, Ordering::Relaxed).
type Counter struct {
	n atomic.Uint32
}

// NewCounter returns a Counter whose first Next call returns 1.
func NewCounter() *Counter {
	return &Counter{}
}

// Next returns the current value and advances the counter (wrapping at MaxUint32).
func (c *Counter) Next() uint32 {
	return c.n.Add(1)
}

// NextInternalID takes the next number of the counter that also makes unique ids (COUNTER). The Windows
// backend uses it for the uID of an icon.
func NextInternalID() uint32 { return defaultCounter.Next() }

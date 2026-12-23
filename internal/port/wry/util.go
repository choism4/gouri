// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/util.rs.
//
// Upstream compiles this module under
// #[cfg(any(target_os = "macos", target_os = "android", target_os = "ios"))].
// This Go translation has no build tag.

package wry

import "sync/atomic"

// Counter produces monotonically increasing uint32 IDs starting at 1.
// Construct with NewCounter; the Go zero value starts at 0.
type Counter struct {
	value atomic.Uint32
}

// NewCounter returns a Counter initialized to 1, matching Counter::new().
func NewCounter() *Counter {
	c := &Counter{}
	c.value.Store(1)
	return c
}

// Next returns the current value and increments the counter by 1 (wrapping mod
// 2^32 on overflow), matching AtomicU32::fetch_add(1, Ordering::Relaxed).
func (c *Counter) Next() uint32 {
	return c.value.Add(1) - 1
}

// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Tests written for the Go translation of src/util.rs; upstream has none.

package wry

import (
	"math"
	"sync"
	"testing"
)

func TestCounterSequenceAndWrap(t *testing.T) {
	c := NewCounter()
	if got := c.Next(); got != 1 {
		t.Fatalf("first Next() = %d, want 1", got)
	}
	if got := c.Next(); got != 2 {
		t.Fatalf("second Next() = %d, want 2", got)
	}

	// Verify u32 wrapping matches AtomicU32::fetch_add(1, Relaxed).
	c.value.Store(math.MaxUint32)
	if got := c.Next(); got != math.MaxUint32 {
		t.Fatalf("wrap Next() before overflow = %d, want %d", got, uint32(math.MaxUint32))
	}
	if got := c.Next(); got != 0 {
		t.Fatalf("wrap Next() after overflow = %d, want 0", got)
	}
}

func TestCounterConcurrentUniqueness(t *testing.T) {
	c := NewCounter()
	const goroutines = 8
	const perG = 100
	results := make(chan uint32, goroutines*perG)
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perG; j++ {
				results <- c.Next()
			}
		}()
	}
	wg.Wait()
	close(results)

	seen := make(map[uint32]bool, goroutines*perG)
	for id := range results {
		if seen[id] {
			t.Fatalf("duplicate counter id %d", id)
		}
		seen[id] = true
	}
	if len(seen) != goroutines*perG {
		t.Fatalf("got %d ids, want %d", len(seen), goroutines*perG)
	}
}

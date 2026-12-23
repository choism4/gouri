// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/lib.rs (extract_width_height).
// Also contains sharedRef and handleState, the atomic reference counter and
// per-handle closed flag used by Icon and VideoMode. Calling Clone() creates a
// new independent owner sharing one native count; a plain Go value copy shares
// the same handle and closed flag and is NOT a second owner.

package tao

import (
	"fmt"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
)

// handleState stores the per-handle closed flag on the heap so plain Go copies
// of a handle share the same flag and cannot release someone else's reference.
// NewIcon/NewVideoMode and Clone each allocate a fresh handleState.
type handleState struct {
	released atomic.Bool
}

// sharedRef tracks shared ownership of a native handle (like Rust Arc /
// Retained). It starts at count 1; Clone increments it via CAS (refusing to
// raise from 0), and release calls destroy exactly once when count hits 0.
type sharedRef struct {
	count atomic.Int64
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
	if r.count.Add(-1) == 0 && destroy != nil {
		destroy()
	}
}

// ExtractWidthHeight is tao::extract_width_height (src/lib.rs:185).
// Pointer forms (*dpi.PhysicalSize, *dpi.LogicalSize) are also accepted so
// passing a pointer to a size never panics.
func ExtractWidthHeight(size dpi.Size) (dpi.PixelUnit, dpi.PixelUnit) {
	switch s := size.(type) {
	case dpi.PhysicalSize:
		return dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: dpi.PixelI32(float64(s.Width))}},
			dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: dpi.PixelI32(float64(s.Height))}}
	case *dpi.PhysicalSize:
		if s == nil {
			panic("ExtractWidthHeight called with nil *dpi.PhysicalSize")
		}
		return dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: dpi.PixelI32(float64(s.Width))}},
			dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: dpi.PixelI32(float64(s.Height))}}
	case dpi.LogicalSize:
		return dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: s.Width}},
			dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: s.Height}}
	case *dpi.LogicalSize:
		if s == nil {
			panic("ExtractWidthHeight called with nil *dpi.LogicalSize")
		}
		return dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: s.Width}},
			dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: s.Height}}
	default:
		panic(fmt.Sprintf("unknown dpi.Size variant %T", size))
	}
}

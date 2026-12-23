// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from the dpi crate, version 0.1.2, src/lib.rs (re-exported by tao 0.37.3
// as tao::dpi). That file is Apache-2.0; the crate's MIT part is its src/libm.rs,
// which is not translated.

package tao

import (
	"fmt"
	"math"
)

// PhysicalPosition is dpi::PhysicalPosition<i32>.
type PhysicalPosition struct{ X, Y int32 }

// PhysicalSize is dpi::PhysicalSize<u32>.
type PhysicalSize struct{ Width, Height uint32 }

// LogicalPosition is dpi::LogicalPosition<f64>.
type LogicalPosition struct{ X, Y float64 }

// Position is the dpi::Position enum: exactly one of PhysicalPosition or
// LogicalPosition.
type Position interface {
	// ToPhysical is Position::to_physical::<i32>. The error is for an invalid scale
	// factor, for which upstream panics.
	ToPhysical(scaleFactor float64) (PhysicalPosition, error)
}

// ValidateScaleFactor reports whether scaleFactor is usable: a normal number greater
// than zero.
func ValidateScaleFactor(scaleFactor float64) bool {
	const minNormal = 0x1p-1022
	return scaleFactor >= minNormal && scaleFactor <= math.MaxFloat64
}

// ToPhysical returns p unchanged.
func (p PhysicalPosition) ToPhysical(float64) (PhysicalPosition, error) { return p, nil }

// ToPhysical scales p and rounds half away from zero, as Pixel::from_f64 does.
func (p LogicalPosition) ToPhysical(scaleFactor float64) (PhysicalPosition, error) {
	if !ValidateScaleFactor(scaleFactor) {
		return PhysicalPosition{}, fmt.Errorf("invalid scale factor %v", scaleFactor)
	}
	return PhysicalPosition{X: pixelI32(p.X * scaleFactor), Y: pixelI32(p.Y * scaleFactor)}, nil
}

// pixelI32 is `round(f) as i32`. Rust float casts saturate and turn NaN into 0,
// while an out of range Go conversion is implementation defined.
func pixelI32(f float64) int32 {
	f = math.Round(f)
	switch {
	case math.IsNaN(f):
		return 0
	case f >= math.MaxInt32:
		return math.MaxInt32
	case f <= math.MinInt32:
		return math.MinInt32
	}
	return int32(f)
}

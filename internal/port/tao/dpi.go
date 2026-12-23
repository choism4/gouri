// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from the dpi crate, version 0.1.2, src/lib.rs (re-exported by tao 0.37.3
// as tao::dpi). The dpi crate is licensed Apache-2.0 AND MIT.

package tao

import "math"

// PhysicalPosition is dpi::PhysicalPosition<i32>.
type PhysicalPosition struct{ X, Y int32 }

// PhysicalSize is dpi::PhysicalSize<u32>.
type PhysicalSize struct{ Width, Height uint32 }

// LogicalPosition is dpi::LogicalPosition<f64>.
type LogicalPosition struct{ X, Y float64 }

// Position is the dpi::Position enum: exactly one of PhysicalPosition or
// LogicalPosition.
type Position interface {
	// ToPhysical is Position::to_physical::<i32>.
	ToPhysical(scaleFactor float64) PhysicalPosition
}

// ToPhysical returns p unchanged.
func (p PhysicalPosition) ToPhysical(float64) PhysicalPosition { return p }

// ToPhysical scales p and rounds half away from zero, as Pixel::from_f64 does.
func (p LogicalPosition) ToPhysical(scaleFactor float64) PhysicalPosition {
	return PhysicalPosition{X: pixelI32(p.X * scaleFactor), Y: pixelI32(p.Y * scaleFactor)}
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

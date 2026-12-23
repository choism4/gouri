// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from the dpi crate, version 0.1.2, src/lib.rs (re-exported by
// tao 0.37.3 as tao::dpi), and tao 0.37.3, src/lib.rs (extract_width_height).
//
// These are the additional dpi types required by window.go and event.go.
// PhysicalPosition, PhysicalSize, LogicalPosition, Position,
// ValidateScaleFactor and pixelI32 remain in dpi.go (untouched in slice 3).
// Insets types and serde/mint impls are not translated here.

package tao

import (
	"fmt"
	"math"
)

// LogicalUnit is dpi::LogicalUnit<f64>.
type LogicalUnit struct{ Value float64 }

// LogicalUnit constants from dpi::LogicalUnit.
var (
	// LogicalUnitMax represents a maximum logical unit equal to f64::MAX.
	LogicalUnitMax = LogicalUnit{Value: math.MaxFloat64}
	// LogicalUnitMin represents a minimum logical unit equal to f64::MIN (-f64::MAX).
	LogicalUnitMin = LogicalUnit{Value: -math.MaxFloat64}
	// LogicalUnitZero represents a logical unit of 0.0.
	LogicalUnitZero = LogicalUnit{Value: 0.0}
)

// ToPhysicalF64 is LogicalUnit::to_physical::<f64>.
func (u LogicalUnit) ToPhysicalF64(scaleFactor float64) (PhysicalUnitF64, error) {
	if !ValidateScaleFactor(scaleFactor) {
		return PhysicalUnitF64{}, fmt.Errorf("invalid scale factor %v", scaleFactor)
	}
	return PhysicalUnitF64{Value: u.Value * scaleFactor}, nil
}

// ToPhysicalU32 is LogicalUnit::to_physical::<u32>.
func (u LogicalUnit) ToPhysicalU32(scaleFactor float64) (PhysicalUnitU32, error) {
	if !ValidateScaleFactor(scaleFactor) {
		return PhysicalUnitU32{}, fmt.Errorf("invalid scale factor %v", scaleFactor)
	}
	return PhysicalUnitU32{Value: pixelU32(u.Value * scaleFactor)}, nil
}

// PhysicalUnit is dpi::PhysicalUnit<i32>.
type PhysicalUnit struct{ Value int32 }

// PhysicalUnitF64 is dpi::PhysicalUnit<f64>.
type PhysicalUnitF64 struct{ Value float64 }

// PhysicalUnitU32 is dpi::PhysicalUnit<u32>.
type PhysicalUnitU32 struct{ Value uint32 }

// ToLogicalF64 is PhysicalUnit::to_logical::<f64>.
func (u PhysicalUnit) ToLogicalF64(scaleFactor float64) (LogicalUnit, error) {
	if !ValidateScaleFactor(scaleFactor) {
		return LogicalUnit{}, fmt.Errorf("invalid scale factor %v", scaleFactor)
	}
	return LogicalUnit{Value: float64(u.Value) / scaleFactor}, nil
}

// PixelUnit is the dpi::PixelUnit enum: either Physical(PhysicalUnit<i32>) or
// Logical(LogicalUnit<f64>).
type PixelUnit interface {
	isPixelUnit()
	// ToLogicalF64 is PixelUnit::to_logical::<f64>.
	ToLogicalF64(scaleFactor float64) (LogicalUnit, error)
	// ToPhysicalF64 is PixelUnit::to_physical::<f64>.
	ToPhysicalF64(scaleFactor float64) (PhysicalUnitF64, error)
	// ToPhysicalU32 is PixelUnit::to_physical::<u32>.
	ToPhysicalU32(scaleFactor float64) (PhysicalUnitU32, error)
}

// PhysicalPixelUnit is PixelUnit::Physical(PhysicalUnit<i32>).
type PhysicalPixelUnit struct{ Unit PhysicalUnit }

func (PhysicalPixelUnit) isPixelUnit() {}

// ToLogicalF64 converts a physical pixel unit to logical pixels.
func (u PhysicalPixelUnit) ToLogicalF64(scaleFactor float64) (LogicalUnit, error) {
	return u.Unit.ToLogicalF64(scaleFactor)
}

// ToPhysicalF64 returns the physical pixel unit as float64 without validating
// scaleFactor, matching dpi::PixelUnit::to_physical.
func (u PhysicalPixelUnit) ToPhysicalF64(float64) (PhysicalUnitF64, error) {
	return PhysicalUnitF64{Value: float64(u.Unit.Value)}, nil
}

// ToPhysicalU32 returns the physical pixel unit as uint32 without validating
// scaleFactor, matching dpi::PixelUnit::to_physical.
func (u PhysicalPixelUnit) ToPhysicalU32(float64) (PhysicalUnitU32, error) {
	return PhysicalUnitU32{Value: pixelU32(float64(u.Unit.Value))}, nil
}

// LogicalPixelUnit is PixelUnit::Logical(LogicalUnit<f64>).
type LogicalPixelUnit struct{ Unit LogicalUnit }

func (LogicalPixelUnit) isPixelUnit() {}

// ToLogicalF64 returns the logical pixel unit unchanged without validating
// scaleFactor, matching dpi::PixelUnit::to_logical.
func (u LogicalPixelUnit) ToLogicalF64(float64) (LogicalUnit, error) {
	return u.Unit, nil
}

// ToPhysicalF64 scales the logical pixel unit to physical float64 pixels.
func (u LogicalPixelUnit) ToPhysicalF64(scaleFactor float64) (PhysicalUnitF64, error) {
	return u.Unit.ToPhysicalF64(scaleFactor)
}

// ToPhysicalU32 scales the logical pixel unit to physical uint32 pixels.
func (u LogicalPixelUnit) ToPhysicalU32(scaleFactor float64) (PhysicalUnitU32, error) {
	return u.Unit.ToPhysicalU32(scaleFactor)
}

// PixelUnit constants from dpi::PixelUnit.
var (
	// PixelUnitMax is PixelUnit::MAX (LogicalUnit(f64::MAX)).
	PixelUnitMax PixelUnit = LogicalPixelUnit{Unit: LogicalUnitMax}
	// PixelUnitMin is PixelUnit::MIN (LogicalUnit(f64::MIN), i.e. -math.MaxFloat64).
	PixelUnitMin PixelUnit = LogicalPixelUnit{Unit: LogicalUnitMin}
	// PixelUnitZero is PixelUnit::ZERO (LogicalUnit(0.0)).
	PixelUnitZero PixelUnit = LogicalPixelUnit{Unit: LogicalUnitZero}
)

// PhysicalPositionF64 is dpi::PhysicalPosition<f64>.
type PhysicalPositionF64 struct{ X, Y float64 }

// PhysicalSizeF64 is dpi::PhysicalSize<f64>.
type PhysicalSizeF64 struct{ Width, Height float64 }

// ToLogical converts s to LogicalSize using scaleFactor.
func (s PhysicalSizeF64) ToLogical(scaleFactor float64) (LogicalSize, error) {
	if !ValidateScaleFactor(scaleFactor) {
		return LogicalSize{}, fmt.Errorf("invalid scale factor %v", scaleFactor)
	}
	return LogicalSize{Width: s.Width / scaleFactor, Height: s.Height / scaleFactor}, nil
}

// LogicalSize is dpi::LogicalSize<f64>.
type LogicalSize struct{ Width, Height float64 }

// ToPhysical converts s to PhysicalSize<u32> by scaling and rounding half away
// from zero.
func (s LogicalSize) ToPhysical(scaleFactor float64) (PhysicalSize, error) {
	if !ValidateScaleFactor(scaleFactor) {
		return PhysicalSize{}, fmt.Errorf("invalid scale factor %v", scaleFactor)
	}
	return PhysicalSize{
		Width:  pixelU32(s.Width * scaleFactor),
		Height: pixelU32(s.Height * scaleFactor),
	}, nil
}

// ToPhysicalF64 converts s to PhysicalSize<f64> by scaling without rounding.
func (s LogicalSize) ToPhysicalF64(scaleFactor float64) (PhysicalSizeF64, error) {
	if !ValidateScaleFactor(scaleFactor) {
		return PhysicalSizeF64{}, fmt.Errorf("invalid scale factor %v", scaleFactor)
	}
	return PhysicalSizeF64{
		Width:  s.Width * scaleFactor,
		Height: s.Height * scaleFactor,
	}, nil
}

// ToLogical returns s unchanged without validating scaleFactor, matching
// dpi::Size::to_logical.
func (s LogicalSize) ToLogical(float64) (LogicalSize, error) { return s, nil }

func (LogicalSize) isSize() {}

// ToPhysical returns s unchanged without validating scaleFactor, matching
// dpi::Size::to_physical.
func (s PhysicalSize) ToPhysical(float64) (PhysicalSize, error) { return s, nil }

// ToPhysicalF64 returns s cast to float64 without validating scaleFactor,
// matching dpi::Size::to_physical::<f64>.
func (s PhysicalSize) ToPhysicalF64(float64) (PhysicalSizeF64, error) {
	return PhysicalSizeF64{Width: float64(s.Width), Height: float64(s.Height)}, nil
}

// ToLogical converts s to LogicalSize using scaleFactor.
func (s PhysicalSize) ToLogical(scaleFactor float64) (LogicalSize, error) {
	if !ValidateScaleFactor(scaleFactor) {
		return LogicalSize{}, fmt.Errorf("invalid scale factor %v", scaleFactor)
	}
	return LogicalSize{
		Width:  float64(s.Width) / scaleFactor,
		Height: float64(s.Height) / scaleFactor,
	}, nil
}

func (PhysicalSize) isSize() {}

// Size is the dpi::Size enum: either PhysicalSize or LogicalSize.
type Size interface {
	isSize()
	// ToLogical is Size::to_logical::<f64>.
	ToLogical(scaleFactor float64) (LogicalSize, error)
	// ToPhysical is Size::to_physical::<u32>.
	ToPhysical(scaleFactor float64) (PhysicalSize, error)
	// ToPhysicalF64 is Size::to_physical::<f64>.
	ToPhysicalF64(scaleFactor float64) (PhysicalSizeF64, error)
}

// SizeClamp is dpi::Size::clamp. Upstream panics when min > max or either bound
// is NaN; here an error is returned instead.
func SizeClamp(input, min, max Size, scaleFactor float64) (Size, error) {
	inPhys, err := input.ToPhysicalF64(scaleFactor)
	if err != nil {
		return nil, err
	}
	minPhys, err := min.ToPhysicalF64(scaleFactor)
	if err != nil {
		return nil, err
	}
	maxPhys, err := max.ToPhysicalF64(scaleFactor)
	if err != nil {
		return nil, err
	}

	width, err := clampF64(inPhys.Width, minPhys.Width, maxPhys.Width)
	if err != nil {
		return nil, err
	}
	height, err := clampF64(inPhys.Height, minPhys.Height, maxPhys.Height)
	if err != nil {
		return nil, err
	}

	return PhysicalSize{Width: pixelU32(width), Height: pixelU32(height)}, nil
}

// clampF64 matches Rust f64::clamp, returning an error where Rust panics.
func clampF64(x, min, max float64) (float64, error) {
	if math.IsNaN(min) || math.IsNaN(max) || min > max {
		return 0, fmt.Errorf("invalid clamp bounds min=%v max=%v", min, max)
	}
	if x < min {
		return min, nil
	}
	if x > max {
		return max, nil
	}
	return x, nil
}

// pixelU32 is `round(f) as u32`. Rust float casts saturate and turn NaN into 0,
// while an out-of-range Go conversion is implementation defined.
func pixelU32(f float64) uint32 {
	f = math.Round(f)
	switch {
	case math.IsNaN(f), f <= 0:
		return 0
	case f >= math.MaxUint32:
		return math.MaxUint32
	}
	return uint32(f)
}

// extractWidthHeight is tao::extract_width_height from src/lib.rs.
func extractWidthHeight(size Size) (PixelUnit, PixelUnit) {
	switch s := size.(type) {
	case PhysicalSize:
		return PhysicalPixelUnit{Unit: PhysicalUnit{Value: pixelI32(float64(s.Width))}},
			PhysicalPixelUnit{Unit: PhysicalUnit{Value: pixelI32(float64(s.Height))}}
	case LogicalSize:
		return LogicalPixelUnit{Unit: LogicalUnit{Value: s.Width}},
			LogicalPixelUnit{Unit: LogicalUnit{Value: s.Height}}
	default:
		panic(fmt.Sprintf("unknown tao.Size variant %T", size))
	}
}

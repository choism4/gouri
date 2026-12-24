// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from the dpi crate, version 0.1.2, src/lib.rs.
// That file is Apache-2.0 under the default std feature; the MIT fallback
// src/libm.rs is not translated because Go's math.Round matches f64::round.
//
// Not translated (unused by pinned tao 0.37.3, wry 0.57.4 and
// tauri-runtime-wry 2.12.5):
// - LogicalInsets, PhysicalInsets, Insets
// - serde Serialize/Deserialize impls
// - mint conversions
// - From<(X, X)> / From<[X; 2]> tuple and array trait impls (replaced by
//   Go field access; tuple conversions are used upstream at e.g. tao
//   windows/window.rs:194, 240, 471 and wry webkitgtk/mod.rs:980-981).
//
// Note on i32/u32 logical inputs (e.g. tao linux/window.rs:460-469 and
// tauri-runtime-wry monitor/linux.rs:14): construct LogicalPosition or
// LogicalSize (float64) and call ToPhysical*; converting integer values
// exactly to float64 yields the same result.
//
// Departure from upstream panics: functions that assert
// validate_scale_factor(scale_factor) or f64::clamp bounds return an error
// instead of panicking.
//
// Note on upstream constants: PhysicalUnit::MAX, MIN and ZERO in dpi 0.1.2
// have type LogicalUnit<f64> (lines 248-252); kept verbatim here as functions
// so callers cannot mutate shared package globals.
//
// Explicit target-typed names (ToPhysicalI32, ToPhysicalU32, ToLogicalF64,
// etc.) are used instead of ambiguous short aliases because Rust infers i32
// for Position and u32 for Size.

package dpi

import (
	"fmt"
	"math"
)

// Pixel conversions matching dpi::Pixel::from_f64.
// Integer targets round half away from zero (math.Round), saturate at the
// target bounds, and map NaN to 0 (matching Rust `round(f) as <int>`).
// Float targets do not round.

// PixelU8 is `round(f) as u8`.
func PixelU8(f float64) uint8 {
	f = math.Round(f)
	switch {
	case math.IsNaN(f), f <= 0:
		return 0
	case f >= math.MaxUint8:
		return math.MaxUint8
	}
	return uint8(f)
}

// PixelU16 is `round(f) as u16`.
func PixelU16(f float64) uint16 {
	f = math.Round(f)
	switch {
	case math.IsNaN(f), f <= 0:
		return 0
	case f >= math.MaxUint16:
		return math.MaxUint16
	}
	return uint16(f)
}

// PixelU32 is `round(f) as u32`.
func PixelU32(f float64) uint32 {
	f = math.Round(f)
	switch {
	case math.IsNaN(f), f <= 0:
		return 0
	case f >= math.MaxUint32:
		return math.MaxUint32
	}
	return uint32(f)
}

// PixelI8 is `round(f) as i8`.
func PixelI8(f float64) int8 {
	f = math.Round(f)
	switch {
	case math.IsNaN(f):
		return 0
	case f >= math.MaxInt8:
		return math.MaxInt8
	case f <= math.MinInt8:
		return math.MinInt8
	}
	return int8(f)
}

// PixelI16 is `round(f) as i16`.
func PixelI16(f float64) int16 {
	f = math.Round(f)
	switch {
	case math.IsNaN(f):
		return 0
	case f >= math.MaxInt16:
		return math.MaxInt16
	case f <= math.MinInt16:
		return math.MinInt16
	}
	return int16(f)
}

// PixelI32 is `round(f) as i32`.
func PixelI32(f float64) int32 {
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

// PixelF32 is `f as f32`.
func PixelF32(f float64) float32 { return float32(f) }

// PixelF64 is identity.
func PixelF64(f float64) float64 { return f }

// ValidateScaleFactor checks that scaleFactor is a normal positive float64.
func ValidateScaleFactor(scaleFactor float64) bool {
	const minNormal = 0x1p-1022
	return scaleFactor >= minNormal && scaleFactor <= math.MaxFloat64
}

func checkScale(scaleFactor float64) error {
	if !ValidateScaleFactor(scaleFactor) {
		return fmt.Errorf("invalid scale factor %v", scaleFactor)
	}
	return nil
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

// ---------------------------------------------------------------------------
// LogicalUnit / PhysicalUnit / PixelUnit
// ---------------------------------------------------------------------------

// LogicalUnit is dpi::LogicalUnit<f64>.
type LogicalUnit struct{ Value float64 }

// LogicalUnitU32 is dpi::LogicalUnit<u32>.
type LogicalUnitU32 struct{ Value uint32 }

// LogicalUnitI32 is dpi::LogicalUnit<i32>.
type LogicalUnitI32 struct{ Value int32 }

// LogicalUnitF32 is dpi::LogicalUnit<f32>.
type LogicalUnitF32 struct{ Value float32 }

// LogicalUnitMax returns LogicalUnit::MAX (f64::MAX).
func LogicalUnitMax() LogicalUnit { return LogicalUnit{Value: math.MaxFloat64} }

// LogicalUnitMin returns LogicalUnit::MIN (f64::MIN, i.e. -math.MaxFloat64).
func LogicalUnitMin() LogicalUnit { return LogicalUnit{Value: -math.MaxFloat64} }

// LogicalUnitZero returns LogicalUnit::ZERO (0.0).
func LogicalUnitZero() LogicalUnit { return LogicalUnit{Value: 0.0} }

// ToPhysicalU32 is LogicalUnit<f64>::to_physical::<u32>.
func (u LogicalUnit) ToPhysicalU32(scaleFactor float64) (PhysicalUnitU32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalUnitU32{}, err
	}
	return PhysicalUnitU32{Value: PixelU32(u.Value * scaleFactor)}, nil
}

// ToPhysicalI32 is LogicalUnit<f64>::to_physical::<i32>.
func (u LogicalUnit) ToPhysicalI32(scaleFactor float64) (PhysicalUnit, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalUnit{}, err
	}
	return PhysicalUnit{Value: PixelI32(u.Value * scaleFactor)}, nil
}

// ToPhysicalF32 is LogicalUnit<f64>::to_physical::<f32>.
func (u LogicalUnit) ToPhysicalF32(scaleFactor float64) (PhysicalUnitF32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalUnitF32{}, err
	}
	return PhysicalUnitF32{Value: PixelF32(u.Value * scaleFactor)}, nil
}

// ToPhysicalF64 is LogicalUnit<f64>::to_physical::<f64>.
func (u LogicalUnit) ToPhysicalF64(scaleFactor float64) (PhysicalUnitF64, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalUnitF64{}, err
	}
	return PhysicalUnitF64{Value: u.Value * scaleFactor}, nil
}

// CastU32 is LogicalUnit<f64>::cast::<u32>.
func (u LogicalUnit) CastU32() LogicalUnitU32 { return LogicalUnitU32{Value: PixelU32(u.Value)} }

// CastI32 is LogicalUnit<f64>::cast::<i32>.
func (u LogicalUnit) CastI32() LogicalUnitI32 { return LogicalUnitI32{Value: PixelI32(u.Value)} }

// CastF32 is LogicalUnit<f64>::cast::<f32>.
func (u LogicalUnit) CastF32() LogicalUnitF32 { return LogicalUnitF32{Value: PixelF32(u.Value)} }

// LogicalUnitFromPhysicalF64 is LogicalUnit<f64>::from_physical(PhysicalUnit<f64>, scaleFactor).
func LogicalUnitFromPhysicalF64(physical PhysicalUnitF64, scaleFactor float64) (LogicalUnit, error) {
	return physical.ToLogicalF64(scaleFactor)
}

// LogicalUnitFromPhysicalI32 is LogicalUnit<f64>::from_physical(PhysicalUnit<i32>, scaleFactor).
func LogicalUnitFromPhysicalI32(physical PhysicalUnit, scaleFactor float64) (LogicalUnit, error) {
	return physical.ToLogicalF64(scaleFactor)
}

// PhysicalUnit is dpi::PhysicalUnit<i32>.
type PhysicalUnit struct{ Value int32 }

// PhysicalUnitU32 is dpi::PhysicalUnit<u32>.
type PhysicalUnitU32 struct{ Value uint32 }

// PhysicalUnitF32 is dpi::PhysicalUnit<f32>.
type PhysicalUnitF32 struct{ Value float32 }

// PhysicalUnitF64 is dpi::PhysicalUnit<f64>.
type PhysicalUnitF64 struct{ Value float64 }

// PhysicalUnitMax returns PhysicalUnit::MAX (type LogicalUnit<f64> in dpi 0.1.2).
func PhysicalUnitMax() LogicalUnit { return LogicalUnit{Value: math.MaxFloat64} }

// PhysicalUnitMin returns PhysicalUnit::MIN (type LogicalUnit<f64> in dpi 0.1.2).
func PhysicalUnitMin() LogicalUnit { return LogicalUnit{Value: -math.MaxFloat64} }

// PhysicalUnitZero returns PhysicalUnit::ZERO (type LogicalUnit<f64> in dpi 0.1.2).
func PhysicalUnitZero() LogicalUnit { return LogicalUnit{Value: 0.0} }

// ToLogicalF64 is PhysicalUnit<i32>::to_logical::<f64>.
func (u PhysicalUnit) ToLogicalF64(scaleFactor float64) (LogicalUnit, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalUnit{}, err
	}
	return LogicalUnit{Value: float64(u.Value) / scaleFactor}, nil
}

// ToLogicalF32 is PhysicalUnit<i32>::to_logical::<f32>.
func (u PhysicalUnit) ToLogicalF32(scaleFactor float64) (LogicalUnitF32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalUnitF32{}, err
	}
	return LogicalUnitF32{Value: PixelF32(float64(u.Value) / scaleFactor)}, nil
}

// ToLogicalI32 is PhysicalUnit<i32>::to_logical::<i32>.
func (u PhysicalUnit) ToLogicalI32(scaleFactor float64) (LogicalUnitI32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalUnitI32{}, err
	}
	return LogicalUnitI32{Value: PixelI32(float64(u.Value) / scaleFactor)}, nil
}

// ToLogicalU32 is PhysicalUnit<i32>::to_logical::<u32>.
func (u PhysicalUnit) ToLogicalU32(scaleFactor float64) (LogicalUnitU32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalUnitU32{}, err
	}
	return LogicalUnitU32{Value: PixelU32(float64(u.Value) / scaleFactor)}, nil
}

// ToLogicalF64 is PhysicalUnit<f64>::to_logical::<f64>.
func (u PhysicalUnitF64) ToLogicalF64(scaleFactor float64) (LogicalUnit, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalUnit{}, err
	}
	return LogicalUnit{Value: u.Value / scaleFactor}, nil
}

// PhysicalUnitFromLogical is PhysicalUnit<i32>::from_logical(LogicalUnit<f64>, scaleFactor).
func PhysicalUnitFromLogical(logical LogicalUnit, scaleFactor float64) (PhysicalUnit, error) {
	return logical.ToPhysicalI32(scaleFactor)
}

// PhysicalUnitU32FromLogical is PhysicalUnit<u32>::from_logical(LogicalUnit<f64>, scaleFactor).
func PhysicalUnitU32FromLogical(logical LogicalUnit, scaleFactor float64) (PhysicalUnitU32, error) {
	return logical.ToPhysicalU32(scaleFactor)
}

// PixelUnit is the dpi::PixelUnit enum: Physical(PhysicalUnit<i32>) or
// Logical(LogicalUnit<f64>).
type PixelUnit interface {
	isPixelUnit()
	ToLogicalF64(scaleFactor float64) (LogicalUnit, error)
	ToLogicalF32(scaleFactor float64) (LogicalUnitF32, error)
	ToLogicalI32(scaleFactor float64) (LogicalUnitI32, error)
	ToLogicalU32(scaleFactor float64) (LogicalUnitU32, error)
	ToPhysicalF64(scaleFactor float64) (PhysicalUnitF64, error)
	ToPhysicalF32(scaleFactor float64) (PhysicalUnitF32, error)
	ToPhysicalI32(scaleFactor float64) (PhysicalUnit, error)
	ToPhysicalU32(scaleFactor float64) (PhysicalUnitU32, error)
}

// PhysicalPixelUnit is PixelUnit::Physical(PhysicalUnit<i32>).
type PhysicalPixelUnit struct{ Unit PhysicalUnit }

func (PhysicalPixelUnit) isPixelUnit() {}

func (u PhysicalPixelUnit) ToLogicalF64(scaleFactor float64) (LogicalUnit, error) {
	return u.Unit.ToLogicalF64(scaleFactor)
}
func (u PhysicalPixelUnit) ToLogicalF32(scaleFactor float64) (LogicalUnitF32, error) {
	return u.Unit.ToLogicalF32(scaleFactor)
}
func (u PhysicalPixelUnit) ToLogicalI32(scaleFactor float64) (LogicalUnitI32, error) {
	return u.Unit.ToLogicalI32(scaleFactor)
}
func (u PhysicalPixelUnit) ToLogicalU32(scaleFactor float64) (LogicalUnitU32, error) {
	return u.Unit.ToLogicalU32(scaleFactor)
}

// ToPhysical* on PhysicalPixelUnit do not validate scaleFactor, matching
// dpi::PixelUnit::to_physical.
func (u PhysicalPixelUnit) ToPhysicalF64(float64) (PhysicalUnitF64, error) {
	return PhysicalUnitF64{Value: float64(u.Unit.Value)}, nil
}
func (u PhysicalPixelUnit) ToPhysicalF32(float64) (PhysicalUnitF32, error) {
	return PhysicalUnitF32{Value: PixelF32(float64(u.Unit.Value))}, nil
}
func (u PhysicalPixelUnit) ToPhysicalI32(float64) (PhysicalUnit, error) {
	return u.Unit, nil
}
func (u PhysicalPixelUnit) ToPhysicalU32(float64) (PhysicalUnitU32, error) {
	return PhysicalUnitU32{Value: PixelU32(float64(u.Unit.Value))}, nil
}

// LogicalPixelUnit is PixelUnit::Logical(LogicalUnit<f64>).
type LogicalPixelUnit struct{ Unit LogicalUnit }

func (LogicalPixelUnit) isPixelUnit() {}

// ToLogical* on LogicalPixelUnit do not validate scaleFactor, matching
// dpi::PixelUnit::to_logical.
func (u LogicalPixelUnit) ToLogicalF64(float64) (LogicalUnit, error) {
	return u.Unit, nil
}
func (u LogicalPixelUnit) ToLogicalF32(float64) (LogicalUnitF32, error) {
	return u.Unit.CastF32(), nil
}
func (u LogicalPixelUnit) ToLogicalI32(float64) (LogicalUnitI32, error) {
	return u.Unit.CastI32(), nil
}
func (u LogicalPixelUnit) ToLogicalU32(float64) (LogicalUnitU32, error) {
	return u.Unit.CastU32(), nil
}
func (u LogicalPixelUnit) ToPhysicalF64(scaleFactor float64) (PhysicalUnitF64, error) {
	return u.Unit.ToPhysicalF64(scaleFactor)
}
func (u LogicalPixelUnit) ToPhysicalF32(scaleFactor float64) (PhysicalUnitF32, error) {
	return u.Unit.ToPhysicalF32(scaleFactor)
}
func (u LogicalPixelUnit) ToPhysicalI32(scaleFactor float64) (PhysicalUnit, error) {
	return u.Unit.ToPhysicalI32(scaleFactor)
}
func (u LogicalPixelUnit) ToPhysicalU32(scaleFactor float64) (PhysicalUnitU32, error) {
	return u.Unit.ToPhysicalU32(scaleFactor)
}

// PixelUnitMax returns PixelUnit::MAX (LogicalUnit(f64::MAX)).
func PixelUnitMax() PixelUnit { return LogicalPixelUnit{Unit: LogicalUnitMax()} }

// PixelUnitMin returns PixelUnit::MIN (LogicalUnit(f64::MIN), i.e. -math.MaxFloat64).
func PixelUnitMin() PixelUnit { return LogicalPixelUnit{Unit: LogicalUnitMin()} }

// PixelUnitZero returns PixelUnit::ZERO (LogicalUnit(0.0)).
func PixelUnitZero() PixelUnit { return LogicalPixelUnit{Unit: LogicalUnitZero()} }

// ---------------------------------------------------------------------------
// LogicalPosition / PhysicalPosition / Position
// ---------------------------------------------------------------------------

// LogicalPosition is dpi::LogicalPosition<f64>.
type LogicalPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// LogicalPositionF32 is dpi::LogicalPosition<f32>.
type LogicalPositionF32 struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

// LogicalPositionI32 is dpi::LogicalPosition<i32>.
type LogicalPositionI32 struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

// LogicalPositionU32 is dpi::LogicalPosition<u32>.
type LogicalPositionU32 struct {
	X uint32 `json:"x"`
	Y uint32 `json:"y"`
}

// ToPhysicalI32 is LogicalPosition<f64>::to_physical::<i32>.
func (p LogicalPosition) ToPhysicalI32(scaleFactor float64) (PhysicalPosition, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalPosition{}, err
	}
	return PhysicalPosition{X: PixelI32(p.X * scaleFactor), Y: PixelI32(p.Y * scaleFactor)}, nil
}

// ToPhysicalU32 is LogicalPosition<f64>::to_physical::<u32>.
func (p LogicalPosition) ToPhysicalU32(scaleFactor float64) (PhysicalPositionU32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalPositionU32{}, err
	}
	return PhysicalPositionU32{X: PixelU32(p.X * scaleFactor), Y: PixelU32(p.Y * scaleFactor)}, nil
}

// ToPhysicalF32 is LogicalPosition<f64>::to_physical::<f32>.
func (p LogicalPosition) ToPhysicalF32(scaleFactor float64) (PhysicalPositionF32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalPositionF32{}, err
	}
	return PhysicalPositionF32{X: PixelF32(p.X * scaleFactor), Y: PixelF32(p.Y * scaleFactor)}, nil
}

// ToPhysicalF64 is LogicalPosition<f64>::to_physical::<f64>.
func (p LogicalPosition) ToPhysicalF64(scaleFactor float64) (PhysicalPositionF64, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalPositionF64{}, err
	}
	return PhysicalPositionF64{X: p.X * scaleFactor, Y: p.Y * scaleFactor}, nil
}

// ToLogical* on LogicalPosition do not validate scaleFactor, matching dpi::Position::to_logical.
func (p LogicalPosition) ToLogicalF64(float64) (LogicalPosition, error) {
	return p, nil
}
func (p LogicalPosition) ToLogicalF32(float64) (LogicalPositionF32, error) {
	return p.CastF32(), nil
}
func (p LogicalPosition) ToLogicalI32(float64) (LogicalPositionI32, error) {
	return p.CastI32(), nil
}
func (p LogicalPosition) ToLogicalU32(float64) (LogicalPositionU32, error) {
	return p.CastU32(), nil
}

func (p LogicalPosition) CastF32() LogicalPositionF32 {
	return LogicalPositionF32{X: PixelF32(p.X), Y: PixelF32(p.Y)}
}
func (p LogicalPosition) CastI32() LogicalPositionI32 {
	return LogicalPositionI32{X: PixelI32(p.X), Y: PixelI32(p.Y)}
}
func (p LogicalPosition) CastU32() LogicalPositionU32 {
	return LogicalPositionU32{X: PixelU32(p.X), Y: PixelU32(p.Y)}
}

func (LogicalPosition) isPosition() {}

// LogicalPositionFromPhysical is LogicalPosition<f64>::from_physical(PhysicalPosition<i32>, scaleFactor).
func LogicalPositionFromPhysical(physical PhysicalPosition, scaleFactor float64) (LogicalPosition, error) {
	return physical.ToLogicalF64(scaleFactor)
}

// LogicalPositionFromPhysicalF64 is LogicalPosition<f64>::from_physical(PhysicalPosition<f64>, scaleFactor).
func LogicalPositionFromPhysicalF64(physical PhysicalPositionF64, scaleFactor float64) (LogicalPosition, error) {
	return physical.ToLogicalF64(scaleFactor)
}

// PhysicalPosition is dpi::PhysicalPosition<i32>.
type PhysicalPosition struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

// PhysicalPositionU32 is dpi::PhysicalPosition<u32>.
type PhysicalPositionU32 struct {
	X uint32 `json:"x"`
	Y uint32 `json:"y"`
}

// PhysicalPositionF32 is dpi::PhysicalPosition<f32>.
type PhysicalPositionF32 struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

// PhysicalPositionF64 is dpi::PhysicalPosition<f64>.
type PhysicalPositionF64 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// ToLogicalF64 is PhysicalPosition<i32>::to_logical::<f64>.
func (p PhysicalPosition) ToLogicalF64(scaleFactor float64) (LogicalPosition, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalPosition{}, err
	}
	return LogicalPosition{X: float64(p.X) / scaleFactor, Y: float64(p.Y) / scaleFactor}, nil
}

// ToLogicalF32 is PhysicalPosition<i32>::to_logical::<f32>.
func (p PhysicalPosition) ToLogicalF32(scaleFactor float64) (LogicalPositionF32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalPositionF32{}, err
	}
	return LogicalPositionF32{
		X: PixelF32(float64(p.X) / scaleFactor),
		Y: PixelF32(float64(p.Y) / scaleFactor),
	}, nil
}

// ToLogicalI32 is PhysicalPosition<i32>::to_logical::<i32>.
func (p PhysicalPosition) ToLogicalI32(scaleFactor float64) (LogicalPositionI32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalPositionI32{}, err
	}
	return LogicalPositionI32{
		X: PixelI32(float64(p.X) / scaleFactor),
		Y: PixelI32(float64(p.Y) / scaleFactor),
	}, nil
}

// ToLogicalU32 is PhysicalPosition<i32>::to_logical::<u32>.
func (p PhysicalPosition) ToLogicalU32(scaleFactor float64) (LogicalPositionU32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalPositionU32{}, err
	}
	return LogicalPositionU32{
		X: PixelU32(float64(p.X) / scaleFactor),
		Y: PixelU32(float64(p.Y) / scaleFactor),
	}, nil
}

// ToPhysical* on PhysicalPosition do not validate scaleFactor, matching dpi::Position::to_physical.
func (p PhysicalPosition) ToPhysicalI32(float64) (PhysicalPosition, error) {
	return p, nil
}
func (p PhysicalPosition) ToPhysicalU32(float64) (PhysicalPositionU32, error) {
	return p.CastU32(), nil
}
func (p PhysicalPosition) ToPhysicalF32(float64) (PhysicalPositionF32, error) {
	return p.CastF32(), nil
}
func (p PhysicalPosition) ToPhysicalF64(float64) (PhysicalPositionF64, error) {
	return p.CastF64(), nil
}

func (p PhysicalPosition) CastU32() PhysicalPositionU32 {
	return PhysicalPositionU32{X: PixelU32(float64(p.X)), Y: PixelU32(float64(p.Y))}
}
func (p PhysicalPosition) CastF32() PhysicalPositionF32 {
	return PhysicalPositionF32{X: PixelF32(float64(p.X)), Y: PixelF32(float64(p.Y))}
}
func (p PhysicalPosition) CastF64() PhysicalPositionF64 {
	return PhysicalPositionF64{X: float64(p.X), Y: float64(p.Y)}
}

func (PhysicalPosition) isPosition() {}

// ToLogicalF64 is PhysicalPosition<f64>::to_logical::<f64>.
func (p PhysicalPositionF64) ToLogicalF64(scaleFactor float64) (LogicalPosition, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalPosition{}, err
	}
	return LogicalPosition{X: p.X / scaleFactor, Y: p.Y / scaleFactor}, nil
}

// ToLogicalF32 is PhysicalPosition<f64>::to_logical::<f32>.
func (p PhysicalPositionF64) ToLogicalF32(scaleFactor float64) (LogicalPositionF32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalPositionF32{}, err
	}
	return LogicalPositionF32{X: PixelF32(p.X / scaleFactor), Y: PixelF32(p.Y / scaleFactor)}, nil
}

// ToLogicalI32 is PhysicalPosition<f64>::to_logical::<i32>.
func (p PhysicalPositionF64) ToLogicalI32(scaleFactor float64) (LogicalPositionI32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalPositionI32{}, err
	}
	return LogicalPositionI32{X: PixelI32(p.X / scaleFactor), Y: PixelI32(p.Y / scaleFactor)}, nil
}

// CastI32 is PhysicalPosition<f64>::cast::<i32>.
func (p PhysicalPositionF64) CastI32() PhysicalPosition {
	return PhysicalPosition{X: PixelI32(p.X), Y: PixelI32(p.Y)}
}

// PhysicalPositionFromLogical is PhysicalPosition<i32>::from_logical(LogicalPosition<f64>, scaleFactor).
func PhysicalPositionFromLogical(logical LogicalPosition, scaleFactor float64) (PhysicalPosition, error) {
	return logical.ToPhysicalI32(scaleFactor)
}

// PhysicalPositionF64FromLogical is PhysicalPosition<f64>::from_logical(LogicalPosition<f64>, scaleFactor).
func PhysicalPositionF64FromLogical(logical LogicalPosition, scaleFactor float64) (PhysicalPositionF64, error) {
	return logical.ToPhysicalF64(scaleFactor)
}

// Position is the dpi::Position enum: PhysicalPosition or LogicalPosition.
type Position interface {
	isPosition()
	ToPhysicalI32(scaleFactor float64) (PhysicalPosition, error)
	ToPhysicalU32(scaleFactor float64) (PhysicalPositionU32, error)
	ToPhysicalF32(scaleFactor float64) (PhysicalPositionF32, error)
	ToPhysicalF64(scaleFactor float64) (PhysicalPositionF64, error)
	ToLogicalF64(scaleFactor float64) (LogicalPosition, error)
	ToLogicalF32(scaleFactor float64) (LogicalPositionF32, error)
	ToLogicalI32(scaleFactor float64) (LogicalPositionI32, error)
	ToLogicalU32(scaleFactor float64) (LogicalPositionU32, error)
}

// ---------------------------------------------------------------------------
// LogicalSize / PhysicalSize / Size
// ---------------------------------------------------------------------------

// LogicalSize is dpi::LogicalSize<f64>.
type LogicalSize struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// LogicalSizeF32 is dpi::LogicalSize<f32>.
type LogicalSizeF32 struct {
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

// LogicalSizeI32 is dpi::LogicalSize<i32>.
type LogicalSizeI32 struct {
	Width  int32 `json:"width"`
	Height int32 `json:"height"`
}

// LogicalSizeU32 is dpi::LogicalSize<u32>.
type LogicalSizeU32 struct {
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

// ToPhysicalU32 is LogicalSize<f64>::to_physical::<u32>.
func (s LogicalSize) ToPhysicalU32(scaleFactor float64) (PhysicalSize, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalSize{}, err
	}
	return PhysicalSize{
		Width:  PixelU32(s.Width * scaleFactor),
		Height: PixelU32(s.Height * scaleFactor),
	}, nil
}

// ToPhysicalI32 is LogicalSize<f64>::to_physical::<i32>.
func (s LogicalSize) ToPhysicalI32(scaleFactor float64) (PhysicalSizeI32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalSizeI32{}, err
	}
	return PhysicalSizeI32{
		Width:  PixelI32(s.Width * scaleFactor),
		Height: PixelI32(s.Height * scaleFactor),
	}, nil
}

// ToPhysicalF32 is LogicalSize<f64>::to_physical::<f32>.
func (s LogicalSize) ToPhysicalF32(scaleFactor float64) (PhysicalSizeF32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalSizeF32{}, err
	}
	return PhysicalSizeF32{
		Width:  PixelF32(s.Width * scaleFactor),
		Height: PixelF32(s.Height * scaleFactor),
	}, nil
}

// ToPhysicalF64 is LogicalSize<f64>::to_physical::<f64>.
func (s LogicalSize) ToPhysicalF64(scaleFactor float64) (PhysicalSizeF64, error) {
	if err := checkScale(scaleFactor); err != nil {
		return PhysicalSizeF64{}, err
	}
	return PhysicalSizeF64{
		Width:  s.Width * scaleFactor,
		Height: s.Height * scaleFactor,
	}, nil
}

// ToLogical* on LogicalSize do not validate scaleFactor, matching dpi::Size::to_logical.
func (s LogicalSize) ToLogicalF64(float64) (LogicalSize, error) {
	return s, nil
}
func (s LogicalSize) ToLogicalF32(float64) (LogicalSizeF32, error) {
	return s.CastF32(), nil
}
func (s LogicalSize) ToLogicalI32(float64) (LogicalSizeI32, error) {
	return s.CastI32(), nil
}
func (s LogicalSize) ToLogicalU32(float64) (LogicalSizeU32, error) {
	return s.CastU32(), nil
}

func (s LogicalSize) CastF32() LogicalSizeF32 {
	return LogicalSizeF32{Width: PixelF32(s.Width), Height: PixelF32(s.Height)}
}
func (s LogicalSize) CastI32() LogicalSizeI32 {
	return LogicalSizeI32{Width: PixelI32(s.Width), Height: PixelI32(s.Height)}
}
func (s LogicalSize) CastU32() LogicalSizeU32 {
	return LogicalSizeU32{Width: PixelU32(s.Width), Height: PixelU32(s.Height)}
}

func (LogicalSize) isSize() {}

// LogicalSizeFromPhysical is LogicalSize<f64>::from_physical(PhysicalSize<u32>, scaleFactor).
func LogicalSizeFromPhysical(physical PhysicalSize, scaleFactor float64) (LogicalSize, error) {
	return physical.ToLogicalF64(scaleFactor)
}

// LogicalSizeFromPhysicalF64 is LogicalSize<f64>::from_physical(PhysicalSize<f64>, scaleFactor).
func LogicalSizeFromPhysicalF64(physical PhysicalSizeF64, scaleFactor float64) (LogicalSize, error) {
	return physical.ToLogicalF64(scaleFactor)
}

// PhysicalSize is dpi::PhysicalSize<u32>.
type PhysicalSize struct {
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

// PhysicalSizeI32 is dpi::PhysicalSize<i32>.
type PhysicalSizeI32 struct {
	Width  int32 `json:"width"`
	Height int32 `json:"height"`
}

// CastU32 is PhysicalSize<i32>::cast::<u32> (also matching From<PhysicalSize<i32>>
// for Size, used at wry webview2/mod.rs:1657).
func (s PhysicalSizeI32) CastU32() PhysicalSize {
	return PhysicalSize{Width: PixelU32(float64(s.Width)), Height: PixelU32(float64(s.Height))}
}

// PhysicalSizeF32 is dpi::PhysicalSize<f32>.
type PhysicalSizeF32 struct {
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

// PhysicalSizeF64 is dpi::PhysicalSize<f64>.
type PhysicalSizeF64 struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// ToLogicalF64 is PhysicalSize<u32>::to_logical::<f64>.
func (s PhysicalSize) ToLogicalF64(scaleFactor float64) (LogicalSize, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalSize{}, err
	}
	return LogicalSize{
		Width:  float64(s.Width) / scaleFactor,
		Height: float64(s.Height) / scaleFactor,
	}, nil
}

// ToLogicalF32 is PhysicalSize<u32>::to_logical::<f32>.
func (s PhysicalSize) ToLogicalF32(scaleFactor float64) (LogicalSizeF32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalSizeF32{}, err
	}
	return LogicalSizeF32{
		Width:  PixelF32(float64(s.Width) / scaleFactor),
		Height: PixelF32(float64(s.Height) / scaleFactor),
	}, nil
}

// ToLogicalI32 is PhysicalSize<u32>::to_logical::<i32>.
func (s PhysicalSize) ToLogicalI32(scaleFactor float64) (LogicalSizeI32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalSizeI32{}, err
	}
	return LogicalSizeI32{
		Width:  PixelI32(float64(s.Width) / scaleFactor),
		Height: PixelI32(float64(s.Height) / scaleFactor),
	}, nil
}

// ToLogicalU32 is PhysicalSize<u32>::to_logical::<u32>.
func (s PhysicalSize) ToLogicalU32(scaleFactor float64) (LogicalSizeU32, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalSizeU32{}, err
	}
	return LogicalSizeU32{
		Width:  PixelU32(float64(s.Width) / scaleFactor),
		Height: PixelU32(float64(s.Height) / scaleFactor),
	}, nil
}

// ToPhysical* on PhysicalSize do not validate scaleFactor, matching dpi::Size::to_physical.
func (s PhysicalSize) ToPhysicalU32(float64) (PhysicalSize, error) {
	return s, nil
}
func (s PhysicalSize) ToPhysicalI32(float64) (PhysicalSizeI32, error) {
	return s.CastI32(), nil
}
func (s PhysicalSize) ToPhysicalF32(float64) (PhysicalSizeF32, error) {
	return s.CastF32(), nil
}
func (s PhysicalSize) ToPhysicalF64(float64) (PhysicalSizeF64, error) {
	return s.CastF64(), nil
}

func (s PhysicalSize) CastI32() PhysicalSizeI32 {
	return PhysicalSizeI32{Width: PixelI32(float64(s.Width)), Height: PixelI32(float64(s.Height))}
}
func (s PhysicalSize) CastF32() PhysicalSizeF32 {
	return PhysicalSizeF32{Width: PixelF32(float64(s.Width)), Height: PixelF32(float64(s.Height))}
}
func (s PhysicalSize) CastF64() PhysicalSizeF64 {
	return PhysicalSizeF64{Width: float64(s.Width), Height: float64(s.Height)}
}

func (PhysicalSize) isSize() {}

// ToLogicalF64 is PhysicalSize<f64>::to_logical::<f64>.
func (s PhysicalSizeF64) ToLogicalF64(scaleFactor float64) (LogicalSize, error) {
	if err := checkScale(scaleFactor); err != nil {
		return LogicalSize{}, err
	}
	return LogicalSize{Width: s.Width / scaleFactor, Height: s.Height / scaleFactor}, nil
}

// PhysicalSizeFromLogical is PhysicalSize<u32>::from_logical(LogicalSize<f64>, scaleFactor).
func PhysicalSizeFromLogical(logical LogicalSize, scaleFactor float64) (PhysicalSize, error) {
	return logical.ToPhysicalU32(scaleFactor)
}

// PhysicalSizeI32FromLogical is PhysicalSize<i32>::from_logical(LogicalSize<f64>, scaleFactor).
func PhysicalSizeI32FromLogical(logical LogicalSize, scaleFactor float64) (PhysicalSizeI32, error) {
	return logical.ToPhysicalI32(scaleFactor)
}

// PhysicalSizeF64FromLogical is PhysicalSize<f64>::from_logical(LogicalSize<f64>, scaleFactor).
func PhysicalSizeF64FromLogical(logical LogicalSize, scaleFactor float64) (PhysicalSizeF64, error) {
	return logical.ToPhysicalF64(scaleFactor)
}

// Size is the dpi::Size enum: PhysicalSize or LogicalSize.
type Size interface {
	isSize()
	ToLogicalF64(scaleFactor float64) (LogicalSize, error)
	ToLogicalF32(scaleFactor float64) (LogicalSizeF32, error)
	ToLogicalI32(scaleFactor float64) (LogicalSizeI32, error)
	ToLogicalU32(scaleFactor float64) (LogicalSizeU32, error)
	ToPhysicalU32(scaleFactor float64) (PhysicalSize, error)
	ToPhysicalI32(scaleFactor float64) (PhysicalSizeI32, error)
	ToPhysicalF32(scaleFactor float64) (PhysicalSizeF32, error)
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

	return PhysicalSize{Width: PixelU32(width), Height: PixelU32(height)}, nil
}

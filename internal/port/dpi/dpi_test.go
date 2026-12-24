// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Upstream tests carried over from dpi 0.1.2, src/lib.rs:
// - test_pixel_int_u8, test_pixel_int_u16, test_pixel_int_u32,
//   test_pixel_int_i8, test_pixel_int_i16
// - test_pixel_float_f32, test_pixel_float_f64
// - test_validate_scale_factor
// - test_logical_unity
// - test_physical_unit
// - test_logical_position
// - test_physical_position
// - test_logical_size
// - test_physical_size
// - test_size
// - test_position
//
// Rust trait compile checks (ensure_attrs_do_not_panic, ensure_copy_trait,
// ensure_partial_eq_trait) are not applicable in Go.

package dpi

import (
	"encoding/json"
	"math"
	"testing"
)

// Upstream derives serde with the names of the fields.
func TestJSON(t *testing.T) {
	for _, tc := range []struct {
		v    any
		want string
	}{
		{[]any{LogicalPosition{1.5, -2}, LogicalPositionF32{1, 2}, LogicalPositionI32{1, 2}, LogicalPositionU32{1, 2}}, `[{"x":1.5,"y":-2},{"x":1,"y":2},{"x":1,"y":2},{"x":1,"y":2}]`},
		{[]any{PhysicalPosition{1, -2}, PhysicalPositionU32{1, 2}, PhysicalPositionF32{1, 2}, PhysicalPositionF64{1.5, 2}}, `[{"x":1,"y":-2},{"x":1,"y":2},{"x":1,"y":2},{"x":1.5,"y":2}]`},
		{[]any{LogicalSize{1.5, 2}, LogicalSizeF32{1, 2}, LogicalSizeI32{1, 2}, LogicalSizeU32{1, 2}}, `[{"width":1.5,"height":2},{"width":1,"height":2},{"width":1,"height":2},{"width":1,"height":2}]`},
		{[]any{PhysicalSize{1, 2}, PhysicalSizeI32{1, 2}, PhysicalSizeF32{1, 2}, PhysicalSizeF64{1.5, 2}}, `[{"width":1,"height":2},{"width":1,"height":2},{"width":1,"height":2},{"width":1.5,"height":2}]`},
	} {
		if got, err := json.Marshal(tc.v); err != nil || string(got) != tc.want {
			t.Errorf("%s, %v, want %s", got, err, tc.want)
		}
	}
}

func assertApproxEq(t *testing.T, a, b float64) {
	t.Helper()
	if math.Abs(a-b) >= 0.001 {
		t.Errorf("%v is not approximately equal to %v", a, b)
	}
}

func TestPixelIntImpls(t *testing.T) {
	// Also tests half-away-from-zero (2.5 -> 3, -2.5 -> -3) to catch round-half-to-even.
	for _, tc := range []struct {
		in  float64
		u8  uint8
		u16 uint16
		u32 uint32
		i8  int8
		i16 int16
		i32 int32
	}{
		{37.0, 37, 37, 37, 37, 37, 37},
		{37.4, 37, 37, 37, 37, 37, 37},
		{37.5, 38, 38, 38, 38, 38, 38},
		{37.9, 38, 38, 38, 38, 38, 38},
		{2.5, 3, 3, 3, 3, 3, 3},
		{-2.5, 0, 0, 0, -3, -3, -3},
		{math.NaN(), 0, 0, 0, 0, 0, 0},
		{math.Inf(1), math.MaxUint8, math.MaxUint16, math.MaxUint32, math.MaxInt8, math.MaxInt16, math.MaxInt32},
		{math.Inf(-1), 0, 0, 0, math.MinInt8, math.MinInt16, math.MinInt32},
		{-math.MaxFloat64, 0, 0, 0, math.MinInt8, math.MinInt16, math.MinInt32},
		{math.MaxFloat64, math.MaxUint8, math.MaxUint16, math.MaxUint32, math.MaxInt8, math.MaxInt16, math.MaxInt32},
	} {
		if g := PixelU8(tc.in); g != tc.u8 {
			t.Errorf("PixelU8(%v) = %d, want %d", tc.in, g, tc.u8)
		}
		if g := PixelU16(tc.in); g != tc.u16 {
			t.Errorf("PixelU16(%v) = %d, want %d", tc.in, g, tc.u16)
		}
		if g := PixelU32(tc.in); g != tc.u32 {
			t.Errorf("PixelU32(%v) = %d, want %d", tc.in, g, tc.u32)
		}
		if g := PixelI8(tc.in); g != tc.i8 {
			t.Errorf("PixelI8(%v) = %d, want %d", tc.in, g, tc.i8)
		}
		if g := PixelI16(tc.in); g != tc.i16 {
			t.Errorf("PixelI16(%v) = %d, want %d", tc.in, g, tc.i16)
		}
		if g := PixelI32(tc.in); g != tc.i32 {
			t.Errorf("PixelI32(%v) = %d, want %d", tc.in, g, tc.i32)
		}
	}
}

func TestPixelFloatImpls(t *testing.T) {
	for _, v := range []float64{37.0, 37.4, 37.5, 37.9} {
		assertApproxEq(t, float64(PixelF32(v)), v)
		assertApproxEq(t, PixelF64(v), v)
	}
}

func TestValidateScaleFactor(t *testing.T) {
	for _, s := range []float64{1.0, 2.0, 3.0, 1.5, 0.5} {
		if !ValidateScaleFactor(s) {
			t.Errorf("ValidateScaleFactor(%v) = false, want true", s)
		}
	}
	for _, s := range []float64{0.0, -1.0, math.Inf(1), math.NaN(), math.Inf(-1)} {
		if ValidateScaleFactor(s) {
			t.Errorf("ValidateScaleFactor(%v) = true, want false", s)
		}
	}
}

func TestLogicalUnity(t *testing.T) {
	logUnit := LogicalUnit{Value: 1.0}
	if got, err := logUnit.ToPhysicalU32(1.0); err != nil || got != (PhysicalUnitU32{1}) {
		t.Errorf("ToPhysicalU32(1.0) = (%+v, %v)", got, err)
	}
	if got, err := logUnit.ToPhysicalU32(2.0); err != nil || got != (PhysicalUnitU32{2}) {
		t.Errorf("ToPhysicalU32(2.0) = (%+v, %v)", got, err)
	}
	if got := logUnit.CastU32(); got != (LogicalUnitU32{1}) {
		t.Errorf("CastU32 = %+v", got)
	}
	if got, err := LogicalUnitFromPhysicalF64(PhysicalUnitF64{1.0}, 1.0); err != nil || got != logUnit {
		t.Errorf("LogicalUnitFromPhysicalF64(1, 1) = (%+v, %v)", got, err)
	}
	if got, err := LogicalUnitFromPhysicalF64(PhysicalUnitF64{2.0}, 2.0); err != nil || got != logUnit {
		t.Errorf("LogicalUnitFromPhysicalF64(2, 2) = (%+v, %v)", got, err)
	}
	if LogicalUnitMin().Value != -math.MaxFloat64 || LogicalUnitMax().Value != math.MaxFloat64 || LogicalUnitZero().Value != 0 {
		t.Error("LogicalUnit constants mismatch")
	}
	if PhysicalUnitMin().Value != -math.MaxFloat64 || PhysicalUnitMax().Value != math.MaxFloat64 || PhysicalUnitZero().Value != 0 {
		t.Error("PhysicalUnit constants mismatch")
	}
	if got, err := PixelUnitMax().ToLogicalF64(0); err != nil || got != LogicalUnitMax() {
		t.Errorf("PixelUnitMax().ToLogicalF64(0) = (%+v, %v)", got, err)
	}
	if got, err := PixelUnitZero().ToLogicalF64(0); err != nil || got != LogicalUnitZero() {
		t.Errorf("PixelUnitZero().ToLogicalF64(0) = (%+v, %v)", got, err)
	}
	if _, err := logUnit.ToPhysicalF64(0); err == nil {
		t.Error("expected error for scale factor 0")
	}
	// Identity branches on PixelUnit do not validate scale factor.
	if got, err := PixelUnitMin().ToLogicalF64(0); err != nil || got != LogicalUnitMin() {
		t.Errorf("PixelUnitMin().ToLogicalF64(0) = (%+v, %v)", got, err)
	}
	if got, err := (PhysicalPixelUnit{Unit: PhysicalUnit{-5}}).ToPhysicalU32(0); err != nil || got != (PhysicalUnitU32{0}) {
		t.Errorf("PhysicalPixelUnit(-5).ToPhysicalU32(0) = (%+v, %v)", got, err)
	}
}

func TestPhysicalUnit(t *testing.T) {
	if got, err := PhysicalUnitFromLogical(LogicalUnit{1.0}, 1.0); err != nil || got != (PhysicalUnit{1}) {
		t.Errorf("from_logical(1, 1) = (%+v, %v)", got, err)
	}
	if got, err := PhysicalUnitFromLogical(LogicalUnit{2.0}, 0.5); err != nil || got != (PhysicalUnit{1}) {
		t.Errorf("from_logical(2, 0.5) = (%+v, %v)", got, err)
	}
	if got, err := (PhysicalUnit{3}).ToLogicalF64(2.0); err != nil || got != (LogicalUnit{1.5}) {
		t.Errorf("PhysicalUnit(3).ToLogicalF64(2.0) = (%+v, %v)", got, err)
	}
	if got, err := (PhysicalUnit{3}).ToLogicalF32(2.0); err != nil || got != (LogicalUnitF32{1.5}) {
		t.Errorf("PhysicalUnit(3).ToLogicalF32(2.0) = (%+v, %v)", got, err)
	}
	if got, err := (PhysicalUnit{3}).ToLogicalI32(2.0); err != nil || got != (LogicalUnitI32{2}) {
		t.Errorf("PhysicalUnit(3).ToLogicalI32(2.0) = (%+v, %v)", got, err)
	}
	if got, err := (PhysicalUnit{-3}).ToLogicalU32(2.0); err != nil || got != (LogicalUnitU32{0}) {
		t.Errorf("PhysicalUnit(-3).ToLogicalU32(2.0) = (%+v, %v)", got, err)
	}
	if _, err := (PhysicalUnit{1}).ToLogicalF64(-1); err == nil {
		t.Error("expected error for negative scale factor")
	}
}

func TestLogicalPosition(t *testing.T) {
	logPos := LogicalPosition{X: 1.0, Y: 2.0}
	if got, err := logPos.ToPhysicalU32(1.0); err != nil || got != (PhysicalPositionU32{1, 2}) {
		t.Errorf("ToPhysicalU32(1.0) = (%+v, %v)", got, err)
	}
	if got, err := logPos.ToPhysicalU32(2.0); err != nil || got != (PhysicalPositionU32{2, 4}) {
		t.Errorf("ToPhysicalU32(2.0) = (%+v, %v)", got, err)
	}
	if got, err := (LogicalPosition{X: 1.25, Y: 2.75}).ToPhysicalF64(2.0); err != nil || got != (PhysicalPositionF64{2.5, 5.5}) {
		t.Errorf("ToPhysicalF64(2.0) = (%+v, %v)", got, err)
	}
	if got := logPos.CastU32(); got != (LogicalPositionU32{1, 2}) {
		t.Errorf("CastU32 = %+v", got)
	}
	if got, err := LogicalPositionFromPhysicalF64(PhysicalPositionF64{1.0, 2.0}, 1.0); err != nil || got != logPos {
		t.Errorf("from_physical(1,2 @ 1.0) = (%+v, %v)", got, err)
	}
	if got, err := LogicalPositionFromPhysicalF64(PhysicalPositionF64{2.0, 4.0}, 2.0); err != nil || got != logPos {
		t.Errorf("from_physical(2,4 @ 2.0) = (%+v, %v)", got, err)
	}
}

func TestPhysicalPosition(t *testing.T) {
	if got, err := PhysicalPositionFromLogical(LogicalPosition{1.0, 2.0}, 1.0); err != nil || got != (PhysicalPosition{1, 2}) {
		t.Errorf("from_logical(1,2 @ 1.0) = (%+v, %v)", got, err)
	}
	if got, err := PhysicalPositionFromLogical(LogicalPosition{2.0, 4.0}, 0.5); err != nil || got != (PhysicalPosition{1, 2}) {
		t.Errorf("from_logical(2,4 @ 0.5) = (%+v, %v)", got, err)
	}
	if got, err := (PhysicalPosition{3, -5}).ToLogicalF64(2.0); err != nil || got != (LogicalPosition{1.5, -2.5}) {
		t.Errorf("PhysicalPosition.ToLogicalF64(2.0) = (%+v, %v)", got, err)
	}
	if got, err := (PhysicalPosition{3, 5}).ToLogicalI32(2.0); err != nil || got != (LogicalPositionI32{2, 3}) {
		t.Errorf("PhysicalPosition.ToLogicalI32(2.0) = (%+v, %v)", got, err)
	}
	if got, err := (PhysicalPositionF64{2.5, 5.5}).ToLogicalF64(2.0); err != nil || got != (LogicalPosition{1.25, 2.75}) {
		t.Errorf("PhysicalPositionF64.ToLogicalF64(2.0) = (%+v, %v)", got, err)
	}
	if got, err := PhysicalPositionF64FromLogical(LogicalPosition{1.25, 2.75}, 2.0); err != nil || got != (PhysicalPositionF64{2.5, 5.5}) {
		t.Errorf("PhysicalPositionF64FromLogical = (%+v, %v)", got, err)
	}
}

func TestLogicalSize(t *testing.T) {
	logSize := LogicalSize{Width: 1.0, Height: 2.0}
	if got, err := logSize.ToPhysicalU32(1.0); err != nil || got != (PhysicalSize{1, 2}) {
		t.Errorf("ToPhysicalU32(1.0) = (%+v, %v)", got, err)
	}
	if got, err := logSize.ToPhysicalU32(2.0); err != nil || got != (PhysicalSize{2, 4}) {
		t.Errorf("ToPhysicalU32(2.0) = (%+v, %v)", got, err)
	}
	if got := logSize.CastU32(); got != (LogicalSizeU32{1, 2}) {
		t.Errorf("CastU32 = %+v", got)
	}
	if got, err := LogicalSizeFromPhysicalF64(PhysicalSizeF64{1.0, 2.0}, 1.0); err != nil || got != logSize {
		t.Errorf("from_physical(1,2 @ 1.0) = (%+v, %v)", got, err)
	}
	if got, err := LogicalSizeFromPhysicalF64(PhysicalSizeF64{2.0, 4.0}, 2.0); err != nil || got != logSize {
		t.Errorf("from_physical(2,4 @ 2.0) = (%+v, %v)", got, err)
	}
	// Exact case from review finding 2: logical (-1, 3e9) to i32 at scale 1.0.
	if got, err := (LogicalSize{Width: -1, Height: 3e9}).ToPhysicalI32(1.0); err != nil || got != (PhysicalSizeI32{-1, math.MaxInt32}) {
		t.Errorf("ToPhysicalI32(-1, 3e9) = (%+v, %v), want (-1, %d)", got, err, math.MaxInt32)
	}
}

func TestPhysicalSize(t *testing.T) {
	if got, err := PhysicalSizeFromLogical(LogicalSize{1.0, 2.0}, 1.0); err != nil || got != (PhysicalSize{1, 2}) {
		t.Errorf("from_logical(1,2 @ 1.0) = (%+v, %v)", got, err)
	}
	if got, err := PhysicalSizeFromLogical(LogicalSize{2.0, 4.0}, 0.5); err != nil || got != (PhysicalSize{1, 2}) {
		t.Errorf("from_logical(2,4 @ 0.5) = (%+v, %v)", got, err)
	}
	if got, err := PhysicalSizeI32FromLogical(LogicalSize{-1.5, 2.5}, 1.0); err != nil || got != (PhysicalSizeI32{-2, 3}) {
		t.Errorf("PhysicalSizeI32FromLogical(-1.5, 2.5) = (%+v, %v)", got, err)
	}
	if got := (PhysicalSizeI32{Width: -5, Height: 120}).CastU32(); got != (PhysicalSize{0, 120}) {
		t.Errorf("PhysicalSizeI32.CastU32(-5, 120) = %+v, want (0, 120)", got)
	}
	if got := (PhysicalSizeI32{Width: 120, Height: -5}).CastU32(); got != (PhysicalSize{120, 0}) {
		t.Errorf("PhysicalSizeI32.CastU32(120, -5) = %+v, want (120, 0)", got)
	}
	if got, err := (PhysicalSize{3, 5}).ToLogicalF32(2.0); err != nil || got != (LogicalSizeF32{1.5, 2.5}) {
		t.Errorf("PhysicalSize.ToLogicalF32(2.0) = (%+v, %v)", got, err)
	}
	if got, err := (PhysicalSize{3, 5}).ToLogicalI32(2.0); err != nil || got != (LogicalSizeI32{2, 3}) {
		t.Errorf("PhysicalSize.ToLogicalI32(2.0) = (%+v, %v)", got, err)
	}
}

func TestSize(t *testing.T) {
	var p Size = PhysicalSize{1, 2}
	var l Size = LogicalSize{1.0, 2.0}
	if got, err := p.ToLogicalF64(1.0); err != nil || got != (LogicalSize{1.0, 2.0}) {
		t.Errorf("p.ToLogicalF64(1.0) = (%+v, %v)", got, err)
	}
	if got, err := p.ToLogicalF64(2.0); err != nil || got != (LogicalSize{0.5, 1.0}) {
		t.Errorf("p.ToLogicalF64(2.0) = (%+v, %v)", got, err)
	}
	if got, err := l.ToLogicalF64(0); err != nil || got != (LogicalSize{1.0, 2.0}) {
		t.Errorf("l.ToLogicalF64(0) = (%+v, %v)", got, err)
	}
	if got, err := p.ToPhysicalU32(0); err != nil || got != (PhysicalSize{1, 2}) {
		t.Errorf("p.ToPhysicalU32(0) = (%+v, %v)", got, err)
	}
	if got, err := l.ToPhysicalU32(1.0); err != nil || got != (PhysicalSize{1, 2}) {
		t.Errorf("l.ToPhysicalU32(1.0) = (%+v, %v)", got, err)
	}
	if got, err := l.ToPhysicalU32(2.0); err != nil || got != (PhysicalSize{2, 4}) {
		t.Errorf("l.ToPhysicalU32(2.0) = (%+v, %v)", got, err)
	}

	small := PhysicalSize{1, 2}
	medium := LogicalSize{3, 4}
	mediumPhys := PhysicalSize{3, 4}
	large := PhysicalSize{5, 6}
	for _, tc := range []struct {
		name         string
		in, min, max Size
		want         Size
	}{
		{"medium in [small, large]", medium, small, large, mediumPhys},
		{"small clamped to medium", small, medium, large, mediumPhys},
		{"large clamped to medium", large, small, medium, mediumPhys},
		{"fractional below half rounds down", LogicalSize{10.4, 20.6}, PhysicalSize{0, 0}, PhysicalSize{100, 100}, PhysicalSize{10, 21}},
		{"fractional exact half rounds away from zero", LogicalSize{2.5, 3.5}, PhysicalSize{0, 0}, PhysicalSize{100, 100}, PhysicalSize{3, 4}},
		{"fractional min bound not rounded before compare", LogicalSize{10.2, 20.2}, LogicalSize{10.4, 20.4}, LogicalSize{30.0, 30.0}, PhysicalSize{10, 20}},
		{"fractional min bound >= .5 rounds up", LogicalSize{10.2, 20.2}, LogicalSize{10.6, 20.6}, LogicalSize{30.0, 30.0}, PhysicalSize{11, 21}},
		// Kills `if x > max` mutated to `if x >= max+1` (report-pr143-26802d2 B1).
		{"value less than one above max clamps to max", LogicalSize{100.7, 100.7}, PhysicalSize{0, 0}, PhysicalSize{100, 100}, PhysicalSize{100, 100}},
	} {
		got, err := SizeClamp(tc.in, tc.min, tc.max, 1.0)
		if err != nil || got != tc.want {
			t.Errorf("%s: got (%+v, %v), want (%+v, nil)", tc.name, got, err, tc.want)
		}
	}
	if _, err := SizeClamp(medium, large, small, 1.0); err == nil {
		t.Error("expected error when min > max")
	}
	if _, err := SizeClamp(medium, LogicalSize{math.NaN(), 0}, large, 1.0); err == nil {
		t.Error("expected error when min is NaN")
	}
}

func TestPosition(t *testing.T) {
	var p Position = PhysicalPosition{1, 2}
	var l Position = LogicalPosition{1.0, 2.0}
	if got, err := p.ToLogicalF64(1.0); err != nil || got != (LogicalPosition{1.0, 2.0}) {
		t.Errorf("p.ToLogicalF64(1.0) = (%+v, %v)", got, err)
	}
	if got, err := p.ToLogicalF64(2.0); err != nil || got != (LogicalPosition{0.5, 1.0}) {
		t.Errorf("p.ToLogicalF64(2.0) = (%+v, %v)", got, err)
	}
	if got, err := l.ToLogicalF64(0); err != nil || got != (LogicalPosition{1.0, 2.0}) {
		t.Errorf("l.ToLogicalF64(0) = (%+v, %v)", got, err)
	}
	if got, err := p.ToPhysicalI32(0); err != nil || got != (PhysicalPosition{1, 2}) {
		t.Errorf("p.ToPhysicalI32(0) = (%+v, %v)", got, err)
	}
	if got, err := l.ToPhysicalI32(1.0); err != nil || got != (PhysicalPosition{1, 2}) {
		t.Errorf("l.ToPhysicalI32(1.0) = (%+v, %v)", got, err)
	}
	if got, err := l.ToPhysicalI32(2.0); err != nil || got != (PhysicalPosition{2, 4}) {
		t.Errorf("l.ToPhysicalI32(2.0) = (%+v, %v)", got, err)
	}
	if got, err := l.ToPhysicalF64(1.5); err != nil || got != (PhysicalPositionF64{1.5, 3.0}) {
		t.Errorf("l.ToPhysicalF64(1.5) = (%+v, %v)", got, err)
	}
	if got, err := (Position(PhysicalPosition{1, 2})).ToLogicalF32(2.0); err != nil || got != (LogicalPositionF32{0.5, 1.0}) {
		t.Errorf("p.ToLogicalF32(2.0) = (%+v, %v)", got, err)
	}
}

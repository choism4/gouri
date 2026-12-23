// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"math"
	"testing"
)

// Carried over from dpi 0.1.2 src/lib.rs tests (test_validate_scale_factor,
// test_logical_unity, test_physical_unit, test_logical_size, test_physical_size,
// test_size) plus saturation/NaN/error edge cases.

func TestValidateScaleFactorCases(t *testing.T) {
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

func TestLogicalAndPhysicalUnit(t *testing.T) {
	logUnit := LogicalUnit{Value: 1.0}
	if got, err := logUnit.ToPhysicalU32(1.0); err != nil || got.Value != 1 {
		t.Fatalf("ToPhysicalU32(1.0) = (%+v, %v), want (1, nil)", got, err)
	}
	if got, err := logUnit.ToPhysicalU32(2.0); err != nil || got.Value != 2 {
		t.Fatalf("ToPhysicalU32(2.0) = (%+v, %v), want (2, nil)", got, err)
	}
	if got, err := (LogicalUnit{Value: 1.5}).ToPhysicalU32(1.0); err != nil || got.Value != 2 {
		t.Fatalf("rounding half away from zero: got (%+v, %v), want (2, nil)", got, err)
	}
	if got, err := (PhysicalUnit{Value: 1}).ToLogicalF64(1.0); err != nil || got.Value != 1.0 {
		t.Fatalf("PhysicalUnit.ToLogicalF64(1.0) = (%+v, %v), want (1.0, nil)", got, err)
	}
	if got, err := (PhysicalUnit{Value: 3}).ToLogicalF64(2.0); err != nil || got.Value != 1.5 {
		t.Fatalf("PhysicalUnit.ToLogicalF64(2.0) = (%+v, %v), want (1.5, nil)", got, err)
	}

	// Invalid scale factors
	if _, err := logUnit.ToPhysicalF64(0); err == nil {
		t.Error("expected error for scale factor 0")
	}
	if _, err := logUnit.ToPhysicalU32(math.NaN()); err == nil {
		t.Error("expected error for NaN scale factor")
	}
	if _, err := (PhysicalUnit{Value: 1}).ToLogicalF64(-1); err == nil {
		t.Error("expected error for negative scale factor")
	}

	// PixelUnit::MIN is -math.MaxFloat64 (Rust f64::MIN), MAX is math.MaxFloat64.
	if got, err := PixelUnitMin.ToLogicalF64(0); err != nil || got.Value != -math.MaxFloat64 {
		t.Errorf("Logical PixelUnitMin.ToLogicalF64(0) = (%+v, %v), want (-MaxFloat64, nil)", got, err)
	}
	if got, err := PixelUnitMax.ToLogicalF64(0); err != nil || got.Value != math.MaxFloat64 {
		t.Errorf("Logical PixelUnitMax.ToLogicalF64(0) = (%+v, %v), want (MaxFloat64, nil)", got, err)
	}
	if got, err := PixelUnitZero.ToLogicalF64(0); err != nil || got.Value != 0 {
		t.Errorf("Logical PixelUnitZero.ToLogicalF64(0) = (%+v, %v), want (0, nil)", got, err)
	}
	// PhysicalPixelUnit.ToPhysical* does not validate scale factor (matches dpi::PixelUnit).
	if got, err := (PhysicalPixelUnit{Unit: PhysicalUnit{Value: -5}}).ToPhysicalU32(0); err != nil || got.Value != 0 {
		t.Errorf("PhysicalPixelUnit(-5).ToPhysicalU32(0) = (%+v, %v), want (0, nil)", got, err)
	}
	if got, err := (PhysicalPixelUnit{Unit: PhysicalUnit{Value: 10}}).ToPhysicalF64(0); err != nil || got.Value != 10 {
		t.Errorf("PhysicalPixelUnit(10).ToPhysicalF64(0) = (%+v, %v), want (10, nil)", got, err)
	}
}

func TestPixelU32Saturation(t *testing.T) {
	cases := []struct {
		in   float64
		want uint32
	}{
		{0, 0},
		{-1.5, 0},
		{-math.MaxFloat64, 0},
		{math.NaN(), 0},
		{37.0, 37},
		{37.4, 37},
		{37.5, 38},
		{37.9, 38},
		{math.MaxUint32, math.MaxUint32},
		{float64(math.MaxUint32) + 100, math.MaxUint32},
		{math.MaxFloat64, math.MaxUint32},
		{math.Inf(1), math.MaxUint32},
		{math.Inf(-1), 0},
	}
	for _, tc := range cases {
		if got := pixelU32(tc.in); got != tc.want {
			t.Errorf("pixelU32(%v) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestSizeAndClamp(t *testing.T) {
	phys := PhysicalSize{Width: 1, Height: 2}
	log := LogicalSize{Width: 1.0, Height: 2.0}

	if got, err := phys.ToLogical(1.0); err != nil || got != (LogicalSize{1, 2}) {
		t.Errorf("phys.ToLogical(1.0) = (%+v, %v)", got, err)
	}
	if got, err := phys.ToLogical(2.0); err != nil || got != (LogicalSize{0.5, 1.0}) {
		t.Errorf("phys.ToLogical(2.0) = (%+v, %v)", got, err)
	}
	if got, err := log.ToLogical(0); err != nil || got != log {
		t.Errorf("log.ToLogical(0) = (%+v, %v)", got, err)
	}
	if got, err := phys.ToPhysical(0); err != nil || got != phys {
		t.Errorf("phys.ToPhysical(0) = (%+v, %v)", got, err)
	}
	if got, err := log.ToPhysical(2.0); err != nil || got != (PhysicalSize{2, 4}) {
		t.Errorf("log.ToPhysical(2.0) = (%+v, %v)", got, err)
	}
	if got, err := (PhysicalSizeF64{Width: 10, Height: 20}).ToLogical(2.0); err != nil || got != (LogicalSize{5, 10}) {
		t.Errorf("PhysicalSizeF64.ToLogical(2.0) = (%+v, %v)", got, err)
	}

	// Upstream dpi::tests::test_size clamp cases
	small := PhysicalSize{Width: 1, Height: 2}
	medium := LogicalSize{Width: 3, Height: 4}
	mediumPhys := PhysicalSize{Width: 3, Height: 4}
	large := PhysicalSize{Width: 5, Height: 6}

	for _, tc := range []struct {
		name string
		in   Size
		min  Size
		max  Size
		want Size
	}{
		{"medium in [small, large]", medium, small, large, mediumPhys},
		{"small clamped to medium", small, medium, large, mediumPhys},
		{"large clamped to medium", large, small, medium, mediumPhys},
	} {
		got, err := SizeClamp(tc.in, tc.min, tc.max, 1.0)
		if err != nil || got != tc.want {
			t.Errorf("%s: got (%+v, %v), want (%+v, nil)", tc.name, got, err, tc.want)
		}
	}

	// Invalid clamp bounds return error instead of panicking.
	if _, err := SizeClamp(medium, large, small, 1.0); err == nil {
		t.Error("expected error when min > max")
	}
	if _, err := SizeClamp(medium, LogicalSize{Width: math.NaN(), Height: 0}, large, 1.0); err == nil {
		t.Error("expected error when min is NaN")
	}
}

func TestExtractWidthHeight(t *testing.T) {
	w, h := extractWidthHeight(PhysicalSize{Width: 800, Height: 600})
	if wp, ok := w.(PhysicalPixelUnit); !ok || wp.Unit.Value != 800 {
		t.Errorf("physical width = %#v, want 800", w)
	}
	if hp, ok := h.(PhysicalPixelUnit); !ok || hp.Unit.Value != 600 {
		t.Errorf("physical height = %#v, want 600", h)
	}

	// u32 > MaxInt32 saturates to MaxInt32 (pixelI32).
	w, h = extractWidthHeight(PhysicalSize{Width: math.MaxUint32, Height: 10})
	if wp, ok := w.(PhysicalPixelUnit); !ok || wp.Unit.Value != math.MaxInt32 {
		t.Errorf("saturated physical width = %#v, want MaxInt32", w)
	}

	w, h = extractWidthHeight(LogicalSize{Width: 100.5, Height: 200.25})
	if wl, ok := w.(LogicalPixelUnit); !ok || wl.Unit.Value != 100.5 {
		t.Errorf("logical width = %#v, want 100.5", w)
	}
	if hl, ok := h.(LogicalPixelUnit); !ok || hl.Unit.Value != 200.25 {
		t.Errorf("logical height = %#v, want 200.25", h)
	}
}

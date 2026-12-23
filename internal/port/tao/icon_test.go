// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"errors"
	"math"
	"testing"
)

type fakePlatformIcon string

func (f fakePlatformIcon) String() string { return string(f) }

type fakeIconBackend struct {
	err BadIcon
}

func (b fakeIconBackend) IconFromRGBA(rgba []byte, width, height uint32) (PlatformIcon, BadIcon) {
	if b.err != nil {
		return nil, b.err
	}
	if _, err := newRgbaIconFromRGBA(rgba, width, height); err != nil {
		return nil, err
	}
	return fakePlatformIcon("ok"), nil
}

func TestPixelSize(t *testing.T) {
	if pixelSize != 4 {
		t.Fatalf("pixelSize = %d, want 4", pixelSize)
	}
}

func TestRgbaIconValidationAndOrder(t *testing.T) {
	// Valid 2x2 icon
	rgba := make([]byte, 2*2*4)
	icon, err := newRgbaIconFromRGBA(rgba, 2, 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if icon.width != 2 || icon.height != 2 || len(icon.rgba) != 16 {
		t.Fatalf("unexpected icon: %+v", icon)
	}

	// Zero dimension check runs before byte count check.
	_, err = newRgbaIconFromRGBA([]byte{1, 2, 3}, 0, 2)
	if got, want := err.Error(), "The specified dimensions (0x2) must be greater than zero."; got != want {
		t.Errorf("DimensionsZero = %q, want %q", got, want)
	}
	_, err = newRgbaIconFromRGBA(nil, 2, 0)
	if got, want := err.Error(), "The specified dimensions (2x0) must be greater than zero."; got != want {
		t.Errorf("DimensionsZero = %q, want %q", got, want)
	}

	// Byte count not divisible by 4.
	_, err = newRgbaIconFromRGBA([]byte{1, 2, 3}, 1, 1)
	if got, want := err.Error(), "The length of the `rgba` argument (3) isn't divisible by 4, making it impossible to interpret as 32bpp RGBA pixels."; got != want {
		t.Errorf("ByteCountNotDivisibleBy4 = %q, want %q", got, want)
	}

	// Dimensions vs pixel count mismatch.
	_, err = newRgbaIconFromRGBA(make([]byte, 8), 2, 2)
	if got, want := err.Error(), "The specified dimensions (2x2) don't match the number of pixels supplied by the `rgba` argument (2). For those dimensions, the expected pixel count is 4."; got != want {
		t.Errorf("DimensionsVsPixelCount = %q, want %q", got, want)
	}

	// NoIcon reuses validation.
	if _, err := newNoIconFromRGBA(rgba, 2, 2); err != nil {
		t.Errorf("newNoIconFromRGBA valid error: %v", err)
	}
	if _, err := newNoIconFromRGBA([]byte{1}, 1, 1); err == nil {
		t.Error("newNoIconFromRGBA expected error for invalid byte count")
	}

	// Overflow message matches upstream (only triggers on 32-bit platforms for u32*u32).
	ov := BadIconDimensionsMultiplyOverflow{Width: math.MaxUint32, Height: 2}
	if got, want := ov.Error(), "The specified dimensions multiplication has overflowed (4294967295x2)."; got != want {
		t.Errorf("DimensionsMultiplyOverflow = %q, want %q", got, want)
	}

	// OsError formatting and unwrap.
	base := errors.New("CreateIcon failed")
	osErr := BadIconOsError{Err: base}
	if got, want := osErr.Error(), "OS error when instantiating the icon: CreateIcon failed"; got != want {
		t.Errorf("BadIconOsError = %q, want %q", got, want)
	}
	if !errors.Is(osErr, base) {
		t.Error("errors.Is(BadIconOsError, base) = false, want true")
	}
}

func TestIconFromRGBA(t *testing.T) {
	icon, err := IconFromRGBA(fakeIconBackend{}, make([]byte, 4), 1, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := icon.String(); got != "ok" {
		t.Errorf("Icon.String() = %q, want ok", got)
	}
	if got := (Icon{}).String(); got != "<nil>" {
		t.Errorf("zero Icon.String() = %q, want <nil>", got)
	}

	wantErr := BadIconOsError{Err: errors.New("denied")}
	if _, err := IconFromRGBA(fakeIconBackend{err: wantErr}, make([]byte, 4), 1, 1); err != wantErr {
		t.Errorf("expected %v, got %v", wantErr, err)
	}
}

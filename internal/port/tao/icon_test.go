// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

type fakePlatformIcon struct {
	label      string
	closeCount int
}

func (f *fakePlatformIcon) String() string { return f.label }
func (f *fakePlatformIcon) Close()         { f.closeCount++ }

type fakeIconBackend struct {
	err    BadIcon
	mutate bool
	last   *fakePlatformIcon
}

func (b *fakeIconBackend) IconFromRGBA(rgba []byte, width, height uint32) (PlatformIcon, BadIcon) {
	if b.err != nil {
		return nil, b.err
	}
	if _, err := NewRgbaIconFromRGBA(rgba, width, height); err != nil {
		return nil, err
	}
	if b.mutate && len(rgba) >= 4 {
		// Simulate Windows in-place RGBA->BGRA swap.
		rgba[0], rgba[2] = rgba[2], rgba[0]
	}
	ic := &fakePlatformIcon{label: "ok"}
	b.last = ic
	return ic, nil
}

func TestPixelSize(t *testing.T) {
	if PixelSize != 4 {
		t.Fatalf("PixelSize = %d, want 4", PixelSize)
	}
}

func TestRgbaIconValidationOrderAndCopy(t *testing.T) {
	// Valid 2x2 icon
	rgba := []byte{10, 20, 30, 255, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	orig := append([]byte(nil), rgba...)
	icon, err := NewRgbaIconFromRGBA(rgba, 2, 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if icon.Width != 2 || icon.Height != 2 || !bytes.Equal(icon.RGBA, orig) {
		t.Fatalf("unexpected icon: %+v", icon)
	}
	// Mutating returned slice must not affect caller's buffer.
	icon.RGBA[0], icon.RGBA[2] = icon.RGBA[2], icon.RGBA[0]
	if !bytes.Equal(rgba, orig) {
		t.Fatalf("caller slice was mutated: got %v, want %v", rgba, orig)
	}

	// Zero dimension check runs before byte count check.
	_, err = NewRgbaIconFromRGBA([]byte{1, 2, 3}, 0, 2)
	if got, want := err.Error(), "The specified dimensions (0x2) must be greater than zero."; got != want {
		t.Errorf("DimensionsZero = %q, want %q", got, want)
	}
	_, err = NewRgbaIconFromRGBA(nil, 2, 0)
	if got, want := err.Error(), "The specified dimensions (2x0) must be greater than zero."; got != want {
		t.Errorf("DimensionsZero = %q, want %q", got, want)
	}

	// Byte count not divisible by 4.
	_, err = NewRgbaIconFromRGBA([]byte{1, 2, 3}, 1, 1)
	if got, want := err.Error(), "The length of the `rgba` argument (3) isn't divisible by 4, making it impossible to interpret as 32bpp RGBA pixels."; got != want {
		t.Errorf("ByteCountNotDivisibleBy4 = %q, want %q", got, want)
	}

	// Non-square 2x3 icon (kills width * width mutation).
	rectRGBA := make([]byte, 2*3*4)
	if _, err := NewRgbaIconFromRGBA(rectRGBA, 2, 3); err != nil {
		t.Errorf("valid 2x3 icon failed: %v", err)
	}
	if _, err := NewRgbaIconFromRGBA(make([]byte, 2*2*4), 2, 3); err == nil {
		t.Error("expected mismatch for 16 bytes on 2x3 icon")
	}

	// Dimensions vs pixel count mismatch.
	_, err = NewRgbaIconFromRGBA(make([]byte, 8), 2, 2)
	if got, want := err.Error(), "The specified dimensions (2x2) don't match the number of pixels supplied by the `rgba` argument (2). For those dimensions, the expected pixel count is 4."; got != want {
		t.Errorf("DimensionsVsPixelCount = %q, want %q", got, want)
	}

	// NoIcon reuses validation.
	if _, err := NewNoIconFromRGBA(rgba, 2, 2); err != nil {
		t.Errorf("NewNoIconFromRGBA valid error: %v", err)
	}
	if _, err := NewNoIconFromRGBA([]byte{1}, 1, 1); err == nil {
		t.Error("NewNoIconFromRGBA expected error for invalid byte count")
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

func TestIconFromRGBACopyAndClose(t *testing.T) {
	caller := []byte{1, 2, 3, 4}
	want := []byte{1, 2, 3, 4}
	backend := &fakeIconBackend{mutate: true}

	icon, err := IconFromRGBA(backend, caller, 1, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Equal(caller, want) {
		t.Errorf("IconFromRGBA mutated caller slice: got %v, want %v", caller, want)
	}
	if got := icon.String(); got != "ok" {
		t.Errorf("Icon.String() = %q, want ok", got)
	}
	if got := (Icon{}).String(); got != "<nil>" {
		t.Errorf("zero Icon.String() = %q, want <nil>", got)
	}
	icon2 := icon.Clone()
	icon.Close()
	if backend.last.closeCount != 0 {
		t.Fatalf("closing first Icon copy closed platform icon (closeCount=%d)", backend.last.closeCount)
	}
	// Closing the same handle twice must not release the other copy's ref.
	icon.Close()
	if backend.last.closeCount != 0 {
		t.Fatalf("double-closing first Icon copy closed platform icon (closeCount=%d)", backend.last.closeCount)
	}
	icon2.Close()
	if backend.last.closeCount != 1 {
		t.Errorf("expected platform icon closed exactly once, got %d", backend.last.closeCount)
	}

	wantErr := BadIconOsError{Err: errors.New("denied")}
	if _, err := IconFromRGBA(&fakeIconBackend{err: wantErr}, []byte{1, 2, 3, 4}, 1, 1); err != wantErr {
		t.Errorf("expected %v, got %v", wantErr, err)
	}
}

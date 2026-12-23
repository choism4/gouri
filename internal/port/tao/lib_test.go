// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"math"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
)

func TestDpiReexports(t *testing.T) {
	if got, err := PixelUnitMax().ToLogicalF64(1.0); err != nil || got.Value != math.MaxFloat64 {
		t.Fatalf("PixelUnitMax() = (%+v, %v), want MaxFloat64", got, err)
	}
	if got, err := PixelUnitMin().ToLogicalF64(1.0); err != nil || got.Value != -math.MaxFloat64 {
		t.Fatalf("PixelUnitMin() = (%+v, %v), want -MaxFloat64", got, err)
	}
	if got, err := PixelUnitZero().ToLogicalF64(1.0); err != nil || got.Value != 0 {
		t.Fatalf("PixelUnitZero() = (%+v, %v), want 0", got, err)
	}
	if LogicalUnitMax().Value != math.MaxFloat64 || LogicalUnitMin().Value != -math.MaxFloat64 || LogicalUnitZero().Value != 0 {
		t.Fatal("LogicalUnit re-export constants mismatch")
	}
	if PhysicalUnitMax().Value != math.MaxFloat64 || PhysicalUnitMin().Value != -math.MaxFloat64 || PhysicalUnitZero().Value != 0 {
		t.Fatal("PhysicalUnit re-export constants mismatch")
	}
}

func TestExtractWidthHeight(t *testing.T) {
	w, h := ExtractWidthHeight(dpi.PhysicalSize{Width: 800, Height: 600})
	if wp, ok := w.(dpi.PhysicalPixelUnit); !ok || wp.Unit.Value != 800 {
		t.Errorf("physical width = %#v, want 800", w)
	}
	if hp, ok := h.(dpi.PhysicalPixelUnit); !ok || hp.Unit.Value != 600 {
		t.Errorf("physical height = %#v, want 600", h)
	}

	// Both width and height > MaxInt32 saturate to MaxInt32 (dpi.PixelI32).
	w, h = ExtractWidthHeight(dpi.PhysicalSize{Width: 0xffffffff, Height: 0xfffffffe})
	if wp, ok := w.(dpi.PhysicalPixelUnit); !ok || wp.Unit.Value != 0x7fffffff {
		t.Errorf("saturated physical width = %#v, want MaxInt32", w)
	}
	if hp, ok := h.(dpi.PhysicalPixelUnit); !ok || hp.Unit.Value != 0x7fffffff {
		t.Errorf("saturated physical height = %#v, want MaxInt32", h)
	}

	// Pointer forms must not panic.
	ps := dpi.PhysicalSize{Width: 320, Height: 0xffffffff}
	w, h = ExtractWidthHeight(&ps)
	if wp, ok := w.(dpi.PhysicalPixelUnit); !ok || wp.Unit.Value != 320 {
		t.Errorf("*PhysicalSize width = %#v, want 320", w)
	}
	if hp, ok := h.(dpi.PhysicalPixelUnit); !ok || hp.Unit.Value != 0x7fffffff {
		t.Errorf("*PhysicalSize height = %#v, want MaxInt32", h)
	}

	w, h = ExtractWidthHeight(dpi.LogicalSize{Width: 100.5, Height: 200.25})
	if wl, ok := w.(dpi.LogicalPixelUnit); !ok || wl.Unit.Value != 100.5 {
		t.Errorf("logical width = %#v, want 100.5", w)
	}
	if hl, ok := h.(dpi.LogicalPixelUnit); !ok || hl.Unit.Value != 200.25 {
		t.Errorf("logical height = %#v, want 200.25", h)
	}

	ls := dpi.LogicalSize{Width: 12.5, Height: 34.5}
	w, h = ExtractWidthHeight(&ls)
	if wl, ok := w.(dpi.LogicalPixelUnit); !ok || wl.Unit.Value != 12.5 {
		t.Errorf("*LogicalSize width = %#v, want 12.5", w)
	}
	if hl, ok := h.(dpi.LogicalPixelUnit); !ok || hl.Unit.Value != 34.5 {
		t.Errorf("*LogicalSize height = %#v, want 34.5", h)
	}
}

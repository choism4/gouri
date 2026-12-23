// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
)

func TestExtractWidthHeight(t *testing.T) {
	w, h := ExtractWidthHeight(dpi.PhysicalSize{Width: 800, Height: 600})
	if wp, ok := w.(dpi.PhysicalPixelUnit); !ok || wp.Unit.Value != 800 {
		t.Errorf("physical width = %#v, want 800", w)
	}
	if hp, ok := h.(dpi.PhysicalPixelUnit); !ok || hp.Unit.Value != 600 {
		t.Errorf("physical height = %#v, want 600", h)
	}

	// u32 > MaxInt32 saturates to MaxInt32 (dpi.PixelI32).
	w, h = ExtractWidthHeight(dpi.PhysicalSize{Width: 0xffffffff, Height: 10})
	if wp, ok := w.(dpi.PhysicalPixelUnit); !ok || wp.Unit.Value != 0x7fffffff {
		t.Errorf("saturated physical width = %#v, want MaxInt32", w)
	}

	w, h = ExtractWidthHeight(dpi.LogicalSize{Width: 100.5, Height: 200.25})
	if wl, ok := w.(dpi.LogicalPixelUnit); !ok || wl.Unit.Value != 100.5 {
		t.Errorf("logical width = %#v, want 100.5", w)
	}
	if hl, ok := h.(dpi.LogicalPixelUnit); !ok || hl.Unit.Value != 200.25 {
		t.Errorf("logical height = %#v, want 200.25", h)
	}
}

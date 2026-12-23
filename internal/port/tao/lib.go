// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/lib.rs (extract_width_height).

package tao

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/dpi"
)

// ExtractWidthHeight is tao::extract_width_height (src/lib.rs:185).
func ExtractWidthHeight(size dpi.Size) (dpi.PixelUnit, dpi.PixelUnit) {
	switch s := size.(type) {
	case dpi.PhysicalSize:
		return dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: dpi.PixelI32(float64(s.Width))}},
			dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: dpi.PixelI32(float64(s.Height))}}
	case dpi.LogicalSize:
		return dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: s.Width}},
			dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: s.Height}}
	default:
		panic(fmt.Sprintf("unknown dpi.Size variant %T", size))
	}
}

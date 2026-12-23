// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/util.rs, and the conversions of the dpi crate
// that mod.rs uses.

package wkwebview

import (
	"fmt"
	"math"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

func operatingSystemVersion() (major, minor, patch int) { return sys.OperatingSystemVersion() }

// toLogicalPosition is Position::to_logical::<f64>.
func toLogicalPosition(p tao.Position, scaleFactor float64) (dpi.LogicalPosition, error) {
	switch p := p.(type) {
	case tao.LogicalPosition:
		return dpi.LogicalPosition(p), nil
	case tao.PhysicalPosition:
		return dpi.PhysicalPosition(p).ToLogicalF64(scaleFactor)
	}
	return dpi.LogicalPosition{}, fmt.Errorf("unknown position %T", p)
}

// toLogicalSize is Size::to_logical::<f64>. A cast to an integer type afterwards gives the same
// as to_logical with that type: both round the quotient once.
func toLogicalSize(s wry.Size, scaleFactor float64) (dpi.LogicalSize, error) {
	switch s := s.(type) {
	case wry.LogicalSize:
		return dpi.LogicalSize(s), nil
	case wry.PhysicalSize:
		return dpi.PhysicalSize(s).ToLogicalF64(scaleFactor)
	}
	return dpi.LogicalSize{}, fmt.Errorf("unknown size %T", s)
}

// asU32 is `f as u32`: it cuts off the fraction and saturates.
func asU32(f float64) uint32 {
	switch {
	case math.IsNaN(f), f <= 0:
		return 0
	case f >= math.MaxUint32:
		return math.MaxUint32
	}
	return uint32(f)
}

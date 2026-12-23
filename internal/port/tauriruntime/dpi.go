// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime 2.12.4, src/dpi.rs.
//
// Not translated: the re-export of the dpi crate, which is internal/port/dpi, and the pixel types
// that nothing upstream uses. PhysicalRect<P, S> is PhysicalRect<i32, u32> and LogicalRect<P, S> is
// LogicalRect<f64, f64>.

package tauriruntime

import "github.com/choism4/gouri/internal/port/dpi"

// Rect is a rectangular region.
//
// Position and Size are enums without a None upstream. The zero Rect, where they are nil, is not a
// region; use DefaultRect.
type Rect struct {
	Position dpi.Position
	Size     dpi.Size
}

// DefaultRect is the empty rectangle at the logical origin.
func DefaultRect() Rect {
	return Rect{Position: dpi.LogicalPosition{}, Size: dpi.LogicalSize{}}
}

// PhysicalRect is a rectangular region in physical pixels. Its zero value is upstream's default.
type PhysicalRect struct {
	Position dpi.PhysicalPosition
	Size     dpi.PhysicalSize
}

// DefaultPhysicalRect is the empty rectangle at the origin.
func DefaultPhysicalRect() PhysicalRect { return PhysicalRect{} }

// LogicalRect is a rectangular region in logical pixels. Its zero value is upstream's default.
type LogicalRect struct {
	Position dpi.LogicalPosition
	Size     dpi.LogicalSize
}

// DefaultLogicalRect is the empty rectangle at the origin.
func DefaultLogicalRect() LogicalRect { return LogicalRect{} }

// MarshalJSON writes what the derived Serialize writes.
func (r Rect) MarshalJSON() ([]byte, error) {
	position, err := appendPosition(nil, r.Position)
	if err != nil {
		return nil, err
	}
	size, err := appendSize(nil, r.Size)
	if err != nil {
		return nil, err
	}
	return rectJSON(position, size), nil
}

// MarshalJSON writes what the derived Serialize writes.
func (r PhysicalRect) MarshalJSON() ([]byte, error) {
	return rectJSON(appendPhysicalPosition(nil, r.Position), appendPhysicalSize(nil, r.Size)), nil
}

// MarshalJSON writes what the derived Serialize writes.
func (r LogicalRect) MarshalJSON() ([]byte, error) {
	return rectJSON(appendLogicalPosition(nil, r.Position), appendLogicalSize(nil, r.Size)), nil
}

func rectJSON(position, size []byte) []byte {
	b := append([]byte(`{"position":`), position...)
	b = append(b, `,"size":`...)
	b = append(b, size...)
	return append(b, '}')
}

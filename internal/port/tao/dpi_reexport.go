// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Re-exports of internal/port/dpi types that do not collide with the existing
// internal/port/tao/dpi.go (left untouched while PR #140 is open).
//
// Still defined in dpi.go until PR #140 merges and dpi.go is replaced with
// aliases: PhysicalPosition, PhysicalSize, LogicalPosition, Position,
// ValidateScaleFactor.

package tao

import "github.com/choism4/gouri/internal/port/dpi"

type (
	LogicalUnit         = dpi.LogicalUnit
	LogicalUnitU32      = dpi.LogicalUnitU32
	LogicalUnitI32      = dpi.LogicalUnitI32
	LogicalUnitF32      = dpi.LogicalUnitF32
	PhysicalUnit        = dpi.PhysicalUnit
	PhysicalUnitU32     = dpi.PhysicalUnitU32
	PhysicalUnitF32     = dpi.PhysicalUnitF32
	PhysicalUnitF64     = dpi.PhysicalUnitF64
	PixelUnit           = dpi.PixelUnit
	PhysicalPixelUnit   = dpi.PhysicalPixelUnit
	LogicalPixelUnit    = dpi.LogicalPixelUnit
	LogicalPositionF32  = dpi.LogicalPositionF32
	LogicalPositionI32  = dpi.LogicalPositionI32
	LogicalPositionU32  = dpi.LogicalPositionU32
	PhysicalPositionU32 = dpi.PhysicalPositionU32
	PhysicalPositionF32 = dpi.PhysicalPositionF32
	PhysicalPositionF64 = dpi.PhysicalPositionF64
	LogicalSize         = dpi.LogicalSize
	LogicalSizeF32      = dpi.LogicalSizeF32
	LogicalSizeI32      = dpi.LogicalSizeI32
	LogicalSizeU32      = dpi.LogicalSizeU32
	PhysicalSizeI32     = dpi.PhysicalSizeI32
	PhysicalSizeF32     = dpi.PhysicalSizeF32
	PhysicalSizeF64     = dpi.PhysicalSizeF64
	Size                = dpi.Size
)

var (
	LogicalUnitMax   = dpi.LogicalUnitMax
	LogicalUnitMin   = dpi.LogicalUnitMin
	LogicalUnitZero  = dpi.LogicalUnitZero
	PhysicalUnitMax  = dpi.PhysicalUnitMax
	PhysicalUnitMin  = dpi.PhysicalUnitMin
	PhysicalUnitZero = dpi.PhysicalUnitZero
	PixelUnitMax     = dpi.PixelUnitMax
	PixelUnitMin     = dpi.PixelUnitMin
	PixelUnitZero    = dpi.PixelUnitZero
	SizeClamp        = dpi.SizeClamp
)

// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/util/mod.rs. IdRef, has_flag, yes
// and EMPTY_RANGE have no counterpart: see OWNERSHIP.md for the first, NSWindowStyleMask.Contains
// for the second, and the others serve code of slice M5.

package macos

import (
	"fmt"
	"log/slog"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// orZero is for conversions whose scale factor AppKit gave us. Upstream panics if that is
// not a valid one.
func orZero[T any](v T, err error) T {
	if err != nil {
		slog.Error("tao: conversion failed", "err", err)
	}
	return v
}

// bottomLeftToTopLeft gives the distance of the top of rect from the top of the main
// screen. For consistency with other platforms, this will...
//  1. translate the bottom-left window corner into the top-left window corner
//  2. translate the coordinate from a bottom-left origin coordinate system to a top-left one
func bottomLeftToTopLeft(rect NSRect) float64 {
	return float64(sys.DisplayPixelsHigh(sys.DisplayMain())) - (rect.Origin.Y + rect.Size.Height)
}

// windowPosition converts from tao screen-coordinates to macOS screen-coordinates.
//
//	Tao: top-left is (0, 0) and y increasing downwards
//	macOS: bottom-left is (0, 0) and y increasing upwards
func windowPosition(position dpi.LogicalPosition) NSPoint {
	return NSPoint{
		X: position.X,
		Y: float64(sys.DisplayPixelsHigh(sys.DisplayMain())) - position.Y,
	}
}

func cursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	point := sys.EventMouseLocation()
	y := float64(sys.DisplayPixelsHigh(sys.DisplayMain())) - point.Y
	logical := dpi.LogicalPosition{X: point.X, Y: y}
	return orZero(logical.ToPhysicalF64(primaryMonitor().ScaleFactor())), nil
}

// createInputContext returns an owned NSTextInputContext.
func createInputContext(view ID) ID { return sys.NewInputContext(view) }

func openEmojiPicker() { sys.AppOrderFrontCharacterPalette() }

func toggleStyleMask(window, view ID, mask NSWindowStyleMask, on bool) {
	currentStyleMask := sys.WindowStyleMask(window)
	if on {
		sys.WindowSetStyleMask(window, currentStyleMask|mask)
	} else {
		sys.WindowSetStyleMask(window, currentStyleMask&^mask)
	}

	if windows[window].closed {
		return
	}
	// If we don't do this, key handling will break. Therefore, never call `setStyleMask` directly!
	sys.WindowMakeFirstResponder(window, view)
}

// isMainThread tells whether this is the main thread. Window operations and delegate
// callbacks run there.
func isMainThread() bool { return sys.IsMainThread() }

// restoreDisplayMode gives a captured display back to the system. Upstream panics if
// that fails.
func restoreDisplayMode(display uint32) error {
	sys.DisplayRestorePermanentConfiguration()
	if code := sys.DisplayRelease(display); code != kCGErrorSuccess {
		return fmt.Errorf("release display %d: %w", display, OsError{CGError: code})
	}
	return nil
}

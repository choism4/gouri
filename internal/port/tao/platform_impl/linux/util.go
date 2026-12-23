// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/util.rs.
//
// Ownership:
// - GdkDisplay*, GdkSeat*, GdkDevice*, GdkWindow* returned by default_* and
//   seat.pointer() are borrowed from GDK/GTK; never unreffed.
// - GtkWindow passed to SetSizeConstraints is borrowed. Delayed maximize owns one reference until Close.

package linux

import (
	"errors"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// GDKWindowHints mirrors GdkWindowHints bit flags.
type GDKWindowHints uint32

const (
	GDKHintMinSize GDKWindowHints = 1 << 1
	GDKHintMaxSize GDKWindowHints = 1 << 2
)

// GDKGravity mirrors GdkGravity.
type GDKGravity uint32

const (
	GDKGravityCenter GDKGravity = 5
)

// GDKGeometry mirrors GdkGeometry passed to gtk_window_set_geometry_hints.
type GDKGeometry struct {
	MinWidth   int32
	MinHeight  int32
	MaxWidth   int32
	MaxHeight  int32
	BaseWidth  int32
	BaseHeight int32
	WidthInc   int32
	HeightInc  int32
	MinAspect  float64
	MaxAspect  float64
	WinGravity GDKGravity
}

// GdkUtilSys abstracts GDK display/seat/pointer/group calls for cursor_position.
// This package has no cursor position transport yet. Callers must supply one.
type GdkUtilSys interface {
	// GdkDisplayGetDefault returns a borrowed GdkDisplay* (0 when absent).
	GdkDisplayGetDefault() uintptr
	// GdkDisplayGetDefaultSeat returns a borrowed GdkSeat* (0 when absent).
	GdkDisplayGetDefaultSeat(display uintptr) uintptr
	// GdkSeatGetPointer returns a borrowed GdkDevice* (0 when absent).
	GdkSeatGetPointer(seat uintptr) uintptr
	// GdkDeviceGetPositionDouble returns logical cursor (x, y).
	GdkDeviceGetPositionDouble(pointer uintptr) (x, y float64)
	// GdkDisplayDefaultGroupScaleFactor returns the scale factor of default_group.
	GdkDisplayDefaultGroupScaleFactor(display uintptr) (float64, bool)
}

// GtkWindowUtil abstracts the GtkWindowExt + WidgetExt methods used by util.rs.
type GtkWindowUtil interface {
	Ref()
	Unref()
	ScaleFactor() float64
	SetGeometryHints(geom GDKGeometry, mask GDKWindowHints)
	SetResizable(resizable bool)
	Maximize()
}

// ControlFlow mirrors glib::ControlFlow.
type ControlFlow uint8

const (
	ControlFlowBreak    ControlFlow = 0
	ControlFlowContinue ControlFlow = 1
)

// ErrCursorUnavailable is returned on X11 when display, seat, pointer, or default group is missing.
var ErrCursorUnavailable = errors.New("util: cursor position unavailable")

// CursorPosition mirrors util::cursor_position.
// On Wayland it returns (0, 0) without querying GDK.
// Call CursorPosition on the GTK thread.
func CursorPosition(isWayland bool, sys GdkUtilSys) (dpi.PhysicalPositionF64, error) {
	if isWayland {
		return dpi.PhysicalPositionF64{X: 0, Y: 0}, nil
	}
	if sys == nil {
		return dpi.PhysicalPositionF64{}, ErrCursorUnavailable
	}
	display := sys.GdkDisplayGetDefault()
	if display == 0 {
		return dpi.PhysicalPositionF64{}, ErrCursorUnavailable
	}
	seat := sys.GdkDisplayGetDefaultSeat(display)
	if seat == 0 {
		return dpi.PhysicalPositionF64{}, ErrCursorUnavailable
	}
	pointer := sys.GdkSeatGetPointer(seat)
	if pointer == 0 {
		return dpi.PhysicalPositionF64{}, ErrCursorUnavailable
	}
	scale, ok := sys.GdkDisplayDefaultGroupScaleFactor(display)
	if !ok {
		return dpi.PhysicalPositionF64{}, ErrCursorUnavailable
	}
	x, y := sys.GdkDeviceGetPositionDouble(pointer)
	return (dpi.LogicalPosition{X: x, Y: y}).ToPhysicalF64(scale)
}

// SetSizeConstraints mirrors util::set_size_constraints.
func SetSizeConstraints(window GtkWindowUtil, constraints tao.WindowSizeConstraints) error {
	if window == nil {
		return errors.New("util: window is nil")
	}
	var geomMask GDKWindowHints
	if constraints.HasMin() {
		geomMask |= GDKHintMinSize
	}
	if constraints.HasMax() {
		geomMask |= GDKHintMaxSize
	}
	scaleFactor := window.ScaleFactor()
	minSize, err := constraints.MinSizeLogical(scaleFactor)
	if err != nil {
		return err
	}
	maxSize, err := constraints.MaxSizeLogical(scaleFactor)
	if err != nil {
		return err
	}
	window.SetGeometryHints(GDKGeometry{
		MinWidth:   dpi.PixelI32(minSize.Width),
		MinHeight:  dpi.PixelI32(minSize.Height),
		MaxWidth:   dpi.PixelI32(maxSize.Width),
		MaxHeight:  dpi.PixelI32(maxSize.Height),
		WinGravity: GDKGravityCenter,
	}, geomMask)
	return nil
}

// WindowMaximizeProcess mirrors util::WindowMaximizeProcess.
type WindowMaximizeProcess struct{ *maximizeOwner }

// Close on the GTK thread after Break or cancellation.
func (p *WindowMaximizeProcess) Close() {
	if p == nil || p.maximizeOwner == nil || p.window == nil {
		return
	}
	w := p.window
	p.window = nil
	w.Unref()
}

type maximizeOwner struct {
	window    GtkWindowUtil // retained GtkWindow
	resizable bool
	step      uint8
}

// NewWindowMaximizeProcess mirrors WindowMaximizeProcess::new.
func NewWindowMaximizeProcess(window GtkWindowUtil, resizable bool) *WindowMaximizeProcess {
	if window != nil {
		window.Ref()
	}
	return &WindowMaximizeProcess{&maximizeOwner{
		window:    window,
		resizable: resizable,
		step:      0,
	}}
}

// NextStep mirrors WindowMaximizeProcess::next_step.
// Call NextStep on the GTK thread, and Close there even after Break.
func (p *WindowMaximizeProcess) NextStep() ControlFlow {
	if p == nil || p.maximizeOwner == nil || p.window == nil {
		return ControlFlowBreak
	}
	switch p.step {
	case 0:
		p.window.SetResizable(true)
		p.step++
		return ControlFlowContinue
	case 1:
		p.window.Maximize()
		p.step++
		return ControlFlowContinue
	case 2:
		p.window.SetResizable(p.resizable)
		return ControlFlowBreak
	default:
		return ControlFlowBreak
	}
}

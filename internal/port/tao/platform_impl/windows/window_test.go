// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/window.rs, mod tests.

package windows

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
)

func TestLogicalPositionIsClosestToTheMonitorItWasDerivedFrom(t *testing.T) {
	// 1920x1080 @ 100% primary, 3840x2160 @ 150% to its right; physical x = 1920 is logical 1280.
	position := tao.LogicalPosition{X: 1280, Y: 0}
	_, primaryDistance, inPrimary, err1 := positionOnMonitor(position, 96, tao.PhysicalPosition{}, tao.PhysicalSize{Width: 1920, Height: 1080}, 0)
	physical, externalDistance, inExternal, err2 := positionOnMonitor(position, 144, tao.PhysicalPosition{X: 1920}, tao.PhysicalSize{Width: 3840, Height: 2160}, 0)

	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	// both monitors contain the position, so only the distance tells them apart
	if !inPrimary || !inExternal {
		t.Fatalf("contained: primary %v, external %v; want both", inPrimary, inExternal)
	}
	if want := (tao.PhysicalPosition{X: 1920}); physical != want {
		t.Errorf("physical = %v, want %v", physical, want)
	}
	if externalDistance != 0 {
		t.Errorf("external distance = %v, want 0", externalDistance)
	}
	if externalDistance >= primaryDistance {
		t.Errorf("external distance %v is not below primary distance %v", externalDistance, primaryDistance)
	}
}

// Written for the Go translation: the part of init that looks for the monitor.
func TestInitialPosition(t *testing.T) {
	left := MonitorArea{DPI: 96, Size: tao.PhysicalSize{Width: 1920, Height: 1080}}
	right := MonitorArea{DPI: 144, Position: tao.PhysicalPosition{X: 1920}, Size: tao.PhysicalSize{Width: 3840, Height: 2160}}
	thickness := func(dpi uint32) int32 { return int32(dpi / 12) }
	for _, c := range []struct {
		name     string
		position tao.LogicalPosition
		flags    WindowFlags
		want     tao.PhysicalPosition
		dpi      uint32
		ok       bool
	}{
		{"first monitor", tao.LogicalPosition{X: 30, Y: 60}, 0, tao.PhysicalPosition{X: 30, Y: 60}, 96, true},
		{"both contain it, the second starts there", tao.LogicalPosition{X: 1280}, 0, tao.PhysicalPosition{X: 1920}, 144, true},
		{"on no monitor", tao.LogicalPosition{X: 99999, Y: 5}, 0, tao.PhysicalPosition{}, 0, false},
	} {
		for _, monitors := range [][]MonitorArea{{left, right}, {right, left}} {
			got, dpi, ok := InitialPosition(c.position, c.flags, monitors, thickness)
			if got != c.want || dpi != c.dpi || ok != c.ok {
				t.Errorf("%s: %v at %d dpi, %v; want %v at %d dpi, %v", c.name, got, dpi, ok, c.want, c.dpi, c.ok)
			}
		}
	}
	if _, _, ok := InitialPosition(tao.LogicalPosition{}, 0, nil, thickness); ok {
		t.Error("found a position without a monitor")
	}

	// The invisible frame of a window with a shadow may stick out of the monitor.
	outside := tao.LogicalPosition{X: -5, Y: 10}
	if _, _, ok := InitialPosition(outside, 0, []MonitorArea{left}, thickness); ok {
		t.Error("a window without a frame is on the monitor")
	}
	if _, _, ok := InitialPosition(outside, MarkerDecorations, []MonitorArea{left}, thickness); !ok {
		t.Error("a window with a frame is not on the monitor")
	}
}

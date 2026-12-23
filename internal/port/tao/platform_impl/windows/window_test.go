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

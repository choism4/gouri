// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"cmp"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
)

type fakeMonitor struct {
	id          int
	name        string
	hasName     bool
	size        dpi.PhysicalSize
	pos         dpi.PhysicalPosition
	scaleFactor float64
	modes       []VideoMode
}

func (m fakeMonitor) String() string { return m.name }
func (m fakeMonitor) Name() (string, bool) {
	if !m.hasName {
		return "", false
	}
	return m.name, true
}
func (m fakeMonitor) Size() dpi.PhysicalSize         { return m.size }
func (m fakeMonitor) Position() dpi.PhysicalPosition { return m.pos }
func (m fakeMonitor) ScaleFactor() float64           { return m.scaleFactor }
func (m fakeMonitor) VideoModes() []VideoMode        { return m.modes }
func (m fakeMonitor) Equal(other PlatformMonitorHandle) bool {
	o, ok := other.(fakeMonitor)
	return ok && m.id == o.id
}
func (m fakeMonitor) Compare(other PlatformMonitorHandle) int {
	return cmp.Compare(m.id, other.(fakeMonitor).id)
}

type fakeVideoMode struct {
	size       dpi.PhysicalSize
	bpp        uint16
	refresh    uint16
	monitor    MonitorHandle
	debug      string
	closeCount atomic.Int64
}

func (v *fakeVideoMode) String() string         { return v.debug }
func (v *fakeVideoMode) Size() dpi.PhysicalSize { return v.size }
func (v *fakeVideoMode) BitDepth() uint16       { return v.bpp }
func (v *fakeVideoMode) RefreshRate() uint16    { return v.refresh }
func (v *fakeVideoMode) Monitor() MonitorHandle { return v.monitor }
func (v *fakeVideoMode) Equal(o PlatformVideoMode) bool {
	ov, ok := o.(*fakeVideoMode)
	return ok && v.size == ov.size && v.bpp == ov.bpp && v.refresh == ov.refresh && v.monitor.Equal(ov.monitor)
}
func (v *fakeVideoMode) Close() { v.closeCount.Add(1) }

func TestVideoModeDisplayOrderingAndClose(t *testing.T) {
	m1 := NewMonitorHandle(fakeMonitor{id: 1, name: "M1", hasName: true, size: dpi.PhysicalSize{Width: 1920, Height: 1080}, pos: dpi.PhysicalPosition{X: 0, Y: 0}, scaleFactor: 1.0})
	m2 := NewMonitorHandle(fakeMonitor{id: 2, name: "M2", hasName: false})

	f1080 := &fakeVideoMode{size: dpi.PhysicalSize{Width: 1920, Height: 1080}, bpp: 32, refresh: 60, monitor: m1, debug: "dbg1"}
	v1080_60_32 := NewVideoMode(f1080)
	v1080_120_32 := NewVideoMode(&fakeVideoMode{size: dpi.PhysicalSize{Width: 1920, Height: 1080}, bpp: 32, refresh: 120, monitor: m1})
	v1080_60_24 := NewVideoMode(&fakeVideoMode{size: dpi.PhysicalSize{Width: 1920, Height: 1080}, bpp: 24, refresh: 60, monitor: m1})
	v1920x1200 := NewVideoMode(&fakeVideoMode{size: dpi.PhysicalSize{Width: 1920, Height: 1200}, bpp: 32, refresh: 60, monitor: m1})
	v720_60_32 := NewVideoMode(&fakeVideoMode{size: dpi.PhysicalSize{Width: 1280, Height: 720}, bpp: 32, refresh: 60, monitor: m1})
	vOtherMon := NewVideoMode(&fakeVideoMode{size: dpi.PhysicalSize{Width: 3840, Height: 2160}, bpp: 32, refresh: 144, monitor: m2})

	if got, want := v1080_60_32.String(), "1920x1080 @ 60 Hz (32 bpp)"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	if got := v1080_60_32.DebugString(); got != "dbg1" {
		t.Errorf("DebugString() = %q, want dbg1", got)
	}

	// Monitor is ascending (m1 < m2).
	if v1080_60_32.Compare(vOtherMon) >= 0 {
		t.Error("expected m1 video mode < m2 video mode")
	}
	// Width, height, refresh rate and bit depth are descending within the same monitor.
	if v1080_60_32.Compare(v720_60_32) >= 0 {
		t.Error("expected 1920x1080 < 1280x720 (width descending)")
	}
	if v1920x1200.Compare(v1080_60_32) >= 0 {
		t.Error("expected 1920x1200 < 1920x1080 (height descending)")
	}
	if v1080_120_32.Compare(v1080_60_32) >= 0 {
		t.Error("expected 120Hz < 60Hz (refresh descending)")
	}
	if v1080_60_32.Compare(v1080_60_24) >= 0 {
		t.Error("expected 32bpp < 24bpp (bpp descending)")
	}
	if v1080_60_32.Compare(v1080_60_32) != 0 {
		t.Error("expected equal mode compare == 0")
	}
	if !v1080_60_32.Equal(v1080_60_32) || v1080_60_32.Equal(v1080_60_24) {
		t.Error("Equal() mismatch")
	}

	vClone := v1080_60_32.Clone()
	v1080_60_32.Close()
	if got := f1080.closeCount.Load(); got != 0 {
		t.Fatalf("closing first VideoMode copy closed platform mode (closeCount=%d)", got)
	}
	v1080_60_32.Close()
	if got := f1080.closeCount.Load(); got != 0 {
		t.Fatalf("double-closing first VideoMode copy closed platform mode (closeCount=%d)", got)
	}
	vClone.Close()
	if got := f1080.closeCount.Load(); got != 1 {
		t.Errorf("expected VideoMode closed exactly once, got %d", got)
	}

	if name, ok := m1.Name(); !ok || name != "M1" {
		t.Errorf("m1.Name() = (%q, %v)", name, ok)
	}
	if _, ok := m2.Name(); ok {
		t.Error("expected m2.Name() ok=false")
	}
	if m1.Size() != (dpi.PhysicalSize{Width: 1920, Height: 1080}) || m1.Position() != (dpi.PhysicalPosition{X: 0, Y: 0}) || m1.ScaleFactor() != 1.0 {
		t.Error("monitor getters mismatch")
	}
	if m1.Compare(m2) >= 0 {
		t.Error("expected m1 < m2")
	}
	if m1.Equal(m2) || !m1.Equal(m1) {
		t.Error("MonitorHandle.Equal mismatch")
	}
}

func TestVideoModeOwnershipEdgeCasesAndRaces(t *testing.T) {
	if got := NewVideoMode(nil); got != (VideoMode{}) {
		t.Fatalf("NewVideoMode(nil) should return zero VideoMode, got %+v", got)
	}
	var zero VideoMode
	if got := zero.Clone(); got.Inner() != nil {
		t.Fatalf("zero VideoMode.Clone() should return zero VideoMode, got %+v", got)
	}
	zero.Close()
	var nilPtr *VideoMode
	nilPtr.Close()

	// Case 1: picking modes[0], setting fullscreen (window clones), closing list and pick.
	raw1 := &fakeVideoMode{size: dpi.PhysicalSize{Width: 1920, Height: 1080}, bpp: 32, refresh: 60}
	modes := []VideoMode{NewVideoMode(raw1)}
	pick := modes[0]
	winRef := pick.Clone()
	for i := range modes {
		modes[i].Close()
	}
	pick.Close()
	if got := raw1.closeCount.Load(); got != 0 {
		t.Fatalf("closing list and pick released window's mode (closeCount=%d)", got)
	}
	winRef.Close()
	if got := raw1.closeCount.Load(); got != 1 {
		t.Fatalf("expected closeCount=1, got %d", got)
	}

	// Case 2a: Clone after Close at count 0.
	raw2 := &fakeVideoMode{}
	m2 := NewVideoMode(raw2)
	m2.Close()
	dead := m2.Clone()
	if dead.Inner() != nil {
		t.Fatal("Clone after Close should return zero VideoMode")
	}
	dead.Close()
	if got := raw2.closeCount.Load(); got != 1 {
		t.Fatalf("expected closeCount=1, got %d", got)
	}

	// Case 2b: Clone on closed plain copy while another Clone is alive.
	raw2b := &fakeVideoMode{}
	m2b := NewVideoMode(raw2b)
	copy2b := m2b
	live2b := m2b.Clone()
	m2b.Close()
	stale := copy2b.Clone()
	if stale.Inner() != nil {
		t.Fatal("Clone on closed plain copy while another ref is alive must return zero VideoMode")
	}
	stale.Close()
	live2b.Close()
	if got := raw2b.closeCount.Load(); got != 1 {
		t.Fatalf("expected closeCount=1 (no leak), got %d", got)
	}

	// Case 3: concurrent Close on same VideoMode handle while Clone is alive.
	for iter := 0; iter < 100; iter++ {
		raw3 := &fakeVideoMode{}
		h := NewVideoMode(raw3)
		keep := h.Clone()
		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			hc := h
			wg.Add(1)
			go func() {
				defer wg.Done()
				hc.Close()
			}()
		}
		wg.Wait()
		if got := raw3.closeCount.Load(); got != 0 {
			t.Fatalf("iter %d: concurrent Close released keep's ref (closeCount=%d)", iter, got)
		}
		keep.Close()
		if got := raw3.closeCount.Load(); got != 1 {
			t.Fatalf("iter %d: expected closeCount=1, got %d", iter, got)
		}
	}
}

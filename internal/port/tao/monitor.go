// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/monitor.rs.
//
// Duplicate note: internal/port/tao/platform_impl/windows/monitor.go already
// defines its own concrete VideoMode and MonitorHandle types for slice 0.
// Slice 3 leaves them untouched; W1 adapts them to these interfaces.

package tao

import (
	"cmp"
	"fmt"

	"github.com/choism4/gouri/internal/port/dpi"
)

// PlatformVideoMode is the platform_impl::VideoMode interface consumed by
// VideoMode. Close releases any retained native display mode (e.g.
// CGDisplayMode on macOS); it is invoked by VideoMode.Close only once the last
// cloned handle is released.
type PlatformVideoMode interface {
	fmt.Stringer
	Size() dpi.PhysicalSize
	BitDepth() uint16
	RefreshRate() uint16
	Monitor() MonitorHandle
	Equal(other PlatformVideoMode) bool
	Close()
}

// VideoMode is a reference-counted handle to a fullscreen video mode of a
// monitor (matching upstream Retained CGDisplayMode on macOS).
//
// Call Clone() when sharing ownership across multiple lifetimes; each cloned
// handle owns one reference and must be closed once with Close(). A plain Go
// value copy is the same handle, NOT a second owner: closing any plain copy
// closes that handle, and using another copy after it is closed is invalid.
// Wrapping the same PlatformVideoMode with NewVideoMode twice creates two
// independent reference counts.
type VideoMode struct {
	videoMode PlatformVideoMode
	ref       *sharedRef
	handle    *handleState
}

// NewVideoMode wraps a platform video mode with reference count 1.
// Wrapping the same PlatformVideoMode twice creates two independent counts.
func NewVideoMode(videoMode PlatformVideoMode) VideoMode {
	if videoMode == nil {
		return VideoMode{}
	}
	return VideoMode{videoMode: videoMode, ref: newSharedRef(), handle: &handleState{}}
}

// Clone returns a new VideoMode handle sharing the same underlying
// PlatformVideoMode. Calling Clone on a zero or already-closed handle returns
// a zero VideoMode{} and never raises the reference count from zero.
func (m VideoMode) Clone() VideoMode {
	if m.videoMode == nil || m.handle == nil || m.handle.released.Load() {
		return VideoMode{}
	}
	if !m.ref.retain() {
		return VideoMode{}
	}
	return VideoMode{videoMode: m.videoMode, ref: m.ref, handle: &handleState{}}
}

// Inner returns the underlying platform video mode.
func (m VideoMode) Inner() PlatformVideoMode {
	return m.videoMode
}

// Close releases this handle's reference. The underlying platform video mode
// is closed once the final reference is released. Repeated calls on the same
// handle (including plain Go copies) are atomic no-ops.
func (m *VideoMode) Close() {
	if m == nil || m.videoMode == nil || m.handle == nil || m.handle.released.Swap(true) {
		return
	}
	m.ref.release(m.videoMode.Close)
}

// DebugString delegates formatting to the underlying platform video mode.
func (m VideoMode) DebugString() string {
	if m.videoMode == nil {
		return "<nil>"
	}
	return m.videoMode.String()
}

// Equal reports whether m and other represent the same video mode.
func (m VideoMode) Equal(other VideoMode) bool {
	if m.videoMode == nil || other.videoMode == nil {
		return m.videoMode == other.videoMode
	}
	return m.videoMode.Equal(other.videoMode)
}

// Compare orders two video modes as upstream Ord::cmp does: monitor ascending,
// then size (width, height), refresh rate, and bit depth descending.
func (m VideoMode) Compare(other VideoMode) int {
	a := m.Monitor()
	defer a.Close()
	b := other.Monitor()
	defer b.Close()
	if c := a.Compare(b); c != 0 {
		return c
	}

	s, os := m.Size(), other.Size()
	if c := cmp.Compare(s.Width, os.Width); c != 0 {
		return -c
	}
	if c := cmp.Compare(s.Height, os.Height); c != 0 {
		return -c
	}
	if c := cmp.Compare(m.RefreshRate(), other.RefreshRate()); c != 0 {
		return -c
	}
	return -cmp.Compare(m.BitDepth(), other.BitDepth())
}

// Size returns the resolution of this video mode.
func (m VideoMode) Size() dpi.PhysicalSize {
	return m.videoMode.Size()
}

// BitDepth returns the bit depth of this video mode.
func (m VideoMode) BitDepth() uint16 {
	return m.videoMode.BitDepth()
}

// RefreshRate returns the integer-approximated refresh rate of this video mode.
func (m VideoMode) RefreshRate() uint16 {
	return m.videoMode.RefreshRate()
}

// Monitor returns the monitor that this video mode is valid for.
func (m VideoMode) Monitor() MonitorHandle {
	return m.videoMode.Monitor()
}

// String formats VideoMode as "<width>x<height> @ <refresh> Hz (<bpp> bpp)".
func (m VideoMode) String() string {
	size := m.Size()
	return fmt.Sprintf(
		"%dx%d @ %d Hz (%d bpp)",
		size.Width,
		size.Height,
		m.RefreshRate(),
		m.BitDepth(),
	)
}

// PlatformMonitorHandle is the platform_impl::MonitorHandle interface consumed
// by MonitorHandle.
type PlatformMonitorHandle interface {
	fmt.Stringer
	Name() (string, bool)
	Size() dpi.PhysicalSize
	Position() dpi.PhysicalPosition
	ScaleFactor() float64
	// VideoModes returns retained VideoMode handles; the caller must call
	// Close() on each returned mode when done.
	VideoModes() []VideoMode
	Equal(other PlatformMonitorHandle) bool
	Compare(other PlatformMonitorHandle) int
}

// MonitorHandle is a handle to a monitor.
type MonitorHandle struct {
	inner PlatformMonitorHandle
}

// NewMonitorHandle wraps a platform monitor handle.
func NewMonitorHandle(inner PlatformMonitorHandle) MonitorHandle {
	return MonitorHandle{inner: inner}
}

// Inner returns the underlying platform monitor handle.
func (m MonitorHandle) Inner() PlatformMonitorHandle {
	return m.inner
}

// Close releases an owned screen on platforms that retain it (UIKit).
// Plain copies share one owner. Call on the owning thread.
func (m MonitorHandle) Close() {
	if owner, ok := m.inner.(interface{ Close() }); ok {
		owner.Close()
	}
}

// Equal reports whether m and other refer to the same monitor.
func (m MonitorHandle) Equal(other MonitorHandle) bool {
	if m.inner == nil || other.inner == nil {
		return m.inner == other.inner
	}
	return m.inner.Equal(other.inner)
}

// Compare orders two monitor handles using the platform ordering.
func (m MonitorHandle) Compare(other MonitorHandle) int {
	if m.inner == nil && other.inner == nil {
		return 0
	}
	if m.inner == nil {
		return -1
	}
	if other.inner == nil {
		return 1
	}
	return m.inner.Compare(other.inner)
}

// String delegates formatting to the underlying platform handle.
func (m MonitorHandle) String() string {
	if m.inner == nil {
		return "<nil>"
	}
	return m.inner.String()
}

// Name returns a human-readable name of the monitor, or false if the monitor
// doesn't exist anymore.
func (m MonitorHandle) Name() (string, bool) {
	return m.inner.Name()
}

// Size returns the monitor's resolution.
func (m MonitorHandle) Size() dpi.PhysicalSize {
	return m.inner.Size()
}

// Position returns the top-left corner position of the monitor relative to the
// larger full screen area.
func (m MonitorHandle) Position() dpi.PhysicalPosition {
	return m.inner.Position()
}

// ScaleFactor returns the scale factor used to map logical pixels to physical
// pixels, and vice versa.
func (m MonitorHandle) ScaleFactor() float64 {
	return m.inner.ScaleFactor()
}

// VideoModes returns all fullscreen video modes supported by this monitor.
// Each returned VideoMode is retained; the caller must call Close() on each.
func (m MonitorHandle) VideoModes() []VideoMode {
	return m.inner.VideoModes()
}

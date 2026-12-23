// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/monitor.rs.
//
// Ownership:
// - GdkDisplay* and GdkMonitor* pointers returned by gdk_display_get_default,
//   gdk_display_get_monitor, gdk_display_get_primary_monitor, and
//   gdk_display_get_monitor_at_point are borrowed (owned by GDK); retain each published monitor until Close on the GTK thread.
// - Strings returned by gdk_monitor_get_model are owned by GDK (const char*) and
//   copied into Go strings without freeing.

package linux

import (
	"errors"
	"fmt"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// GdkRectangle mirrors GdkRectangle (logical coordinates in GDK).
type GdkRectangle struct {
	X      int32
	Y      int32
	Width  int32
	Height int32
}

// GdkDisplaySys abstracts GDK display and monitor calls used by monitor.go.
type GdkDisplaySys interface {
	Ref(uintptr)
	Unref(uintptr)
	// GdkDisplayGetDefault returns a borrowed GdkDisplay* (0 when no display).
	GdkDisplayGetDefault() uintptr
	// GdkDisplayGetNMonitors returns the number of monitors attached to display.
	GdkDisplayGetNMonitors(display uintptr) int32
	// GdkDisplayGetMonitor returns a borrowed GdkMonitor* for index number (0 if out of bounds).
	GdkDisplayGetMonitor(display uintptr, number int32) uintptr
	// GdkDisplayGetPrimaryMonitor returns the borrowed primary GdkMonitor* (0 if absent).
	GdkDisplayGetPrimaryMonitor(display uintptr) uintptr
	// GdkDisplayGetMonitorAtPoint returns the borrowed GdkMonitor* nearest (x, y), or 0 if unavailable.
	GdkDisplayGetMonitorAtPoint(display uintptr, x, y int32) uintptr
	// GdkMonitorGetModel returns the monitor model string (borrowed const char* copied to Go).
	GdkMonitorGetModel(monitor uintptr) (string, bool)
	// GdkMonitorGetGeometry returns the monitor geometry in logical coordinates.
	GdkMonitorGetGeometry(monitor uintptr) GdkRectangle
	// GdkMonitorGetScaleFactor returns the monitor scale factor (may be fractional when mocked/extended).
	GdkMonitorGetScaleFactor(monitor uintptr) float64
}

// ErrNoDisplay is returned when no GDK display is available.
var ErrNoDisplay = errors.New("monitor: no GDK display")

// ErrMonitorNotFound is returned when display.monitor(number) returns null.
var ErrMonitorNotFound = errors.New("monitor: monitor index out of range")

// ErrVideoModeUnsupported is returned by VideoMode methods on Linux.
var ErrVideoModeUnsupported = errors.New("VideoMode is unsupported on Linux.")

// MonitorHandle mirrors tao::platform_impl::linux::monitor::MonitorHandle.
// Creation, enumeration and all methods including getters require the GTK thread.
type MonitorHandle struct{ *monitorOwner }

func retainMonitor(sys GdkDisplaySys, mon uintptr) *MonitorHandle {
	sys.Ref(mon)
	return &MonitorHandle{&monitorOwner{sys, mon}}
}

// Clone acquires an independent reference on the GTK thread.
func (m *MonitorHandle) Clone() *MonitorHandle {
	if m.Ptr() == 0 {
		return nil
	}
	return retainMonitor(m.sys, m.monitor)
}

// Close invalidates all copies on the GTK thread, before native unref can reenter.
func (m *MonitorHandle) Close() {
	if m == nil || m.monitorOwner == nil || m.monitor == 0 {
		return
	}
	v := m.monitor
	m.monitor = 0
	m.sys.Unref(v)
}

type monitorOwner struct {
	sys     GdkDisplaySys
	monitor uintptr // owned GdkMonitor*
}

// NewMonitorHandle mirrors MonitorHandle::new, returning an error instead of
// panicking when display is 0 or monitor number is out of range.
func NewMonitorHandle(sys GdkDisplaySys, display uintptr, number int32) (*MonitorHandle, error) {
	if sys == nil {
		return nil, errors.New("monitor: GdkDisplaySys is nil")
	}
	if display == 0 {
		return nil, ErrNoDisplay
	}
	if number < 0 {
		return nil, fmt.Errorf("%w: %d", ErrMonitorNotFound, number)
	}
	mon := sys.GdkDisplayGetMonitor(display, number)
	if mon == 0 {
		return nil, fmt.Errorf("%w: %d", ErrMonitorNotFound, number)
	}
	return retainMonitor(sys, mon), nil
}

// Ptr returns the borrowed GdkMonitor* handle.
func (m *MonitorHandle) Ptr() uintptr {
	if m == nil || m.monitorOwner == nil {
		return 0
	}
	return m.monitor
}

// String implements fmt.Stringer.
func (m *MonitorHandle) String() string {
	if m == nil || m.monitorOwner == nil {
		return "MonitorHandle(nil)"
	}
	if name, ok := m.Name(); ok {
		return name
	}
	return fmt.Sprintf("MonitorHandle(0x%x)", m.monitor)
}

// Name mirrors MonitorHandle::name.
func (m *MonitorHandle) Name() (string, bool) {
	if m == nil || m.monitorOwner == nil || m.sys == nil || m.monitor == 0 {
		return "", false
	}
	return m.sys.GdkMonitorGetModel(m.monitor)
}

// ScaleFactor mirrors MonitorHandle::scale_factor.
func (m *MonitorHandle) ScaleFactor() float64 {
	if m == nil || m.monitorOwner == nil || m.sys == nil || m.monitor == 0 {
		return 1.0
	}
	return m.sys.GdkMonitorGetScaleFactor(m.monitor)
}

// Size mirrors MonitorHandle::size, converting logical geometry to physical pixels.
func (m *MonitorHandle) Size() dpi.PhysicalSize {
	if m == nil || m.monitorOwner == nil || m.sys == nil || m.monitor == 0 {
		return dpi.PhysicalSize{}
	}
	rect := m.sys.GdkMonitorGetGeometry(m.monitor)
	var w, h float64
	if rect.Width > 0 {
		w = float64(rect.Width)
	}
	if rect.Height > 0 {
		h = float64(rect.Height)
	}
	sz, err := (dpi.LogicalSize{Width: w, Height: h}).ToPhysicalU32(m.ScaleFactor())
	if err != nil {
		return dpi.PhysicalSize{}
	}
	return sz
}

// Position mirrors MonitorHandle::position, converting logical coordinates to physical pixels.
func (m *MonitorHandle) Position() dpi.PhysicalPosition {
	if m == nil || m.monitorOwner == nil || m.sys == nil || m.monitor == 0 {
		return dpi.PhysicalPosition{}
	}
	rect := m.sys.GdkMonitorGetGeometry(m.monitor)
	pos, err := (dpi.LogicalPosition{X: float64(rect.X), Y: float64(rect.Y)}).ToPhysicalI32(m.ScaleFactor())
	if err != nil {
		return dpi.PhysicalPosition{}
	}
	return pos
}

// VideoModes mirrors MonitorHandle::video_modes (always empty on Linux).
func (m *MonitorHandle) VideoModes() []tao.VideoMode {
	return nil
}

// Equal implements tao.PlatformMonitorHandle.
func (m *MonitorHandle) Equal(other tao.PlatformMonitorHandle) bool {
	if m == nil || m.monitorOwner == nil {
		return other == nil
	}
	o, ok := other.(*MonitorHandle)
	if !ok || o == nil {
		return false
	}
	return m.Ptr() == o.Ptr()
}

// Compare implements tao.PlatformMonitorHandle.
func (m *MonitorHandle) Compare(other tao.PlatformMonitorHandle) int {
	var a, b uintptr
	if m != nil {
		a = m.Ptr()
	}
	if o, ok := other.(*MonitorHandle); ok && o != nil {
		b = o.Ptr()
	}
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// PrimaryMonitor returns the display's primary monitor, or nil when absent.
func PrimaryMonitor(sys GdkDisplaySys, display uintptr) *MonitorHandle {
	if sys == nil || display == 0 {
		return nil
	}
	mon := sys.GdkDisplayGetPrimaryMonitor(display)
	if mon == 0 {
		return nil
	}
	return retainMonitor(sys, mon)
}

// AvailableMonitors returns handles for all monitors reported by display.
func AvailableMonitors(sys GdkDisplaySys, display uintptr) []*MonitorHandle {
	if sys == nil || display == 0 {
		return nil
	}
	n := sys.GdkDisplayGetNMonitors(display)
	if n <= 0 {
		return nil
	}
	out := make([]*MonitorHandle, 0, n)
	for i := int32(0); i < n; i++ {
		if h, err := NewMonitorHandle(sys, display, i); err == nil {
			out = append(out, h)
		}
	}
	return out
}

// FromPoint mirrors monitor::from_point.
// Returns nil when display is 0, GDK reports no nearest monitor, or no monitor
// matches the returned geometry.
func FromPoint(sys GdkDisplaySys, display uintptr, x, y float64) *MonitorHandle {
	if sys == nil || display == 0 {
		return nil
	}
	target := sys.GdkDisplayGetMonitorAtPoint(display, int32(x), int32(y))
	if target == 0 {
		return nil
	}
	targetGeom := sys.GdkMonitorGetGeometry(target)
	n := sys.GdkDisplayGetNMonitors(display)
	for i := int32(0); i < n; i++ {
		cur := sys.GdkDisplayGetMonitor(display, i)
		if cur == 0 {
			continue
		}
		if sys.GdkMonitorGetGeometry(cur) == targetGeom {
			h, err := NewMonitorHandle(sys, display, i)
			if err != nil {
				return nil
			}
			return h
		}
	}
	return nil
}

// VideoMode mirrors tao::platform_impl::linux::monitor::VideoMode.
// Linux does not implement VideoMode; every method returns ErrVideoModeUnsupported
// instead of panicking.
type VideoMode struct{}

// Size returns ErrVideoModeUnsupported.
func (VideoMode) Size() (dpi.PhysicalSize, error) {
	return dpi.PhysicalSize{}, ErrVideoModeUnsupported
}

// BitDepth returns ErrVideoModeUnsupported.
func (VideoMode) BitDepth() (uint16, error) {
	return 0, ErrVideoModeUnsupported
}

// RefreshRate returns ErrVideoModeUnsupported.
func (VideoMode) RefreshRate() (uint16, error) {
	return 0, ErrVideoModeUnsupported
}

// Monitor returns ErrVideoModeUnsupported.
func (VideoMode) Monitor() (*MonitorHandle, error) {
	return nil, ErrVideoModeUnsupported
}

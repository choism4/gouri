// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/monitor.rs.

package macos

import (
	"bytes"
	"fmt"
	"log/slog"
	"math"
	"strings"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// VideoMode is a display mode of one monitor. It owns a reference to the native mode.
// tao.VideoMode counts the clones and closes it after the last one.
type VideoMode struct {
	size        dpi.PhysicalSize
	bitDepth    uint16
	refreshRate uint16
	monitor     MonitorHandle
	nativeMode  CGDisplayModeRef // retained
}

var _ tao.PlatformVideoMode = (*VideoMode)(nil)

// Equal compares what upstream's PartialEq compares: not the native mode.
func (m *VideoMode) Equal(other tao.PlatformVideoMode) bool {
	o, ok := other.(*VideoMode)
	return ok && m.size == o.size && m.bitDepth == o.bitDepth && m.refreshRate == o.refreshRate && m.monitor.Equal(o.monitor)
}

func (m *VideoMode) String() string {
	return fmt.Sprintf("VideoMode { size: (%d, %d), bit_depth: %d, refresh_rate: %d, monitor: %v }",
		m.size.Width, m.size.Height, m.bitDepth, m.refreshRate, m.monitor)
}

// Close is Drop for NativeDisplayMode. It works on every thread.
func (m *VideoMode) Close() { sys.ModeRelease(m.nativeMode) }

func (m *VideoMode) Size() dpi.PhysicalSize { return m.size }
func (m *VideoMode) BitDepth() uint16       { return m.bitDepth }
func (m *VideoMode) RefreshRate() uint16    { return m.refreshRate }

func (m *VideoMode) Monitor() tao.MonitorHandle { return tao.NewMonitorHandle(m.monitor) }

// MonitorHandle is a CGDirectDisplayID.
//
// The ID changes on video mode change, so it cannot be relied on for comparisons, but
// CGDisplayCreateUUIDFromDisplayID gives a unique identifier that persists even across
// system reboots. Do not compare with ==; use Equal.
//
// The methods work on every thread. What needs the NSScreen runs on the main thread, and
// waits for it, as the methods of a window do; upstream does not check the thread.
type MonitorHandle struct{ id uint32 }

var _ tao.PlatformMonitorHandle = MonitorHandle{}

// Equal compares the UUIDs. Two monitors that are both gone are equal, as upstream.
func (m MonitorHandle) Equal(other tao.PlatformMonitorHandle) bool {
	o, ok := other.(MonitorHandle)
	return ok && m.Compare(o) == 0
}

// Compare orders monitors by UUID, those that are gone first. Upstream compares the
// addresses of the UUID objects, which are the same for the same UUID, and leaks one object
// per comparison to keep it that way. Both orders are stable and neither means anything.
func (m MonitorHandle) Compare(other tao.PlatformMonitorHandle) int {
	a, aOK := sys.DisplayUUID(m.id)
	b, bOK := sys.DisplayUUID(other.(MonitorHandle).id)
	switch {
	case !aOK && !bOK:
		return 0
	case !aOK:
		return -1
	case !bOK:
		return 1
	}
	return bytes.Compare(a[:], b[:])
}

func availableMonitors() []MonitorHandle {
	displays, code := sys.DisplaysActive()
	if code != kCGErrorSuccess {
		return nil
	}
	monitors := make([]MonitorHandle, 0, len(displays))
	for _, display := range displays {
		monitors = append(monitors, MonitorHandle{display})
	}
	return monitors
}

// AvailableMonitors is monitor::available_monitors, for the event loop and the runtime.
func AvailableMonitors() []MonitorHandle { return availableMonitors() }

// PrimaryMonitor is monitor::primary_monitor.
func PrimaryMonitor() MonitorHandle { return primaryMonitor() }

// MonitorFromPoint is monitor::from_point. x and y are in points.
func MonitorFromPoint(x, y float64) (MonitorHandle, bool) { return monitorFromPoint(x, y) }

// NSScreen is MonitorHandleExtMacOS::ns_screen. The caller releases the screen; it is 0 if
// the monitor is gone.
func (m MonitorHandle) NSScreen() ID { return m.nsScreen() }

func primaryMonitor() MonitorHandle { return MonitorHandle{sys.DisplayMain()} }

// monitorFromPoint gets a monitor handle which contains the given point, in Core Graphics
// coordinates.
func monitorFromPoint(x, y float64) (MonitorHandle, bool) {
	for _, monitor := range availableMonitors() {
		// CGRectContainsPoint
		b := sys.DisplayBounds(monitor.id)
		if x >= b.Origin.X && x < b.Origin.X+b.Size.Width && y >= b.Origin.Y && y < b.Origin.Y+b.Size.Height {
			return monitor, true
		}
	}
	return MonitorHandle{}, false
}

func (m MonitorHandle) String() string {
	name, _ := m.Name()
	scaleFactor := m.ScaleFactor()
	return fmt.Sprintf("MonitorHandle { name: %q, native_identifier: %d, size: %v, position: %v, scale_factor: %v }",
		name, m.NativeIdentifier(), m.size(scaleFactor), m.position(scaleFactor), scaleFactor)
}

// Name is made from the model number. It is there also for a monitor that is gone.
func (m MonitorHandle) Name() (string, bool) {
	return fmt.Sprintf("Monitor #%d", sys.DisplayModelNumber(m.id)), true
}

// NativeIdentifier is the CGDirectDisplayID.
func (m MonitorHandle) NativeIdentifier() uint32 { return m.id }

// Size is in physical pixels.
func (m MonitorHandle) Size() dpi.PhysicalSize { return m.size(m.ScaleFactor()) }

func (m MonitorHandle) size(scaleFactor float64) dpi.PhysicalSize {
	size := dpi.LogicalSize{Width: float64(sys.DisplayPixelsWide(m.id)), Height: float64(sys.DisplayPixelsHigh(m.id))}
	return orZero(size.ToPhysicalU32(scaleFactor))
}

// Position is the top left corner in physical pixels of this monitor.
func (m MonitorHandle) Position() dpi.PhysicalPosition { return m.position(m.ScaleFactor()) }

func (m MonitorHandle) position(scaleFactor float64) dpi.PhysicalPosition {
	origin := sys.DisplayBounds(m.id).Origin
	return orZero(dpi.LogicalPosition{X: origin.X, Y: origin.Y}.ToPhysicalI32(scaleFactor))
}

// ScaleFactor is 1 if the screen cannot be found.
func (m MonitorHandle) ScaleFactor() float64 {
	scaleFactor := 1.0
	if err := sys.RunOnMain(func() {
		if screen := m.nsScreen(); screen != 0 {
			defer sys.Release(screen)
			scaleFactor = sys.ScreenBackingScaleFactor(screen)
		}
	}); err != nil {
		slog.Error("tao: no scale factor of a monitor", "err", err)
	}
	return scaleFactor
}

// nominalRefreshRate is what Core Video says about the display.
func (m MonitorHandle) nominalRefreshRate() (int64, error) {
	link, code := sys.DisplayLinkCreate(m.id)
	if code != kCVReturnSuccess {
		return 0, fmt.Errorf("display link of display %d: CVReturn %d", m.id, code)
	}
	time := sys.DisplayLinkNominalRefreshPeriod(link)
	sys.DisplayLinkRelease(link)

	// This value is indefinite if an invalid display link was specified
	if time.Flags&kCVTimeIsIndefinite != 0 || time.TimeValue == 0 {
		return 0, fmt.Errorf("display %d has no refresh period", m.id)
	}
	return int64(time.TimeScale) / time.TimeValue, nil
}

// VideoModes returns the modes of the display; the caller closes each one. Where upstream
// panics, because the display is gone or a pixel encoding is not known, it logs an error and
// returns nothing or leaves out the mode.
func (m MonitorHandle) VideoModes() []tao.VideoMode {
	cvRefreshRate, err := m.nominalRefreshRate()
	if err != nil {
		slog.Error("tao: no video modes", "err", err)
		return nil
	}
	array := sys.DisplayCopyAllModes(m.id)
	if array == 0 {
		slog.Error("tao: failed to get list of display modes", "display", m.id)
		return nil
	}
	modes := make([]CGDisplayModeRef, sys.ArrayCount(array))
	for i := range modes {
		modes[i] = sys.ArrayMode(array, i)
		sys.ModeRetain(modes[i])
	}
	sys.CFRelease(array)

	videoModes := make([]tao.VideoMode, 0, len(modes))
	for _, mode := range modes {
		// CGDisplayModeGetRefreshRate returns 0.0 for any display that
		// isn't a CRT
		refreshRate := int64(math.Round(sys.ModeRefreshRate(mode)))
		if refreshRate <= 0 {
			refreshRate = cvRefreshRate
		}

		bitDepth, ok := bitDepthOf(sys.ModePixelEncoding(mode))
		if !ok {
			slog.Error("tao: unknown pixel encoding", "display", m.id, "encoding", sys.ModePixelEncoding(mode))
			sys.ModeRelease(mode)
			continue
		}
		videoModes = append(videoModes, tao.NewVideoMode(&VideoMode{
			size: dpi.PhysicalSize{
				Width:  uint32(sys.ModePixelWidth(mode)),
				Height: uint32(sys.ModePixelHeight(mode)),
			},
			refreshRate: uint16(refreshRate),
			bitDepth:    bitDepth,
			monitor:     m,
			nativeMode:  mode,
		}))
	}
	return videoModes
}

func bitDepthOf(pixelEncoding string) (uint16, bool) {
	switch {
	case strings.EqualFold(pixelEncoding, io32BitDirectPixels):
		return 32, true
	case strings.EqualFold(pixelEncoding, io16BitDirectPixels):
		return 16, true
	case strings.EqualFold(pixelEncoding, kIO30BitDirectPixels):
		return 30, true
	}
	return 0, false
}

// nsScreen returns the screen of the monitor, owned by the caller, or 0 if it is gone. It is
// for the main thread, and so is releasing the screen.
func (m MonitorHandle) nsScreen() (found ID) {
	// This can be called before the main loop runs, where there is no other pool.
	sys.AutoreleasePool(func() {
		uuid, ok := sys.DisplayUUID(m.id)
		for _, screen := range sys.Screens() {
			if found == 0 {
				if number, has := sys.ScreenNumber(screen); has {
					if other, otherOK := sys.DisplayUUID(number); other == uuid && otherOK == ok {
						found = screen
						continue
					}
				}
			}
			sys.Release(screen)
		}
	})
	return found
}

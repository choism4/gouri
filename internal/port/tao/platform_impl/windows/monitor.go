// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/monitor.rs. Only what
// fullscreen needs: enumeration, names and video mode listing are not here yet.

package windows

import (
	"fmt"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/tao"
)

// VideoMode is a display mode of one monitor.
type VideoMode struct {
	Size            tao.PhysicalSize
	BitDepth        uint16
	RefreshRate     uint16
	Monitor         MonitorHandle
	NativeVideoMode DEVMODEW
}

// Equal compares what upstream's PartialEq compares: not the native mode.
func (m *VideoMode) Equal(o *VideoMode) bool {
	return m.Size == o.Size && m.BitDepth == o.BitDepth && m.RefreshRate == o.RefreshRate && m.Monitor == o.Monitor
}

// MonitorHandle is an HMONITOR.
type MonitorHandle uintptr

func currentMonitor(hwnd HWND) MonitorHandle {
	return sys.MonitorFromWindow(hwnd, MONITOR_DEFAULTTONEAREST)
}

// nativeIdentifier is the device name, NUL terminated for ChangeDisplaySettingsExW.
// Upstream panics when the monitor is gone.
func (m MonitorHandle) nativeIdentifier() ([]uint16, error) {
	info, ok := sys.GetMonitorInfo(m)
	if !ok {
		return nil, fmt.Errorf("monitor %#x is gone", uintptr(m))
	}
	return append(trimNUL(info.SzDevice[:]), 0), nil
}

// Name returns the device name, "" when the monitor is gone.
func (m MonitorHandle) Name() string {
	info, ok := sys.GetMonitorInfo(m)
	if !ok {
		return ""
	}
	return string(utf16.Decode(trimNUL(info.SzDevice[:])))
}

func trimNUL(s []uint16) []uint16 {
	for i, c := range s {
		if c == 0 {
			return append([]uint16(nil), s[:i]...)
		}
	}
	return append([]uint16(nil), s...)
}

// Size returns the monitor size in physical pixels, zero when it is gone.
func (m MonitorHandle) Size() tao.PhysicalSize {
	info, ok := sys.GetMonitorInfo(m)
	if !ok {
		return tao.PhysicalSize{}
	}
	return tao.PhysicalSize{
		Width:  uint32(info.RcMonitor.Right - info.RcMonitor.Left),
		Height: uint32(info.RcMonitor.Bottom - info.RcMonitor.Top),
	}
}

// Position returns the top left corner in physical pixels, zero when it is gone.
func (m MonitorHandle) Position() tao.PhysicalPosition {
	info, ok := sys.GetMonitorInfo(m)
	if !ok {
		return tao.PhysicalPosition{}
	}
	return tao.PhysicalPosition{X: info.RcMonitor.Left, Y: info.RcMonitor.Top}
}

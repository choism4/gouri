// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/device.rs.
//
// Ownership:
// - Display* returned by XOpenDisplay is owned by the spawned goroutine and
//   released once via XCloseDisplay on exit (never on nil/0).
// - Root window XID returned by XDefaultRootWindow is a borrowed server ID.
// - Generic event cookie data returned by XGetEventData == True is freed once
//   with XFreeEventData before processing the next event (departure from
//   upstream to prevent unbounded per-event memory leak).

package linux

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/linux/x11"
)

// RawXEvent is the decoded subset of XEvent read by device.rs.
type RawXEvent struct {
	Type   int32
	Window uint64
	EvType int32
	Detail uint32
}

// XInputDeviceSys abstracts the Xlib + XInput2 calls used by device.rs.
// This package has no XInput device transport yet. Callers must supply one
// that keeps the native event through filtering and cookie release. RawXEvent
// alone cannot be passed to XFilterEvent or XGetEventData.
type XInputDeviceSys interface {
	// OpenXlib opens libX11.so.6 (error names library/symbol if missing).
	OpenXlib() error
	// OpenXInput2 opens libXi.so.6 (error names library/symbol if missing).
	OpenXInput2() error
	// XOpenDisplay returns an owned Display* (0 if X server unavailable, e.g. Wayland without XWayland).
	XOpenDisplay(name string) x11.Display
	// XCloseDisplay closes an owned Display* opened by XOpenDisplay.
	XCloseDisplay(display x11.Display)
	// XDefaultRootWindow returns the borrowed root window XID.
	XDefaultRootWindow(display x11.Display) uint64
	// XISelectEvents registers mask (XI_RawKeyPressMask | XI_RawKeyReleaseMask) on XIAllMasterDevices.
	XISelectEvents(display x11.Display, root uint64, deviceID int32, mask uint32) error
	// XNextEvent blocks for the next XEvent; returns false when the connection ends.
	XNextEvent(display x11.Display) (RawXEvent, bool)
	// XFilterEvent returns true when an event is consumed/discarded by the input method.
	XFilterEvent(ev RawXEvent, window uint64) bool
	// XGetEventData fetches cookie payload for a GenericEvent; true requires XFreeEventData.
	XGetEventData(display x11.Display, ev *RawXEvent) bool
	// XFreeEventData releases cookie payload acquired by XGetEventData.
	XFreeEventData(display x11.Display, ev *RawXEvent)
}

// ErrXOpenDisplayFailed is returned when XOpenDisplay returns null.
var ErrXOpenDisplayFailed = errors.New("device: XOpenDisplay failed")

// SpawnDeviceThread mirrors device::spawn.
// Unlike upstream, missing Xlib/XInput2 or a null display returns an error
// instead of panicking on unwrap(). The goroutine exits cleanly when send
// returns false or XNextEvent ends. The returned channel signals completion.
// It cannot interrupt a blocked XNextEvent.
func SpawnDeviceThread(sys XInputDeviceSys, send func(tao.DeviceEvent) bool) (<-chan struct{}, error) {
	if sys == nil {
		return nil, errors.New("device: XInputDeviceSys is nil")
	}
	if send == nil {
		return nil, errors.New("device: send callback is nil")
	}
	if err := sys.OpenXlib(); err != nil {
		return nil, fmt.Errorf("device: open Xlib: %w", err)
	}
	if err := sys.OpenXInput2(); err != nil {
		return nil, fmt.Errorf("device: open XInput2: %w", err)
	}
	display := sys.XOpenDisplay("")
	if display == 0 {
		return nil, ErrXOpenDisplayFailed
	}

	root := sys.XDefaultRootWindow(display)
	mask := x11.XIRawKeyPressMask | x11.XIRawKeyReleaseMask
	if err := sys.XISelectEvents(display, root, x11.XIAllMasterDevices, mask); err != nil {
		sys.XCloseDisplay(display)
		return nil, fmt.Errorf("device: XISelectEvents: %w", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer sys.XCloseDisplay(display)
		runDeviceLoop(sys, display, send)
	}()
	return done, nil
}

func runDeviceLoop(sys XInputDeviceSys, display x11.Display, send func(tao.DeviceEvent) bool) {
	for {
		ev, ok := sys.XNextEvent(display)
		if !ok {
			return
		}
		// XFilterEvent tells us when an event has been discarded by the input method
		// (compose/pre-edit sequences and duplicate KeyRelease events).
		if sys.XFilterEvent(ev, ev.Window) {
			continue
		}
		if ev.Type != x11.GenericEvent {
			continue
		}
		if !sys.XGetEventData(display, &ev) {
			continue
		}
		shouldBreak := handleGenericEvent(ev, send)
		sys.XFreeEventData(display, &ev)
		if shouldBreak {
			return
		}
	}
}

func handleGenericEvent(ev RawXEvent, send func(tao.DeviceEvent) bool) bool {
	var state tao.ElementState
	switch ev.EvType {
	case x11.XIRawKeyPress:
		state = tao.ElementStatePressed
	case x11.XIRawKeyRelease:
		state = tao.ElementStateReleased
	default:
		return false
	}
	raw := tao.RawKeyEvent{
		PhysicalKey: KeyCodeFromScancode(ev.Detail),
		State:       state,
	}
	if !send(tao.DeviceEventKey{Event: raw}) {
		slog.Info("Failed to send device event since receiver is closed. Closing x11 thread along with it")
		return true
	}
	return false
}

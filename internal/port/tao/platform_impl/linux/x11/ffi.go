// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/x11/ffi.rs.

package x11

import "fmt"

// Cursor mirrors x11_dl::xlib::Cursor (XID).
type Cursor = uint64

// Display mirrors the opaque x11_dl::xlib::Display pointer target.
type Display = uintptr

// XErrorEvent mirrors the fields of x11_dl::xlib::XErrorEvent used by XErrorHandler.
type XErrorEvent struct {
	Type        int32
	Display     Display
	ResourceID  uint64
	Serial      uint64
	ErrorCode   uint8
	RequestCode uint8
	MinorCode   uint8
}

// XEventType constants used by device.rs and Xlib.
const (
	GenericEvent        int32  = 35
	XIRawKeyPress       int32  = 13
	XIRawKeyRelease     int32  = 14
	XIRawKeyPressMask   uint32 = 1 << 13
	XIRawKeyReleaseMask uint32 = 1 << 14
	XIAllMasterDevices  int32  = 1
	True                int32  = 1
)

// OpenError mirrors x11_dl::error::OpenError.
type OpenError struct {
	Library string
	Symbol  string
	Cause   error
}

// Error implements error with the library (and optional symbol) name.
func (e *OpenError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Symbol != "" {
		if e.Cause != nil {
			return fmt.Sprintf("x11: library %s symbol %s: %v", e.Library, e.Symbol, e.Cause)
		}
		return fmt.Sprintf("x11: library %s symbol %s unavailable", e.Library, e.Symbol)
	}
	if e.Cause != nil {
		return fmt.Sprintf("x11: library %s: %v", e.Library, e.Cause)
	}
	return fmt.Sprintf("x11: library %s unavailable", e.Library)
}

// Unwrap returns the underlying loader error.
func (e *OpenError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// Xlib abstracts x11_dl::xlib::Xlib.
type Xlib interface {
	// XInitThreads initializes Xlib thread support.
	XInitThreads() int32
	// XSetErrorHandler installs errorHandler and returns the previous handler.
	XSetErrorHandler(handler XErrorHandler) XErrorHandler
	// XOpenDisplay opens an owned Display* (caller must close once with XCloseDisplay).
	XOpenDisplay(name string) Display
	// XConnectionNumber returns the borrowed X11 socket fd associated with display.
	XConnectionNumber(display Display) int32
	// XCloseDisplay closes an owned Display* opened by XOpenDisplay.
	XCloseDisplay(display Display) int32
	// XDefaultRootWindow returns the root window XID (borrowed server ID, never freed).
	XDefaultRootWindow(display Display) uint64
}

// Xrandr220 abstracts x11_dl::xrandr::Xrandr_2_2_0.
type Xrandr220 interface{}

// Xrandr abstracts x11_dl::xrandr::Xrandr (RandR 1.5+).
type Xrandr interface{}

// Xcursor abstracts x11_dl::xcursor::Xcursor.
type Xcursor interface{}

// XInput2 abstracts x11_dl::xinput2::XInput2.
type XInput2 interface{}

// XlibXCB abstracts x11_dl::xlib_xcb::Xlib_xcb.
type XlibXCB interface{}

// Xrender abstracts x11_dl::xrender::Xrender.
type Xrender interface{}

// Loader opens the X11 shared libraries required by XConnection.
type Loader interface {
	OpenXlib() (Xlib, error)
	OpenXcursor() (Xcursor, error)
	OpenXrandr220() (Xrandr220, error)
	OpenXrandr15() (Xrandr, error)
	OpenXInput2() (XInput2, error)
	OpenXlibXCB() (XlibXCB, error)
	OpenXrender() (Xrender, error)
}

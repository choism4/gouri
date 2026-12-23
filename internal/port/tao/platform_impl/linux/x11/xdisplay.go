// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/x11/xdisplay.rs.
//
// Ownership:
// - XConnection owns `Display` returned by XOpenDisplay; Close() calls
//   XCloseDisplay exactly once (idempotent under mutex).
// - `X11FD` is borrowed from `Display` and becomes invalid once Close() runs.
// - `CursorCache` stores XIDs created against `Display`; callers manage cursor
//   lifetime before closing the connection.

package x11

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/tao"
)

// XErrorHandler mirrors xdisplay::XErrorHandler.
type XErrorHandler func(display Display, event *XErrorEvent) int32

// XConnection mirrors tao::platform_impl::linux::x11::XConnection.
type XConnection struct{ *connectionState }
type connectionState struct {
	handler     *atomic.Pointer[XErrorHandler]
	Xlib        Xlib
	Xrandr      Xrandr220
	Xrandr15    Xrandr // nil if XRandR 1.5 could not be opened
	Xcursor     Xcursor
	XInput2     XInput2
	XlibXCB     XlibXCB
	Xrender     Xrender
	Display     Display // owned; released once in Close()
	X11FD       int32   // borrowed from Display
	LatestError *XError
	CursorCache map[*tao.CursorIcon]Cursor

	mu     sync.Mutex
	closed bool
}

// NewXConnection mirrors XConnection::new.
// It opens each X11 library via loader (treating missing XRandR 1.5 as optional,
// matching upstream `.ok()`), calls XInitThreads and XSetErrorHandler, opens a
// display, and reads its connection fd.
func NewXConnection(loader Loader, errorHandler XErrorHandler) (*XConnection, error) {
	if loader == nil {
		return nil, &XNotSupportedError{
			Kind:    XNotSupportedLibraryOpenError,
			OpenErr: &OpenError{Library: "libX11.so.6", Cause: fmt.Errorf("loader is nil")},
		}
	}
	xlib, err := loader.OpenXlib()
	if err != nil {
		return nil, xNotSupportedFromErr(err)
	}
	xcursor, err := loader.OpenXcursor()
	if err != nil {
		return nil, xNotSupportedFromErr(err)
	}
	xrandr, err := loader.OpenXrandr220()
	if err != nil {
		return nil, xNotSupportedFromErr(err)
	}
	xrandr15, err := loader.OpenXrandr15()
	if err != nil {
		xrandr15 = nil // optional: mirrors ffi::Xrandr::open().ok()
	}
	xinput2, err := loader.OpenXInput2()
	if err != nil {
		return nil, xNotSupportedFromErr(err)
	}
	xlibXCB, err := loader.OpenXlibXCB()
	if err != nil {
		return nil, xNotSupportedFromErr(err)
	}
	xrender, err := loader.OpenXrender()
	if err != nil {
		return nil, xNotSupportedFromErr(err)
	}

	xlib.XInitThreads()
	// The native slot is process-wide. Invalidate this registration without
	// resetting a newer connection's handler or retaining a closed owner.
	slot := new(atomic.Pointer[XErrorHandler])
	if errorHandler == nil {
		xlib.XSetErrorHandler(nil)
	} else {
		slot.Store(&errorHandler)
		xlib.XSetErrorHandler(func(d Display, e *XErrorEvent) int32 {
			if fn := slot.Load(); fn != nil {
				return (*fn)(d, e)
			}
			return 0
		})
	}

	display := xlib.XOpenDisplay("")
	if display == 0 {
		slot.Store(nil)
		return nil, &XNotSupportedError{Kind: XNotSupportedXOpenDisplayFailed}
	}
	fd := xlib.XConnectionNumber(display)

	return &XConnection{&connectionState{handler: slot,
		Xlib:        xlib,
		Xrandr:      xrandr,
		Xrandr15:    xrandr15,
		Xcursor:     xcursor,
		XInput2:     xinput2,
		XlibXCB:     xlibXCB,
		Xrender:     xrender,
		Display:     display,
		X11FD:       fd,
		CursorCache: make(map[*tao.CursorIcon]Cursor),
	}}, nil
}

// CheckErrors mirrors XConnection::check_errors (takes and clears LatestError).
func (c *XConnection) CheckErrors() error {
	if c == nil || c.connectionState == nil {
		return nil
	}
	c.mu.Lock()
	err := c.LatestError
	c.LatestError = nil
	c.mu.Unlock()
	if err != nil {
		return err
	}
	return nil
}

// SetLatestError records an XError under the connection mutex (used by error handlers).
func (c *XConnection) SetLatestError(err *XError) {
	if c == nil || c.connectionState == nil {
		return
	}
	c.mu.Lock()
	c.LatestError = err
	c.mu.Unlock()
}

// IgnoreError mirrors XConnection::ignore_error.
func (c *XConnection) IgnoreError() {
	if c == nil || c.connectionState == nil {
		return
	}
	c.mu.Lock()
	c.LatestError = nil
	c.mu.Unlock()
}

// String mirrors <XConnection as fmt::Debug>::fmt.
func (c *XConnection) String() string {
	if c == nil || c.connectionState == nil {
		return "0x0"
	}
	return fmt.Sprintf("0x%x", c.Display)
}

// Close mirrors <XConnection as Drop>::drop. Safe to call more than once.
func (c *XConnection) Close() {
	if c == nil || c.connectionState == nil {
		return
	}
	c.mu.Lock()
	if c.closed || c.Display == 0 || c.Xlib == nil {
		c.closed = true
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.handler.Store(nil)
	d := c.Display
	c.Display = 0
	c.X11FD = -1
	xlib := c.Xlib
	c.mu.Unlock()
	xlib.XCloseDisplay(d)
}

// XError mirrors xdisplay::XError.
type XError struct {
	Description string
	ErrorCode   uint8
	RequestCode uint8
	MinorCode   uint8
}

// Error implements error with the exact upstream Display format.
func (e *XError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return fmt.Sprintf(
		"X error: %s (code: %d, request code: %d, minor code: %d)",
		e.Description, e.ErrorCode, e.RequestCode, e.MinorCode,
	)
}

// XNotSupportedKind distinguishes XNotSupported variants.
type XNotSupportedKind uint8

const (
	XNotSupportedLibraryOpenError XNotSupportedKind = iota + 1
	XNotSupportedXOpenDisplayFailed
)

// XNotSupportedError mirrors xdisplay::XNotSupported.
type XNotSupportedError struct {
	Kind    XNotSupportedKind
	OpenErr *OpenError
}

func xNotSupportedFromErr(err error) *XNotSupportedError {
	if oe, ok := err.(*OpenError); ok {
		return &XNotSupportedError{Kind: XNotSupportedLibraryOpenError, OpenErr: oe}
	}
	return &XNotSupportedError{
		Kind:    XNotSupportedLibraryOpenError,
		OpenErr: &OpenError{Cause: err},
	}
}

// Description mirrors XNotSupported::description.
func (e *XNotSupportedError) Description() string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case XNotSupportedLibraryOpenError:
		return "Failed to load one of xlib's shared libraries"
	case XNotSupportedXOpenDisplayFailed:
		return "Failed to open connection to X server"
	default:
		return "Failed to open connection to X server"
	}
}

// Unwrap mirrors <XNotSupported as Error>::source.
func (e *XNotSupportedError) Unwrap() error {
	if e == nil || e.Kind != XNotSupportedLibraryOpenError || e.OpenErr == nil {
		return nil
	}
	return e.OpenErr
}

// Error implements error mirroring <XNotSupported as fmt::Display>::fmt.
func (e *XNotSupportedError) Error() string {
	return e.Description()
}

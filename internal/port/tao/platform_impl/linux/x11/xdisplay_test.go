// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package x11

import (
	"errors"
	"strings"
	"testing"
)

type fakeXlib struct {
	initCalled int
	setErr     int
	openDisp   Display
	fd         int32
	closed     []Display
}

func (f *fakeXlib) XInitThreads() int32                          { f.initCalled++; return 1 }
func (f *fakeXlib) XSetErrorHandler(XErrorHandler) XErrorHandler { f.setErr++; return nil }
func (f *fakeXlib) XOpenDisplay(string) Display                  { return f.openDisp }
func (f *fakeXlib) XConnectionNumber(Display) int32              { return f.fd }
func (f *fakeXlib) XCloseDisplay(d Display) int32                { f.closed = append(f.closed, d); return 0 }
func (f *fakeXlib) XDefaultRootWindow(Display) uint64            { return 1 }

type fakeLoader struct {
	xlib        Xlib
	xlibErr     error
	cursorErr   error
	randr220Err error
	randr15Err  error
	xiErr       error
	xcbErr      error
	renderErr   error
}

func (l fakeLoader) OpenXlib() (Xlib, error)           { return l.xlib, l.xlibErr }
func (l fakeLoader) OpenXcursor() (Xcursor, error)     { return uintptr(1), l.cursorErr }
func (l fakeLoader) OpenXrandr220() (Xrandr220, error) { return uintptr(2), l.randr220Err }
func (l fakeLoader) OpenXrandr15() (Xrandr, error)     { return uintptr(3), l.randr15Err }
func (l fakeLoader) OpenXInput2() (XInput2, error)     { return uintptr(4), l.xiErr }
func (l fakeLoader) OpenXlibXCB() (XlibXCB, error)     { return uintptr(5), l.xcbErr }
func (l fakeLoader) OpenXrender() (Xrender, error)     { return uintptr(6), l.renderErr }

func TestXConnectionLifecycleAndErrors(t *testing.T) {
	// Missing Xlib reports library name.
	_, err := NewXConnection(fakeLoader{xlibErr: &OpenError{Library: "libX11.so.6"}}, nil)
	var ns *XNotSupportedError
	if !errors.As(err, &ns) || ns.Kind != XNotSupportedLibraryOpenError || !strings.Contains(ns.Unwrap().Error(), "libX11.so.6") {
		t.Fatalf("missing xlib err = %v", err)
	}
	if ns.Error() != "Failed to load one of xlib's shared libraries" {
		t.Fatalf("unexpected description: %q", ns.Error())
	}

	// Optional XRandR 1.5 failure is tolerated.
	fx := &fakeXlib{openDisp: 0x1234, fd: 42}
	conn, err := NewXConnection(fakeLoader{xlib: fx, randr15Err: &OpenError{Library: "libXrandr.so.2", Symbol: "XRRGetMonitors"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if conn.Xrandr15 != nil || conn.Display != 0x1234 || conn.X11FD != 42 || fx.initCalled != 1 || fx.setErr != 1 {
		t.Fatalf("unexpected conn=%+v fx=%+v", conn, fx)
	}
	if conn.String() != "0x1234" {
		t.Fatalf("String = %q", conn.String())
	}

	// Error check/clear/ignore.
	if err := conn.CheckErrors(); err != nil {
		t.Fatal(err)
	}
	xe := &XError{Description: "BadWindow", ErrorCode: 3, RequestCode: 10, MinorCode: 0}
	if xe.Error() != "X error: BadWindow (code: 3, request code: 10, minor code: 0)" {
		t.Fatalf("XError.Error() = %q", xe.Error())
	}
	conn.SetLatestError(xe)
	if got := conn.CheckErrors(); got == nil || got.Error() != xe.Error() {
		t.Fatalf("CheckErrors got %v", got)
	}
	if err := conn.CheckErrors(); err != nil {
		t.Fatalf("second CheckErrors must be nil, got %v", err)
	}
	conn.SetLatestError(xe)
	conn.IgnoreError()
	if err := conn.CheckErrors(); err != nil {
		t.Fatalf("CheckErrors after IgnoreError must be nil, got %v", err)
	}

	// Close is idempotent (released exactly once).
	conn.Close()
	conn.Close()
	if len(fx.closed) != 1 || fx.closed[0] != 0x1234 {
		t.Fatalf("XCloseDisplay calls = %v", fx.closed)
	}

	// XOpenDisplay returning 0 maps to XNotSupportedXOpenDisplayFailed.
	_, err = NewXConnection(fakeLoader{xlib: &fakeXlib{openDisp: 0}}, nil)
	if !errors.As(err, &ns) || ns.Kind != XNotSupportedXOpenDisplayFailed || ns.Unwrap() != nil {
		t.Fatalf("open display failed err = %v", err)
	}
	if ns.Error() != "Failed to open connection to X server" {
		t.Fatalf("unexpected desc: %q", ns.Error())
	}
	// Missing required libraries all fail with LibraryOpenError naming library.
	for name, l := range map[string]fakeLoader{
		"libXcursor.so.1": {xlib: &fakeXlib{openDisp: 1}, cursorErr: &OpenError{Library: "libXcursor.so.1"}},
		"libXrandr.so.2":  {xlib: &fakeXlib{openDisp: 1}, randr220Err: &OpenError{Library: "libXrandr.so.2"}},
		"libXi.so.6":      {xlib: &fakeXlib{openDisp: 1}, xiErr: &OpenError{Library: "libXi.so.6"}},
		"libX11-xcb.so.1": {xlib: &fakeXlib{openDisp: 1}, xcbErr: &OpenError{Library: "libX11-xcb.so.1"}},
		"libXrender.so.1": {xlib: &fakeXlib{openDisp: 1}, renderErr: &OpenError{Library: "libXrender.so.1"}},
	} {
		if _, err := NewXConnection(l, nil); err == nil || !errors.As(err, &ns) || !strings.Contains(ns.Unwrap().Error(), name) {
			t.Fatalf("library %s error = %v", name, err)
		}
	}
}

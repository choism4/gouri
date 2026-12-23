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
	handler    XErrorHandler
	setErr     int
	openDisp   Display
	fd         int32
	closed     []Display
}

func (f *fakeXlib) XInitThreads() int32 { f.initCalled++; return 1 }
func (f *fakeXlib) XSetErrorHandler(h XErrorHandler) XErrorHandler {
	f.handler = h
	f.setErr++
	return nil
}
func (f *fakeXlib) XOpenDisplay(string) Display       { return f.openDisp }
func (f *fakeXlib) XConnectionNumber(Display) int32   { return f.fd }
func (f *fakeXlib) XCloseDisplay(d Display) int32     { f.closed = append(f.closed, d); return 0 }
func (f *fakeXlib) XDefaultRootWindow(Display) uint64 { return 1 }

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

func TestOwnedDisplay(t *testing.T) {
	lib := &fakeXlib{openDisp: 41}
	loader := fakeLoader{xlib: lib}
	a, err := NewXConnection(loader, func(Display, *XErrorEvent) int32 { return 1 })
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	lib.openDisp = 42
	b, err := NewXConnection(loader, func(Display, *XErrorEvent) int32 { return 2 })
	if err != nil {
		t.Fatal(err)
	}
	alias := *b
	alias.Close()
	b.Close()
	if len(lib.closed) != 1 || lib.closed[0] != 42 || b.Display != 0 || b.X11FD != -1 || !b.closed {
		t.Fatalf("bad close: %v", lib.closed)
	}
	if lib.handler == nil || lib.handler(a.Display, nil) != 2 {
		t.Fatal("closing B lost the process handler on A")
	}
	lib.openDisp = 0
	if _, err := NewXConnection(loader, func(Display, *XErrorEvent) int32 { return 3 }); err == nil {
		t.Fatal("expected failed open")
	}
	if lib.handler == nil || lib.handler(a.Display, nil) != 3 {
		t.Fatal("failed open lost the latest handler on A")
	}
	if _, err := NewXConnection(loader, nil); err == nil || lib.handler != nil {
		t.Fatal("explicit nil must restore the default")
	}
}

func TestOneTrampoline(t *testing.T) {
	var r handlerRegistry
	made := 0
	var trampoline XErrorHandler
	create := func(h XErrorHandler) uintptr { made++; trampoline = h; return 9 }
	var installed uintptr
	set := func(p uintptr) uintptr { installed = p; return 0 }
	for i := int32(1); i <= 5000; i++ {
		prev := r.install(func(Display, *XErrorEvent) int32 { return i }, set, create)
		if i == 1 && prev != nil || i > 1 && (prev == nil || prev(0, nil) != i-1) {
			t.Fatal("wrong previous handler", i)
		}
		if installed != 9 || trampoline(0, nil) != i {
			t.Fatal(i)
		}
	}
	r.install(func(Display, *XErrorEvent) int32 { panic("callback") }, set, create)
	if trampoline(0, nil) != 0 {
		t.Fatal("panic crossed callback")
	}
	r.install(nil, set, create)
	if made != 1 || installed != 0 || trampoline(0, nil) != 0 {
		t.Fatal(made, installed)
	}
}

func TestLoadTables(t *testing.T) {
	for _, tc := range []struct {
		spec   *librarySpec
		count  int
		absent string
	}{
		{&xlibSpec, 767, "XCloseDisplay"}, {&xcursorSpec, 59, "XcursorImageDestroy"},
		{&old_xrandrSpec, 65, "XRRGetScreenInfo"}, {&xrandrSpec, 70, "XRRFreeMonitors"},
		{&xinput2Spec, 34, "XISelectEvents"}, {&xlib_xcbSpec, 2, "XGetXCBConnection"},
		{&xrenderSpec, 44, "XRenderFreePicture"},
	} {
		opens, closes, lookups := 0, 0, 0
		missing := tc.absent
		c := libraryCache{open: func(name string) (uintptr, error) {
			opens++
			if tc.spec == &old_xrandrSpec && name != "libXrandr.so.2.2.0" {
				t.Fatal(name)
			}
			return 42, nil
		},
			close: func(uintptr) error { closes++; return nil },
			lookup: func(_ uintptr, s string) (uintptr, error) {
				lookups++
				if s == missing {
					return 0, nil
				}
				return 1, nil
			}}
		if _, err := c.load(tc.spec); err == nil || !strings.Contains(err.Error(), missing) {
			t.Fatal(missing, err)
		}
		missing = ""
		lookups = 0
		for i := 0; i < 100; i++ {
			if h, err := c.load(tc.spec); err != nil || h != 42 {
				t.Fatal(h, err)
			}
		}
		if opens != 2 || closes != 1 || lookups != tc.count || len(c.handles) != 1 {
			t.Fatal(opens, closes, lookups)
		}
	}
}

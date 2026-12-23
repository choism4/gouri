//go:build linux && !android

// Real purego loader for X11 shared libraries used by xdisplay.go.
//
// Ownership:
// - dlopen handles live for the process lifetime; each library loads
//   independently and publishes bindings only after every symbol resolves.
// - XOpenDisplay returns an owned Display* released once by XConnection.Close().

package x11

import (
	"sync"

	"github.com/ebitengine/purego"
)

func defaultLoader() Loader { return puregoLoader{} }

type puregoLoader struct{}

func openLib(name string) (uintptr, error) {
	h, err := purego.Dlopen(name, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return 0, &OpenError{Library: name, Cause: err}
	}
	return h, nil
}

func bindSym(fptr any, h uintptr, lib, sym string) error {
	addr, err := purego.Dlsym(h, sym)
	if err != nil {
		return &OpenError{Library: lib, Symbol: sym, Cause: err}
	}
	if addr == 0 {
		return &OpenError{Library: lib, Symbol: sym}
	}
	purego.RegisterFunc(fptr, addr)
	return nil
}

type puregoXlib struct {
	initThreads      func() int32
	setErrorHandler  func(cb uintptr) uintptr
	openDisplay      func(name uintptr) Display
	connectionNumber func(display Display) int32
	closeDisplay     func(display Display) int32
	defaultRootWin   func(display Display) uint64
}

func (p *puregoXlib) XInitThreads() int32 { return p.initThreads() }

func (p *puregoXlib) XSetErrorHandler(handler XErrorHandler) XErrorHandler {
	if handler == nil {
		p.setErrorHandler(0)
		return nil
	}
	// Note: purego callback slots are limited; upstream registers a process-wide
	// handler once. Callers needing custom per-error hooks should install once.
	cb := purego.NewCallback(func(d Display, ev *XErrorEvent) int32 {
		return handler(d, ev)
	})
	p.setErrorHandler(cb)
	return nil
}

func (p *puregoXlib) XOpenDisplay(name string) Display {
	if name == "" {
		return p.openDisplay(0)
	}
	return p.openDisplay(0)
}

func (p *puregoXlib) XConnectionNumber(display Display) int32 {
	if display == 0 {
		return -1
	}
	return p.connectionNumber(display)
}

func (p *puregoXlib) XCloseDisplay(display Display) int32 {
	if display == 0 {
		return 0
	}
	return p.closeDisplay(display)
}

func (p *puregoXlib) XDefaultRootWindow(display Display) uint64 {
	if display == 0 {
		return 0
	}
	return p.defaultRootWin(display)
}

var (
	xlibOnce sync.Once
	xlibVal  *puregoXlib
	xlibErr  error
)

func (puregoLoader) OpenXlib() (Xlib, error) {
	xlibOnce.Do(func() {
		const lib = "libX11.so.6"
		h, err := openLib(lib)
		if err != nil {
			xlibErr = err
			return
		}
		var b puregoXlib
		if err := bindSym(&b.initThreads, h, lib, "XInitThreads"); err != nil {
			xlibErr = err
			return
		}
		if err := bindSym(&b.setErrorHandler, h, lib, "XSetErrorHandler"); err != nil {
			xlibErr = err
			return
		}
		if err := bindSym(&b.openDisplay, h, lib, "XOpenDisplay"); err != nil {
			xlibErr = err
			return
		}
		if err := bindSym(&b.connectionNumber, h, lib, "XConnectionNumber"); err != nil {
			xlibErr = err
			return
		}
		if err := bindSym(&b.closeDisplay, h, lib, "XCloseDisplay"); err != nil {
			xlibErr = err
			return
		}
		if err := bindSym(&b.defaultRootWin, h, lib, "XDefaultRootWindow"); err != nil {
			xlibErr = err
			return
		}
		xlibVal = &b
	})
	if xlibErr != nil {
		return nil, xlibErr
	}
	return xlibVal, nil
}

func (puregoLoader) OpenXcursor() (Xcursor, error) {
	h, err := openLib("libXcursor.so.1")
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (puregoLoader) OpenXrandr220() (Xrandr220, error) {
	h, err := openLib("libXrandr.so.2")
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (puregoLoader) OpenXrandr15() (Xrandr, error) {
	const lib = "libXrandr.so.2"
	h, err := openLib(lib)
	if err != nil {
		return nil, err
	}
	if _, err := purego.Dlsym(h, "XRRGetMonitors"); err != nil {
		return nil, &OpenError{Library: lib, Symbol: "XRRGetMonitors", Cause: err}
	}
	return h, nil
}

func (puregoLoader) OpenXInput2() (XInput2, error) {
	const lib = "libXi.so.6"
	h, err := openLib(lib)
	if err != nil {
		return nil, err
	}
	if _, err := purego.Dlsym(h, "XISelectEvents"); err != nil {
		return nil, &OpenError{Library: lib, Symbol: "XISelectEvents", Cause: err}
	}
	return h, nil
}

func (puregoLoader) OpenXlibXCB() (XlibXCB, error) {
	const lib = "libX11-xcb.so.1"
	h, err := openLib(lib)
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (puregoLoader) OpenXrender() (Xrender, error) {
	const lib = "libXrender.so.1"
	h, err := openLib(lib)
	if err != nil {
		return nil, err
	}
	return h, nil
}

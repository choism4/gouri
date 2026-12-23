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

var nativeLibraries = libraryCache{
	open:   func(name string) (uintptr, error) { return purego.Dlopen(name, purego.RTLD_LAZY|purego.RTLD_GLOBAL) },
	lookup: purego.Dlsym, close: purego.Dlclose,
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
	openDisplay      func(name *byte) Display
	connectionNumber func(display Display) int32
	closeDisplay     func(display Display) int32
	defaultRootWin   func(display Display) uint64
}

func (p *puregoXlib) XInitThreads() int32 { return p.initThreads() }

var processErrors handlerRegistry

func (p *puregoXlib) XSetErrorHandler(handler XErrorHandler) XErrorHandler {
	return processErrors.install(handler, p.setErrorHandler, func(fn XErrorHandler) uintptr { return purego.NewCallback(fn) })
}

func (p *puregoXlib) XOpenDisplay(name string) Display {
	if name == "" {
		return p.openDisplay(nil)
	}
	buf := append([]byte(name), 0)
	return p.openDisplay(&buf[0])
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
	xlibMu  sync.Mutex
	xlibVal *puregoXlib
)

func (puregoLoader) OpenXlib() (Xlib, error) {
	xlibMu.Lock()
	defer xlibMu.Unlock()
	if xlibVal != nil {
		return xlibVal, nil
	}
	h, err := nativeLibraries.load(&xlibSpec)
	if err != nil {
		return nil, err
	}
	var b puregoXlib
	for _, sym := range []struct {
		fn   any
		name string
	}{
		{&b.initThreads, "XInitThreads"}, {&b.setErrorHandler, "XSetErrorHandler"},
		{&b.openDisplay, "XOpenDisplay"}, {&b.connectionNumber, "XConnectionNumber"},
		{&b.closeDisplay, "XCloseDisplay"}, {&b.defaultRootWin, "XDefaultRootWindow"},
	} {
		if err := bindSym(sym.fn, h, xlibSpec.names[0], sym.name); err != nil {
			return nil, err
		}
	}
	xlibVal = &b
	return xlibVal, nil
}

func (puregoLoader) OpenXcursor() (Xcursor, error) {
	h, err := nativeLibraries.load(&xcursorSpec)
	if err != nil {
		return nil, err
	}
	return h, nil
}
func (puregoLoader) OpenXrandr220() (Xrandr220, error) {
	h, err := nativeLibraries.load(&old_xrandrSpec)
	if err != nil {
		return nil, err
	}
	return h, nil
}
func (puregoLoader) OpenXrandr15() (Xrandr, error) {
	h, err := nativeLibraries.load(&xrandrSpec)
	if err != nil {
		return nil, err
	}
	return h, nil
}
func (puregoLoader) OpenXInput2() (XInput2, error) {
	h, err := nativeLibraries.load(&xinput2Spec)
	if err != nil {
		return nil, err
	}
	return h, nil
}
func (puregoLoader) OpenXlibXCB() (XlibXCB, error) {
	h, err := nativeLibraries.load(&xlib_xcbSpec)
	if err != nil {
		return nil, err
	}
	return h, nil
}
func (puregoLoader) OpenXrender() (Xrender, error) {
	h, err := nativeLibraries.load(&xrenderSpec)
	if err != nil {
		return nil, err
	}
	return h, nil
}

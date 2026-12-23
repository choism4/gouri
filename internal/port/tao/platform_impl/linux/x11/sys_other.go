//go:build !linux || android

// Non-Linux stub for x11.DefaultLoader.

package x11

import "errors"

var errNotLinux = errors.New("x11 is only available on Linux desktop")

func defaultLoader() Loader { return unsupportedLoader{} }

type unsupportedLoader struct{}

func (unsupportedLoader) OpenXlib() (Xlib, error) {
	return nil, &OpenError{Library: "libX11.so.6", Cause: errNotLinux}
}
func (unsupportedLoader) OpenXcursor() (Xcursor, error) {
	return nil, &OpenError{Library: "libXcursor.so.1", Cause: errNotLinux}
}
func (unsupportedLoader) OpenXrandr220() (Xrandr220, error) {
	return nil, &OpenError{Library: "libXrandr.so.2", Cause: errNotLinux}
}
func (unsupportedLoader) OpenXrandr15() (Xrandr, error) {
	return nil, &OpenError{Library: "libXrandr.so.2", Cause: errNotLinux}
}
func (unsupportedLoader) OpenXInput2() (XInput2, error) {
	return nil, &OpenError{Library: "libXi.so.6", Cause: errNotLinux}
}
func (unsupportedLoader) OpenXlibXCB() (XlibXCB, error) {
	return nil, &OpenError{Library: "libX11-xcb.so.1", Cause: errNotLinux}
}
func (unsupportedLoader) OpenXrender() (Xrender, error) {
	return nil, &OpenError{Library: "libXrender.so.1", Cause: errNotLinux}
}

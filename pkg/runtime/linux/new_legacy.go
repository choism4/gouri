//go:build linux && !gouri_port

package linux

// NewApp creates a new Linux Gouri runtime App and dynamically loads the GTK3
// and WebKitGTK shared libraries (preferring WebKit2GTK 4.1 with 4.0 fallback).
func NewApp(opts ...Option) (*App, error) { return newNativeApp(opts...) }

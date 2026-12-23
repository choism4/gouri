//go:build darwin && !ios && !gouri_port

package darwin

// NewApp creates a new macOS Gouri runtime App and loads required Cocoa/WebKit frameworks.
func NewApp(opts ...Option) (*App, error) { return newNativeApp(opts...) }

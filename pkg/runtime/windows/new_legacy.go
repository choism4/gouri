//go:build windows && !gouri_port

package windows

// NewApp creates a new Windows Gouri runtime App.
func NewApp(opts ...Option) (*App, error) { return newNativeApp(opts...) }

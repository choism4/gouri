//go:build android && gouri_port

package linux

// Android also matches Linux build constraints. Keep the direct constructor
// available for a named refusal without linking the GTK desktop runtime.
// No App value is returned until the mobile adapter exists.
type App struct{}

// Option preserves the variadic constructor signature.
type Option func(*App)

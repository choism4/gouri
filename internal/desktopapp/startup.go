//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// Startup contains application builder settings applied before the first
// window exists. A nil field retains the builder's original default.
type Startup struct {
	AnyThread                  bool
	InvokeSystem               *string
	InvokeInitializationScript string
	DeviceEventFilter          *rt.DeviceEventFilter
	MacOSDefaultMenu           *bool
	ActivateIgnoringOtherApps  *bool
}

// WithStartup configures the native builder, including the initialization
// code that must precede metadata, plugin scripts and user page scripts.
func WithStartup(settings Startup) Option {
	return func(a *App) { a.set.startup = settings }
}

func (s Startup) apply(b *tauri.Builder) (*tauri.Builder, error) {
	var err error
	if s.InvokeSystem != nil {
		b, err = b.InvokeSystem(*s.InvokeSystem)
	}
	if err == nil && s.InvokeInitializationScript != "" {
		b, err = b.AppendInvokeInitializationScript(s.InvokeInitializationScript)
	}
	if err == nil && s.DeviceEventFilter != nil {
		b, err = b.DeviceEventFilter(*s.DeviceEventFilter)
	}
	if err == nil && s.MacOSDefaultMenu != nil {
		b, err = b.EnableMacOSDefaultMenu(*s.MacOSDefaultMenu)
	}
	if err == nil && s.ActivateIgnoringOtherApps != nil {
		b, err = b.ActivateIgnoringOtherApps(*s.ActivateIgnoringOtherApps)
	}
	return b, err
}

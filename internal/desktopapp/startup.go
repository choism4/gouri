//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"slices"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// Startup contains application builder settings applied before the first
// window exists. A nil field retains the builder's original default.
type Startup struct {
	trayIcon                   *image.Image
	overrideTray               bool
	defaultIcon                *image.Image
	overrideIcon               bool
	AnyThread                  bool
	InvokeSystem               *string
	InvokeInitializationScript string
	DeviceEventFilter          *rt.DeviceEventFilter
	MacOSDefaultMenu           *bool
	ActivateIgnoringOtherApps  *bool
}

// SetDefaultWindowIcon distinguishes clearing the icon from retaining the
// one supplied by the generated context or Windows application resource.
func (s *Startup) SetDefaultWindowIcon(icon *image.Image) {
	s.defaultIcon = nil
	s.overrideIcon = true
	if icon != nil {
		owned := icon.ToOwned()
		s.defaultIcon = &owned
	}
}

// SetTrayIconImage changes the configured tray without adding a new one.
func (s *Startup) SetTrayIconImage(icon *image.Image) {
	s.overrideTray = true
	s.trayIcon = nil
	if icon != nil {
		owned := icon.ToOwned()
		s.trayIcon = &owned
	}
}

func (s Startup) applyWindowIcon(ctx *tauri.Context) {
	if !s.overrideIcon {
		return
	}
	ctx.DefaultIcon = nil
	if s.defaultIcon != nil {
		i := s.defaultIcon
		ctx.DefaultIcon = &rt.Icon{RGBA: slices.Clone(i.RGBA()), Width: i.Width(), Height: i.Height()}
	}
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

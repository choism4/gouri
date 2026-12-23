// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/lib.rs: WindowBuilderWrapper.
//
// Changed in form, not in behaviour:
//   - The builder knows its System, as the cfg attributes and icons depend on it.
//   - A setter that upstream has on some systems only does nothing on the others.

package tauriruntimewry

import (
	"fmt"
	"log/slog"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// TaoWindowBuilder is a tao::window::WindowBuilder with the attributes of the system.
type TaoWindowBuilder struct {
	tao.WindowBuilder
	Platform PlatformAttributes
}

// NewTaoWindowBuilder is WindowBuilder::new of tao.
func NewTaoWindowBuilder() TaoWindowBuilder {
	return TaoWindowBuilder{tao.NewWindowBuilder(), defaultPlatformAttributes()}
}

func (b TaoWindowBuilder) build(system System, eventLoop tao.EventLoopWindowTarget) (*tao.Window, error) {
	b.PlatformSpecific = system.BuilderAttributes(b.Platform)
	return b.WindowBuilder.Build(system.Windows(), &eventLoop)
}

// WindowBuilderWrapper is the window builder of this runtime. Its setters return a changed copy, and
// the copies share the icon.
type WindowBuilderWrapper struct {
	inner           TaoWindowBuilder
	center          bool
	preventOverflow dpi.Size // nil for none
	// tabbingIdentifier is for macOS.
	tabbingIdentifier *string
	system            System
}

var _ tauriruntime.WindowBuilder = WindowBuilderWrapper{}

// String stands for the Debug implementation.
func (b WindowBuilderWrapper) String() string {
	return fmt.Sprintf("WindowBuilderWrapper { inner: %v, center: %t, prevent_overflow: %v, .. }",
		b.inner.WindowBuilder, b.center, b.preventOverflow)
}

func newWindowBuilder(system System) tauriruntime.WindowBuilder {
	var builder tauriruntime.WindowBuilder = WindowBuilderWrapper{inner: NewTaoWindowBuilder(), system: system}
	builder = builder.Focused(true)
	// On macOS this makes the content view as high as the window, so that the devtools do not push the
	// webview out of it (tauri issue 10225).
	builder = builder.TitleBarStyle(tauriutils.TitleBarStyleVisible)
	builder = builder.Title("Tauri App")
	return builder.WindowClassname("Tauri Window")
}

func newWindowBuilderWithConfig(system System, config *tauriutils.WindowConfig) tauriruntime.WindowBuilder {
	window := newWindowBuilder(system)
	if config == nil {
		return window
	}
	logical := func(v *float64) dpi.PixelUnit {
		if v == nil {
			return nil
		}
		return dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: *v}}
	}

	switch system.OS() {
	case OSMacOS:
		window = window.HiddenTitle(config.HiddenTitle).TitleBarStyle(config.TitleBarStyle)
		if config.TabbingIdentifier != nil {
			window = window.TabbingIdentifier(*config.TabbingIdentifier)
		}
		if p := config.TrafficLightPosition; p != nil {
			window = window.TrafficLightPosition(dpi.LogicalPosition{X: p.X, Y: p.Y})
		}
	case OSLinux:
		// The events are not used, and there are many.
		w := window.(WindowBuilderWrapper)
		w.inner.Platform.CursorMovedEvent = false
		window = w
	case OSAndroid:
		if config.ActivityName != nil {
			window = window.ActivityName(*config.ActivityName)
		}
		if config.CreatedByActivityName != nil {
			window = window.CreatedByActivityName(*config.CreatedByActivityName)
		}
	case OSIOS:
		if config.RequestedBySceneIdentifier != nil {
			window = window.RequestedBySceneIdentifier(*config.RequestedBySceneIdentifier)
		}
	}

	// A mobile window takes the size of the screen.
	if system.OS().desktop() {
		window = window.InnerSize(config.Width, config.Height)
	}

	window = window.
		Title(config.Title).
		Focused(config.Focus).
		Focusable(config.Focusable).
		Visible(config.Visible).
		Resizable(config.Resizable).
		Fullscreen(config.Fullscreen).
		Decorations(config.Decorations).
		Maximized(config.Maximized).
		AlwaysOnBottom(config.AlwaysOnBottom).
		AlwaysOnTop(config.AlwaysOnTop).
		VisibleOnAllWorkspaces(config.VisibleOnAllWorkspaces).
		ContentProtected(config.ContentProtected).
		SkipTaskbar(config.SkipTaskbar).
		Theme(config.Theme).
		NoRedirectionBitmap(config.NoRedirectionBitmap).
		Closable(config.Closable).
		Maximizable(config.Maximizable).
		Minimizable(config.Minimizable).
		Shadow(config.Shadow).
		Transparent(config.Transparent)

	constraints := tauriruntime.WindowSizeConstraints{
		MinWidth:  logical(config.MinWidth),
		MinHeight: logical(config.MinHeight),
		MaxWidth:  logical(config.MaxWidth),
		MaxHeight: logical(config.MaxHeight),
	}
	if config.BackgroundColor != nil {
		window = window.BackgroundColor(*config.BackgroundColor)
	}
	window = window.InnerSizeConstraints(constraints)

	if config.X != nil && config.Y != nil {
		window = window.Position(*config.X, *config.Y)
	}
	if config.Center {
		window = window.Center()
	}
	if config.WindowClassname != nil {
		window = window.WindowClassname(*config.WindowClassname)
	}
	if p := config.PreventOverflow; p != nil {
		switch {
		case p.IsMargin:
			window = window.PreventOverflowWithMargin(dpi.PhysicalSize{Width: p.Margin.Width, Height: p.Margin.Height})
		case p.Enable:
			window = window.PreventOverflow()
		}
	}
	return window
}

// Clone takes independent references to the icon and transient parent.
func (b WindowBuilderWrapper) Clone() tauriruntime.WindowBuilder {
	if s, ok := b.system.(gtkOwnership); ok && b.inner.Platform.TransientFor != nil {
		b.inner.Platform.TransientFor = s.cloneParent(b.inner.Platform.TransientFor)
	}
	if b.inner.Window.WindowIcon != nil {
		icon := b.inner.Window.WindowIcon.Clone()
		b.inner.Window.WindowIcon = &icon
	}
	return b
}

// Close releases this builder’s icon and transient parent.
func (b WindowBuilderWrapper) Close() {
	b.inner.Window.WindowIcon.Close()
	if s, ok := b.system.(gtkOwnership); ok {
		s.releaseParent(b.inner.Platform.TransientFor)
	}
}

func (b WindowBuilderWrapper) Center() tauriruntime.WindowBuilder {
	b.center = true
	return b
}

func (b WindowBuilderWrapper) Position(x, y float64) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithPosition(dpi.LogicalPosition{X: x, Y: y})
	return b
}

func (b WindowBuilderWrapper) InnerSize(width, height float64) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithInnerSize(dpi.LogicalSize{Width: width, Height: height})
	return b
}

func (b WindowBuilderWrapper) MinInnerSize(minWidth, minHeight float64) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithMinInnerSize(dpi.LogicalSize{Width: minWidth, Height: minHeight})
	return b
}

func (b WindowBuilderWrapper) MaxInnerSize(maxWidth, maxHeight float64) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithMaxInnerSize(dpi.LogicalSize{Width: maxWidth, Height: maxHeight})
	return b
}

func (b WindowBuilderWrapper) InnerSizeConstraints(constraints tauriruntime.WindowSizeConstraints) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithInnerSizeConstraints(taoSizeConstraints(constraints))
	return b
}

func (b WindowBuilderWrapper) PreventOverflow() tauriruntime.WindowBuilder {
	return b.PreventOverflowWithMargin(dpi.PhysicalSize{})
}

func (b WindowBuilderWrapper) PreventOverflowWithMargin(margin dpi.Size) tauriruntime.WindowBuilder {
	b.preventOverflow = margin
	return b
}

func (b WindowBuilderWrapper) Resizable(resizable bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithResizable(resizable)
	return b
}

func (b WindowBuilderWrapper) Maximizable(maximizable bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithMaximizable(maximizable)
	return b
}

func (b WindowBuilderWrapper) Minimizable(minimizable bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithMinimizable(minimizable)
	return b
}

func (b WindowBuilderWrapper) Closable(closable bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithClosable(closable)
	return b
}

func (b WindowBuilderWrapper) Title(title string) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithTitle(title)
	return b
}

func (b WindowBuilderWrapper) Fullscreen(fullscreen bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithFullscreen(borderless(fullscreen))
	return b
}

// borderless is Some(Fullscreen::Borderless(None)) or None.
func borderless(fullscreen bool) *tao.Fullscreen {
	if !fullscreen {
		return nil
	}
	return &tao.Fullscreen{}
}

func (b WindowBuilderWrapper) Focused(focused bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithFocused(focused)
	return b
}

func (b WindowBuilderWrapper) Focusable(focusable bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithFocusable(focusable)
	return b
}

func (b WindowBuilderWrapper) Maximized(maximized bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithMaximized(maximized)
	return b
}

func (b WindowBuilderWrapper) Visible(visible bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithVisible(visible)
	return b
}

func (b WindowBuilderWrapper) Transparent(transparent bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithTransparent(transparent)
	return b
}

func (b WindowBuilderWrapper) Decorations(decorations bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithDecorations(decorations)
	return b
}

// AlwaysOnBottom switches AlwaysOnTop off, as in tao, and the other way round.
func (b WindowBuilderWrapper) AlwaysOnBottom(alwaysOnBottom bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithAlwaysOnBottom(alwaysOnBottom)
	return b
}

func (b WindowBuilderWrapper) AlwaysOnTop(alwaysOnTop bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithAlwaysOnTop(alwaysOnTop)
	return b
}

func (b WindowBuilderWrapper) VisibleOnAllWorkspaces(visibleOnAllWorkspaces bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithVisibleOnAllWorkspaces(visibleOnAllWorkspaces)
	return b
}

func (b WindowBuilderWrapper) ContentProtected(protected bool) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithContentProtection(protected)
	return b
}

func (b WindowBuilderWrapper) Shadow(enable bool) tauriruntime.WindowBuilder {
	switch b.system.OS() {
	case OSWindows:
		b.inner.Platform.UndecoratedShadow = enable
	case OSMacOS:
		b.inner.Platform.HasShadow = enable
	}
	return b
}

func (b WindowBuilderWrapper) Owner(owner uintptr) tauriruntime.WindowBuilder {
	if b.system.OS() == OSWindows {
		b.inner.Platform.OwnerWindow, b.inner.Platform.ParentWindow = owner, 0
	}
	return b
}

func (b WindowBuilderWrapper) Parent(parent uintptr) tauriruntime.WindowBuilder {
	if os := b.system.OS(); os == OSWindows || os == OSMacOS {
		b.inner.Platform.ParentWindow, b.inner.Platform.OwnerWindow = parent, 0
	}
	return b
}

func (b WindowBuilderWrapper) TransientFor(parent any) tauriruntime.WindowBuilder {
	if b.system.OS() == OSLinux {
		if s, ok := b.system.(gtkOwnership); ok {
			previous := b.inner.Platform.TransientFor
			parent = s.retainParent(parent)
			s.releaseParent(previous)
		}
		b.inner.Platform.TransientFor = parent
	}
	return b
}

func (b WindowBuilderWrapper) DragAndDrop(enabled bool) tauriruntime.WindowBuilder {
	if b.system.OS() == OSWindows {
		b.inner.Platform.DragAndDrop = enabled
	}
	return b
}

func (b WindowBuilderWrapper) TitleBarStyle(style tauriutils.TitleBarStyle) tauriruntime.WindowBuilder {
	if b.system.OS() == OSMacOS {
		if transparent, fullsize, ok := titleBarStyle(style); ok {
			b.inner.Platform.TitlebarTransparent, b.inner.Platform.FullsizeContentView = transparent, fullsize
		}
	}
	return b
}

// titleBarStyle is the match over TitleBarStyle that the builder and handle_user_message have. The
// content view is as high as the window for a visible title bar too, since the window would otherwise
// grow by the height of the bar.
func titleBarStyle(style tauriutils.TitleBarStyle) (titlebarTransparent, fullsizeContentView, ok bool) {
	switch style {
	case tauriutils.TitleBarStyleVisible:
		return false, true, true
	case tauriutils.TitleBarStyleTransparent:
		return true, false, true
	case tauriutils.TitleBarStyleOverlay:
		return true, true, true
	default:
		slog.Warn("unknown title bar style applied", "style", string(style))
		return false, false, false
	}
}

func (b WindowBuilderWrapper) TrafficLightPosition(position dpi.Position) tauriruntime.WindowBuilder {
	if b.system.OS() == OSMacOS {
		b.inner.Platform.TrafficLightInset = position
	}
	return b
}

func (b WindowBuilderWrapper) HiddenTitle(hidden bool) tauriruntime.WindowBuilder {
	if b.system.OS() == OSMacOS {
		b.inner.Platform.TitleHidden = hidden
	}
	return b
}

func (b WindowBuilderWrapper) TabbingIdentifier(identifier string) tauriruntime.WindowBuilder {
	if b.system.OS() == OSMacOS {
		b.inner.Platform.TabbingIdentifier = &identifier
		b.tabbingIdentifier = &identifier
	}
	return b
}

func (b WindowBuilderWrapper) Icon(icon tauriruntime.Icon) (tauriruntime.WindowBuilder, error) {
	i, err := taoIcon(b.system, icon)
	if err != nil {
		b.Close()
		return nil, err
	}
	b.inner.Window.WindowIcon.Close()
	b.inner.WindowBuilder = b.inner.WithWindowIcon(&i)
	return b, nil
}

func (b WindowBuilderWrapper) BackgroundColor(color tauriutils.Color) tauriruntime.WindowBuilder {
	b.inner.WindowBuilder = b.inner.WithBackgroundColor(*toTaoColor(&color))
	return b
}

func (b WindowBuilderWrapper) SkipTaskbar(skip bool) tauriruntime.WindowBuilder {
	if os := b.system.OS(); os == OSWindows || os == OSLinux {
		b.inner.Platform.SkipTaskbar = skip
	}
	return b
}

func (b WindowBuilderWrapper) Theme(theme *tauriutils.Theme) tauriruntime.WindowBuilder {
	var t *tao.Theme
	if theme != nil {
		light := tao.ThemeLight // also for a theme that does not exist, unlike to_tao_theme
		if t = toTaoTheme(theme); t == nil {
			t = &light
		}
	}
	b.inner.WindowBuilder = b.inner.WithTheme(t)
	return b
}

func (b WindowBuilderWrapper) HasIcon() bool { return b.inner.Window.WindowIcon != nil }

func (b WindowBuilderWrapper) GetTheme() *tauriutils.Theme {
	if b.inner.Window.PreferredTheme == nil {
		return nil
	}
	theme := mapTheme(*b.inner.Window.PreferredTheme)
	return &theme
}

func (b WindowBuilderWrapper) WindowClassname(windowClassname string) tauriruntime.WindowBuilder {
	if b.system.OS() == OSWindows {
		b.inner.Platform.WindowClassname = windowClassname
	}
	return b
}

func (b WindowBuilderWrapper) NoRedirectionBitmap(enable bool) tauriruntime.WindowBuilder {
	if b.system.OS() == OSWindows {
		b.inner.Platform.NoRedirectionBitmap = enable
	}
	return b
}

func (b WindowBuilderWrapper) ActivityName(className string) tauriruntime.WindowBuilder {
	if b.system.OS() == OSAndroid {
		b.inner.Platform.ActivityName = &className
	}
	return b
}

func (b WindowBuilderWrapper) CreatedByActivityName(className string) tauriruntime.WindowBuilder {
	if b.system.OS() == OSAndroid {
		b.inner.Platform.CreatedByActivityName = &className
	}
	return b
}

func (b WindowBuilderWrapper) RequestedBySceneIdentifier(identifier string) tauriruntime.WindowBuilder {
	if b.system.OS() == OSIOS {
		b.inner.Platform.RequestingSceneIdentifier = &identifier
	}
	return b
}

//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

// WebviewWindowBuilder sets up a desktop webview window. Sizes and
// positions are logical pixels. Build creates the window on the event loop.
type WebviewWindowBuilder = desktopadapter.WebviewWindowBuilder

// NewWebviewWindowBuilder starts with the native defaults of Tauri's
// WebviewWindowBuilder::new. Use "index.html" for WebviewUrl::default().
func NewWebviewWindowBuilder(app core.App, label, url string) *WebviewWindowBuilder {
	return desktopadapter.NewWebviewWindowBuilder(app, label, url)
}

// WebviewWindowBuilderFromConfig starts with one app.windows entry.
// A window with create:false can be built explicitly here.
func WebviewWindowBuilderFromConfig(app core.App, opts core.WindowOptions) *WebviewWindowBuilder {
	return desktopadapter.WebviewWindowBuilderFromConfig(app, opts)
}

// WindowTheme selects the theme of a window created with WebviewWindowBuilder.
type WindowTheme = tauriutils.Theme

const (
	ThemeSystem WindowTheme = ""
	ThemeLight              = tauriutils.ThemeLight
	ThemeDark               = tauriutils.ThemeDark
)

// BackgroundThrottlingPolicy controls pending work in hidden webviews.
type BackgroundThrottlingPolicy = tauriutils.BackgroundThrottlingPolicy

const (
	BackgroundThrottlingDisabled = tauriutils.BackgroundThrottlingDisabled
	BackgroundThrottlingSuspend  = tauriutils.BackgroundThrottlingSuspend
	BackgroundThrottlingThrottle = tauriutils.BackgroundThrottlingThrottle
)

// ScrollBarStyle selects the native style in WebView2.
type ScrollBarStyle = tauriruntime.ScrollBarStyle

const (
	ScrollBarStyleDefault       = tauriruntime.ScrollBarStyleDefault
	ScrollBarStyleFluentOverlay = tauriruntime.ScrollBarStyleFluentOverlay
)

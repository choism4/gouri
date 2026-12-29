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

// WebviewWindow is a managed desktop window paired with its single webview.
// Its methods use the Tauri dispatcher, including errors from window operations.
// GetWebviewWindow does not match a window that also hosts a child webview.
type WebviewWindow interface {
	Label() string
	Title() (string, error)
	IsVisible() (bool, error)
	IsFocused() (bool, error)
	IsEnabled() (bool, error)
	IsResizable() (bool, error)
	IsDecorated() (bool, error)
	IsMaximized() (bool, error)
	IsMinimized() (bool, error)
	IsFullscreen() (bool, error)
	IsAlwaysOnTop() (bool, error)
	SetTitle(string) error
	Show() error
	Hide() error
	Center() error
	SetFocus() error
	Minimize() error
	Unminimize() error
	Maximize() error
	Unmaximize() error
	SetResizable(bool) error
	SetEnabled(bool) error
	SetDecorations(bool) error
	SetMaximizable(bool) error
	SetMinimizable(bool) error
	SetClosable(bool) error
	SetShadow(bool) error
	SetAlwaysOnTop(bool) error
	SetAlwaysOnBottom(bool) error
	SetVisibleOnAllWorkspaces(bool) error
	SetFullscreen(bool) error
	SetSkipTaskbar(bool) error
	SetContentProtected(bool) error
	SetFocusable(bool) error
	SetIgnoreCursorEvents(bool) error
	SetCursorVisible(bool) error
	SetZoom(float64) error
	Reload() error
	Eval(string) error
	Close() error
	Destroy() error
}

// GetWebviewWindow corresponds to Manager::get_webview_window. Use WindowByLabel
// instead to get the parent of a group of webviews, or a window with no webview.
func GetWebviewWindow(app core.App, label string) (WebviewWindow, bool) {
	w := desktopadapter.WebviewWindowFor(windowByLabel(app, label))
	if w == nil {
		return nil, false
	}
	return w, true
}

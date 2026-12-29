//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

// WebviewWindowBuilder sets up a desktop webview window. Sizes and
// positions are logical pixels. Build creates the window on the event loop.
type WebviewWindowBuilder = desktopadapter.WebviewWindowBuilder

// NavigationURL is the parsed target of a per-webview navigation policy.
type NavigationURL = desktopadapter.NavigationURL

// ManagedWebviewWindow is the native pair received by per-window page
// load and document title callbacks. It implements WebviewWindow.
type ManagedWebviewWindow = desktopadapter.ManagedWebviewWindow

// NewWebviewWindowBuilder starts with the native defaults of Tauri's
// WebviewWindowBuilder::new. Use "index.html" for WebviewUrl::default().
func NewWebviewWindowBuilder(app core.App, label, url string) *WebviewWindowBuilder {
	return desktopadapter.NewWebviewWindowBuilder(app, label, url)
}

// WebviewURL represents an explicit Tauri WebviewUrl. Value is a path
// for App and an absolute URL for External and CustomProtocol.
type WebviewURL = tauriutils.WebviewUrl

// WebviewURLKind selects the variant passed to a native builder.
type WebviewURLKind = tauriutils.WebviewUrlKind

const (
	WebviewURLApp            = tauriutils.WebviewUrlApp
	WebviewURLExternal       = tauriutils.WebviewUrlExternal
	WebviewURLCustomProtocol = tauriutils.WebviewUrlCustomProtocol
)

// NewWebviewWindowBuilderWithURL preserves the backend's URL variant
// without inferring it from a configuration string.
func NewWebviewWindowBuilderWithURL(app core.App, label string, target WebviewURL) *WebviewWindowBuilder {
	return desktopadapter.NewWebviewWindowBuilderWithURL(app, label, target)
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

// WindowColor holds the four RGBA channels for SetBackgroundColor.
// Pass nil to restore the default background.
type WindowColor = tauriutils.Color

// TitleBarStyle selects how the title bar overlaps content on macOS.
type TitleBarStyle = tauriutils.TitleBarStyle

const (
	TitleBarStyleVisible     = tauriutils.TitleBarStyleVisible
	TitleBarStyleTransparent = tauriutils.TitleBarStyleTransparent
	TitleBarStyleOverlay     = tauriutils.TitleBarStyleOverlay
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

// Pass a LogicalSize or PhysicalSize to SetSize. SetMinSize and SetMaxSize
// also accept nil to clear the limit. A logical value is scaled at the
// destination window by the platform.
type WindowSize = dpi.Size
type LogicalSize = dpi.LogicalSize
type PhysicalSize = dpi.PhysicalSize

// SetPosition accepts either logical coordinates or physical screen pixels.
type WindowPosition = dpi.Position
type LogicalPosition = dpi.LogicalPosition
type PhysicalPosition = dpi.PhysicalPosition

// WindowParent is the native parent handle of a managed desktop window.
// Pass the result of GetWebviewWindow to WebviewWindowBuilder.Parent.
type WindowParent = desktopadapter.WindowParent

// WebviewWindow is a managed desktop window paired with its single webview.
// Its methods use the Tauri dispatcher, including errors from window operations.
// GetWebviewWindow does not match a window that also hosts a child webview.
type WebviewWindow interface {
	WindowParent
	WindowControls
	OnWebviewEvent(func(WebviewEvent))
	ConvertFileSrc(path string, protocol *string) (string, error)
	SetTheme(WindowTheme) error
	SetZoom(float64) error
	URL() (string, error)
	// Navigate accepts an absolute URL, including custom app schemes.
	Navigate(string) error
	Reload() error
	Print() error
	Eval(string) error
	// EvalWithCallback passes the native webview's serialized result to the callback.
	EvalWithCallback(string, func(string)) error
	ClearAllBrowsingData() error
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

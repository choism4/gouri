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
	Events
	RunOnMainThread(func()) error
	OnWebviewEvent(func(WebviewEvent))
	// OnWindowEvent listens on this window only. The native dispatcher
	// owns the callback until the window is destroyed.
	OnWindowEvent(func(WindowEvent)) uint32
	// OnMenuEvent replaces the menu listener for this label. It runs
	// after the app listeners and can also receive app-wide menu events.
	OnMenuEvent(func(MenuWindow, string))
	// Window menus are native on Windows and Linux. On macOS the app
	// owns the visible menu bar.
	SetMenu(AppMenu) error
	RemoveMenu() error
	HideMenu() error
	ShowMenu() error
	IsMenuVisible() (bool, error)
	Label() string
	ConvertFileSrc(path string, protocol *string) (string, error)
	CursorPosition() (PhysicalPositionF64, error)
	Title() (string, error)
	Theme() (WindowTheme, error)
	ScaleFactor() (float64, error)
	InnerSize() (PhysicalSize, error)
	OuterSize() (PhysicalSize, error)
	InnerPosition() (PhysicalPosition, error)
	OuterPosition() (PhysicalPosition, error)
	IsMaximizable() (bool, error)
	IsMinimizable() (bool, error)
	IsClosable() (bool, error)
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
	SetTheme(WindowTheme) error
	SetTitleBarStyle(TitleBarStyle) error
	SetBackgroundColor(*WindowColor) error
	SetSize(WindowSize) error
	SetMinSize(WindowSize) error
	SetMaxSize(WindowSize) error
	SetPosition(WindowPosition) error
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
	URL() (string, error)
	// Navigate accepts an absolute URL, including custom app schemes.
	Navigate(string) error
	Reload() error
	Print() error
	Eval(string) error
	// EvalWithCallback passes the native webview's serialized result to the callback.
	EvalWithCallback(string, func(string)) error
	ClearAllBrowsingData() error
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

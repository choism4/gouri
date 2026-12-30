//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import (
	"fmt"

	"github.com/choism4/gouri/internal/desktopmonitor"
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
)

// WebviewWindowBuilder records desktop window settings in order. Sizes and
// positions are logical pixels. Native resources are created only by Build.
type WebviewWindowBuilder struct {
	app        core.App
	opts       core.WindowOptions
	fromConfig bool
	index      *int
	explicit   *tauriutils.WebviewUrl
	edits      []windowEdit
}

type windowEdit func(*tauri.AppHandle, *tauri.WebviewWindowBuilder) (*tauri.WebviewWindowBuilder, error)

// NewWebviewWindowBuilder starts with the native defaults of Tauri's
// WebviewWindowBuilder::new. Use "index.html" for WebviewUrl::default().
func NewWebviewWindowBuilder(app core.App, label, url string) *WebviewWindowBuilder {
	return &WebviewWindowBuilder{app: app, opts: core.WindowOptions{Label: label, URL: url}}
}

// NewWebviewWindowBuilderWithURL keeps an explicit WebviewUrl variant
// from the backend even when the same string in JSON selects another one.
func NewWebviewWindowBuilderWithURL(app core.App, label string, target tauriutils.WebviewUrl) *WebviewWindowBuilder {
	b := NewWebviewWindowBuilder(app, label, target.Value)
	b.explicit = &target
	return b
}

// BuilderURL validates a backend URL without inferring its variant from
// the scheme. Tauri accepts a path for App and a parsed Url otherwise.
func BuilderURL(target tauriutils.WebviewUrl) (tauriutils.WebviewUrl, error) {
	switch target.Kind {
	case tauriutils.WebviewUrlApp:
	case tauriutils.WebviewUrlExternal, tauriutils.WebviewUrlCustomProtocol:
		u, err := url.Parse(target.Value)
		if err != nil {
			return tauriutils.WebviewUrl{}, err
		}
		target.Value = u.AsStr()
	default:
		return tauriutils.WebviewUrl{}, fmt.Errorf("invalid webview URL kind %d", target.Kind)
	}
	return target, nil
}

// WebviewWindowBuilderFromConfig starts with the settings of one app.windows
// entry. A window with create:false can be built explicitly here.
func WebviewWindowBuilderFromConfig(app core.App, opts core.WindowOptions) *WebviewWindowBuilder {
	return &WebviewWindowBuilder{app: app, opts: opts, fromConfig: true}
}

// NativeBuilderConfig converts an independent copy for a window without
// an initial webview, or a child webview. It must follow the same URL and
// platform settings as WebviewWindowBuilderFromConfig on the owning app.
func NativeBuilderConfig(app core.App, opts core.WindowOptions) (*tauriutils.WindowConfig, error) {
	source, ok := app.(interface {
		nativeBuilderConfig(core.WindowOptions) (*tauriutils.WindowConfig, error)
	})
	if !ok {
		return nil, desktopowner.ErrUnavailable
	}
	return source.nativeBuilderConfig(opts)
}

func (a *App) nativeBuilderConfig(opts core.WindowOptions) (*tauriutils.WindowConfig, error) {
	// The Gouri-only IPC switch belongs to the managed window. A child
	// must not silently drop a restriction supplied by its caller.
	if opts.DisableIPC {
		return nil, fmt.Errorf("DisableIPC requires a managed webview window")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	converted, err := ConvertWindow(&a.config, opts, a.opts.Settings)
	if err != nil {
		return nil, err
	}
	return &converted.Config, nil
}

// WebviewWindowBuilderFromConfigIndex selects an entry in the active
// app.windows at build time, including an entry with create:false.
func WebviewWindowBuilderFromConfigIndex(app core.App, index int) *WebviewWindowBuilder {
	return &WebviewWindowBuilder{app: app, fromConfig: true, index: &index}
}

// Keep the source options inside the adapter. Like an explicit options
// value, the entry passes through ConvertWindow and the usual IPC gate.
func (a *App) configuredWindow(index int) (core.WindowOptions, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if index < 0 || index >= len(a.config.App.Windows) {
		return core.WindowOptions{}, fmt.Errorf("missing app.windows[%d]", index)
	}
	return a.config.App.Windows[index], nil
}

// Build creates the window on the desktop event loop. Like CreateWindow, it
// can be called in WithSetup or on the main goroutine before Run.
func (b *WebviewWindowBuilder) Build() (core.Window, error) {
	return b.build(false)
}

// BuildOptional implements from_config(...)?.build().ok(). An error
// constructing the builder, for example a missing parent, still stops
// setup. A failed build such as a duplicate label yields a nil window.
func (b *WebviewWindowBuilder) BuildOptional() (core.Window, error) {
	return b.build(true)
}

func (b *WebviewWindowBuilder) build(optional bool) (core.Window, error) {
	app, ok := b.app.(interface {
		BuildWindow(core.WindowOptions, WindowBuilder) (core.Window, error)
	})
	if !ok {
		return nil, desktopowner.ErrUnavailable
	}
	opts := b.opts
	if b.index != nil {
		source, ok := b.app.(interface {
			configuredWindow(int) (core.WindowOptions, error)
		})
		if !ok {
			return nil, desktopowner.ErrUnavailable
		}
		var err error
		opts, err = source.configuredWindow(*b.index)
		if err != nil {
			return nil, err
		}
	}
	if !optional {
		return app.BuildWindow(opts, b.start)
	}
	// BuildWindow runs the constructor synchronously on the owner thread.
	var constructorErr error
	window, err := app.BuildWindow(opts, func(h *tauri.AppHandle, cfg *tauriutils.WindowConfig) (*tauri.WebviewWindowBuilder, error) {
		native, err := b.start(h, cfg)
		constructorErr = err
		return native, err
	})
	if err != nil {
		return nil, constructorErr
	}
	return window, nil
}

func (b *WebviewWindowBuilder) start(app *tauri.AppHandle, cfg *tauriutils.WindowConfig) (*tauri.WebviewWindowBuilder, error) {
	var native *tauri.WebviewWindowBuilder
	if b.fromConfig {
		var err error
		native, err = tauri.WebviewWindowBuilderFromConfig(app, cfg)
		if err != nil {
			return nil, err
		}
	} else {
		target := cfg.URL
		if b.explicit != nil {
			var err error
			target, err = BuilderURL(*b.explicit)
			if err != nil {
				return nil, err
			}
		}
		native = tauri.NewWebviewWindowBuilder(app, cfg.Label, target)
	}
	for _, edit := range b.edits {
		next, err := edit(app, native)
		if err != nil {
			native.Close()
			return nil, err
		}
		native = next
	}
	return native, nil
}

func (b *WebviewWindowBuilder) edit(fn func(*tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder) *WebviewWindowBuilder {
	b.edits = append(b.edits, func(_ *tauri.AppHandle, w *tauri.WebviewWindowBuilder) (*tauri.WebviewWindowBuilder, error) {
		return fn(w), nil
	})
	return b
}

// WindowParent is a managed window handle. A label alone cannot distinguish
// a closed window from one opened later with the same label.
type WindowParent interface {
	parentWindow() *tauri.WebviewWindow
}

func (w *ManagedWebviewWindow) parentWindow() *tauri.WebviewWindow {
	if w == nil {
		return nil
	}
	return w.WebviewWindow
}

// Parent uses the window returned by GetWebviewWindow as the owner on
// Windows, the parent on macOS and the transient parent on Linux. A
// missing parent is a configuration error even when using BuildOptional.
func (b *WebviewWindowBuilder) Parent(parent WindowParent) *WebviewWindowBuilder {
	return b.linkParent(parent, (*tauri.WebviewWindowBuilder).Parent)
}

// Owner sets the owner of a window on Windows.
func (b *WebviewWindowBuilder) Owner(owner WindowParent) *WebviewWindowBuilder {
	return b.linkParent(owner, (*tauri.WebviewWindowBuilder).Owner)
}

// TransientFor sets the transient parent on Linux.
func (b *WebviewWindowBuilder) TransientFor(parent WindowParent) *WebviewWindowBuilder {
	return b.linkParent(parent, (*tauri.WebviewWindowBuilder).TransientFor)
}

func (b *WebviewWindowBuilder) linkParent(parent WindowParent, link func(*tauri.WebviewWindowBuilder, *tauri.WebviewWindow) (*tauri.WebviewWindowBuilder, error)) *WebviewWindowBuilder {
	b.edits = append(b.edits, func(app *tauri.AppHandle, w *tauri.WebviewWindowBuilder) (*tauri.WebviewWindowBuilder, error) {
		var pair *tauri.WebviewWindow
		if parent != nil {
			pair = parent.parentWindow()
		}
		if pair == nil || pair.Window == nil || app.GetWindow(pair.Window.Label()) != pair.Window {
			return nil, &tauri.Error{Kind: tauri.ErrKindWindowNotFound}
		}
		return link(w, pair)
	})
	return b
}

// InnerSizeConstraints keeps the units supplied on each axis.
func (b *WebviewWindowBuilder) InnerSizeConstraints(limits tauriruntime.WindowSizeConstraints) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.InnerSizeConstraints(limits) })
}

func (b *WebviewWindowBuilder) Center() *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Center() })
}

func (b *WebviewWindowBuilder) PreventOverflow() *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.PreventOverflow() })
}

func (b *WebviewWindowBuilder) DisableDragDropHandler() *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.DisableDragDropHandler() })
}

func (b *WebviewWindowBuilder) Position(x, y float64) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Position(x, y) })
}

func (b *WebviewWindowBuilder) InnerSize(width, height float64) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.InnerSize(width, height) })
}

func (b *WebviewWindowBuilder) MinInnerSize(width, height float64) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.MinInnerSize(width, height) })
}

func (b *WebviewWindowBuilder) MaxInnerSize(width, height float64) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.MaxInnerSize(width, height) })
}

func (b *WebviewWindowBuilder) Title(value string) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Title(value) })
}

func (b *WebviewWindowBuilder) UserAgent(value string) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.UserAgent(value) })
}

func (b *WebviewWindowBuilder) Resizable(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Resizable(enabled) })
}

func (b *WebviewWindowBuilder) Visible(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Visible(enabled) })
}

func (b *WebviewWindowBuilder) Focused(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Focused(enabled) })
}

func (b *WebviewWindowBuilder) Focusable(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Focusable(enabled) })
}

func (b *WebviewWindowBuilder) Closable(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Closable(enabled) })
}

func (b *WebviewWindowBuilder) Fullscreen(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Fullscreen(enabled) })
}

func (b *WebviewWindowBuilder) Maximized(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Maximized(enabled) })
}

func (b *WebviewWindowBuilder) Maximizable(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Maximizable(enabled) })
}

func (b *WebviewWindowBuilder) Minimizable(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Minimizable(enabled) })
}

func (b *WebviewWindowBuilder) Decorations(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Decorations(enabled) })
}

func (b *WebviewWindowBuilder) AlwaysOnTop(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.AlwaysOnTop(enabled) })
}

func (b *WebviewWindowBuilder) AlwaysOnBottom(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.AlwaysOnBottom(enabled) })
}

func (b *WebviewWindowBuilder) VisibleOnAllWorkspaces(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.VisibleOnAllWorkspaces(enabled)
	})
}

func (b *WebviewWindowBuilder) SkipTaskbar(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.SkipTaskbar(enabled) })
}

func (b *WebviewWindowBuilder) Shadow(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Shadow(enabled) })
}

func (b *WebviewWindowBuilder) Transparent(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Transparent(enabled) })
}

func (b *WebviewWindowBuilder) HiddenTitle(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.HiddenTitle(enabled) })
}

func (b *WebviewWindowBuilder) AcceptFirstMouse(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.AcceptFirstMouse(enabled) })
}

func (b *WebviewWindowBuilder) ContentProtected(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.ContentProtected(enabled) })
}

func (b *WebviewWindowBuilder) Incognito(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Incognito(enabled) })
}

func (b *WebviewWindowBuilder) ZoomHotkeysEnabled(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.ZoomHotkeysEnabled(enabled) })
}

// Focus is shorthand for Focused(true).
func (b *WebviewWindowBuilder) Focus() *WebviewWindowBuilder {
	return b.Focused(true)
}

// Theme selects the window theme. The empty value restores the system setting.
func (b *WebviewWindowBuilder) Theme(theme tauriutils.Theme) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		if theme == "" {
			return w.Theme(nil)
		}
		return w.Theme(&theme)
	})
}

func (b *WebviewWindowBuilder) AutoResize() *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.AutoResize() })
}

// InitializationScript installs script at the start of each main document, in builder order.
func (b *WebviewWindowBuilder) InitializationScript(script string) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.InitializationScript(script) })
}

// InitializationScriptForAllFrames installs script in all frames, including frames from other origins.
func (b *WebviewWindowBuilder) InitializationScriptForAllFrames(script string) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.InitializationScriptForAllFrames(script)
	})
}

// BrowserAcceleratorKeys enables or disables the browser shortcuts in WebView2.
func (b *WebviewWindowBuilder) BrowserAcceleratorKeys(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.BrowserAcceleratorKeys(enabled)
	})
}

// DataStoreIdentifier selects an Apple website data store on macOS 14 or later.
// It has no effect on Windows. ProfileIdentifier takes precedence on macOS.
func (b *WebviewWindowBuilder) DataStoreIdentifier(id [16]byte) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.DataStoreIdentifier(id) })
}

// ProfileIdentifier selects a WebView2 profile or a macOS 14+ website data store.
func (b *WebviewWindowBuilder) ProfileIdentifier(id [16]byte) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.ProfileIdentifier(id) })
}

func (b *WebviewWindowBuilder) BrowserExtensionsEnabled(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.BrowserExtensionsEnabled(enabled)
	})
}

func (b *WebviewWindowBuilder) GeneralAutofillEnabled(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.GeneralAutofillEnabled(enabled)
	})
}

func (b *WebviewWindowBuilder) Devtools(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.Devtools(enabled) })
}

func (b *WebviewWindowBuilder) DisableJavaScript() *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.DisableJavaScript() })
}

func (b *WebviewWindowBuilder) BackgroundColor(red, green, blue, alpha uint8) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.BackgroundColor(tauri.Color{R: red, G: green, B: blue, A: alpha})
	})
}

func (b *WebviewWindowBuilder) BackgroundThrottling(policy tauriutils.BackgroundThrottlingPolicy) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.BackgroundThrottling(policy) })
}

func (b *WebviewWindowBuilder) ScrollBarStyle(style tauriruntime.ScrollBarStyle) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.ScrollBarStyle(style) })
}

func (b *WebviewWindowBuilder) PreventOverflowWithMargin(margin dpi.Size) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.PreventOverflowWithMargin(margin)
	})
}

func (b *WebviewWindowBuilder) TrafficLightPosition(position dpi.Position) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.TrafficLightPosition(position)
	})
}

func (b *WebviewWindowBuilder) TitleBarStyle(style tauriutils.TitleBarStyle) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.TitleBarStyle(style) })
}

func (b *WebviewWindowBuilder) TabbingIdentifier(identifier string) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.TabbingIdentifier(identifier)
	})
}

func (b *WebviewWindowBuilder) AllowLinkPreview(allow bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.AllowLinkPreview(allow) })
}

func (b *WebviewWindowBuilder) WindowClassname(name string) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.WindowClassname(name) })
}

func (b *WebviewWindowBuilder) NoRedirectionBitmap(enable bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.NoRedirectionBitmap(enable) })
}

func (b *WebviewWindowBuilder) DragAndDrop(enable bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.DragAndDrop(enable) })
}

// DataDirectory passes a native path to the webview. It is independent
// of the directory containing the frontend.
func (b *WebviewWindowBuilder) DataDirectory(path string) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.DataDirectory(path) })
}

// ExtensionsPath sets the web extension directory on supported platforms.
func (b *WebviewWindowBuilder) ExtensionsPath(path string) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.ExtensionsPath(path) })
}

// ProxyURL parses an absolute proxy URL when constructing the webview.
// A malformed URL is a setup error even for BuildOptional.
func (b *WebviewWindowBuilder) ProxyURL(raw string) *WebviewWindowBuilder {
	b.edits = append(b.edits, func(_ *tauri.AppHandle, w *tauri.WebviewWindowBuilder) (*tauri.WebviewWindowBuilder, error) {
		u, err := url.Parse(raw)
		if err != nil {
			return nil, err
		}
		return w.ProxyURL(u), nil
	})
	return b
}

// LimitNavigationsToAppBoundDomains sets WebKit's app-bound domain policy.
func (b *WebviewWindowBuilder) LimitNavigationsToAppBoundDomains(limit bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.LimitNavigationsToAppBoundDomains(limit)
	})
}

func (b *WebviewWindowBuilder) AdditionalBrowserArgs(arguments string) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.AdditionalBrowserArgs(arguments)
	})
}

func (b *WebviewWindowBuilder) EnableClipboardAccess() *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.EnableClipboardAccess() })
}

func (b *WebviewWindowBuilder) UseHTTPSScheme(enabled bool) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.UseHTTPSScheme(enabled) })
}

// ManagedWebviewWindow uses the same theme convention as WebviewWindowBuilder.
// An empty theme means the OS controls the appearance.
type ManagedWebviewWindow struct{ *tauri.WebviewWindow }

func (w *ManagedWebviewWindow) OpenDevtools() {
	if w.DevtoolsEnabled() {
		w.WebviewWindow.OpenDevtools()
	}
}
func (w *ManagedWebviewWindow) CloseDevtools() {
	if w.DevtoolsEnabled() {
		w.WebviewWindow.CloseDevtools()
	}
}
func (w *ManagedWebviewWindow) IsDevtoolsOpen() bool {
	return w.DevtoolsEnabled() && w.WebviewWindow.IsDevtoolsOpen()
}

// WebviewURL and NavigateWebview use the same URL parser as the native
// webview on the existing dispatcher, even if its label is reused.
func WebviewURL(v *tauri.Webview) (string, error) {
	u, err := v.URL()
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func NavigateWebview(v *tauri.Webview, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	return v.Navigate(u)
}

func (w *ManagedWebviewWindow) CurrentMonitor() (*desktopmonitor.Monitor, error) {
	return desktopmonitor.Window{Window: w.Window}.CurrentMonitor()
}
func (w *ManagedWebviewWindow) PrimaryMonitor() (*desktopmonitor.Monitor, error) {
	return desktopmonitor.Window{Window: w.Window}.PrimaryMonitor()
}
func (w *ManagedWebviewWindow) MonitorFromPoint(x, y float64) (*desktopmonitor.Monitor, error) {
	return desktopmonitor.Window{Window: w.Window}.MonitorFromPoint(x, y)
}
func (w *ManagedWebviewWindow) AvailableMonitors() ([]desktopmonitor.Monitor, error) {
	return desktopmonitor.Window{Window: w.Window}.AvailableMonitors()
}

func (w *ManagedWebviewWindow) URL() (string, error) {
	return WebviewURL(w.Webview)
}

func WebviewCookiesForURL(v *tauri.Webview, raw string) ([]tauriruntime.Cookie, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	return v.CookiesForURL(u)
}

func (w *ManagedWebviewWindow) CookiesForURL(raw string) ([]tauriruntime.Cookie, error) {
	return WebviewCookiesForURL(w.Webview, raw)
}

func (w *ManagedWebview) CookiesForURL(raw string) ([]tauriruntime.Cookie, error) {
	return WebviewCookiesForURL(w.Webview, raw)
}

func (w *ManagedWebviewWindow) Navigate(raw string) error {
	return NavigateWebview(w.Webview, raw)
}

func (w *ManagedWebviewWindow) SetTheme(theme tauriutils.Theme) error {
	if theme == "" {
		return w.WebviewWindow.SetTheme(nil)
	}
	return w.WebviewWindow.SetTheme(&theme)
}

// WebviewWindowFor keeps the exact native window of this handle. A window
// opened later under the same label must not take its place.
func WebviewWindowFor(w core.Window) *ManagedWebviewWindow {
	native, ok := w.(interface{ live() *tauri.Window })
	if !ok {
		return nil
	}
	win := native.live()
	if win == nil {
		return nil
	}
	pair := win.GetWebviewWindow(win.Label())
	if pair == nil || pair.Window != win {
		return nil
	}
	return &ManagedWebviewWindow{pair}
}

// OnNavigation sets this webview's navigation policy. The URL has already
// been parsed by Tauri. Returning false cancels the navigation.
func (b *WebviewWindowBuilder) OnNavigation(fn func(NavigationURL) bool) *WebviewWindowBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.OnNavigation(NavigationPolicy(fn))
	})
}

// OnPageLoad runs after the application and plugin page-load callbacks.
func (b *WebviewWindowBuilder) OnPageLoad(fn func(*ManagedWebviewWindow, core.PageLoadEvent)) *WebviewWindowBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.OnPageLoad(func(pair *tauri.WebviewWindow, p tauri.PageLoadPayload) {
			defer GuardViewCallback("on_window_page_load_panic")
			fn(&ManagedWebviewWindow{pair}, NativePageEvent(pair.Window.Label(), p))
		})
	})
}

// OnDocumentTitleChanged receives the web document title. SetTitle on
// the supplied window changes the native title if the application wants it.
func (b *WebviewWindowBuilder) OnDocumentTitleChanged(fn func(*ManagedWebviewWindow, string)) *WebviewWindowBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.OnDocumentTitleChanged(func(pair *tauri.WebviewWindow, title string) {
			defer GuardViewCallback("on_window_document_title_panic")
			fn(&ManagedWebviewWindow{pair}, title)
		})
	})
}

// OnWebResourceRequest lets a webview window modify app asset responses.
func (b *WebviewWindowBuilder) OnWebResourceRequest(fn func(URIRequest, *URIResponse)) *WebviewWindowBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.OnWebResourceRequest(WebResourceRequest(fn))
	})
}

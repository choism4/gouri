package runtime

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/tauripluginref"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// Re-export WebView navigation, lifecycle, download, native, and monitor types for caller ergonomics.
type (
	NavigationType       = core.NavigationType
	NavigationRequest    = core.NavigationRequest
	NavigationHandler    = core.NavigationHandler
	PageLoadEventType    = core.PageLoadEventType
	PageLoadEvent        = core.PageLoadEvent
	PageLoadHandler      = core.PageLoadHandler
	DownloadKind         = core.DownloadKind
	DownloadEvent        = core.DownloadEvent
	DownloadDecision     = core.DownloadDecision
	DownloadHandler      = core.DownloadHandler
	WindowLifecycleHooks = core.WindowLifecycleHooks
	NativeZOrder         = core.NativeZOrder
	MonitorInfo          = core.MonitorInfo
	MonitorWorkArea      = core.MonitorWorkArea
	MonitorPosition      = core.MonitorPosition
	MonitorSize          = core.MonitorSize
)

const (
	NavigationLinkClicked   = core.NavigationLinkClicked
	NavigationFormSubmitted = core.NavigationFormSubmitted
	NavigationBackForward   = core.NavigationBackForward
	NavigationReload        = core.NavigationReload
	NavigationFormResubmit  = core.NavigationFormResubmit
	NavigationOther         = core.NavigationOther

	PageLoadStarted  = core.PageLoadStarted
	PageLoadFinished = core.PageLoadFinished
	PageLoadFailed   = core.PageLoadFailed

	DownloadRequested = core.DownloadRequested
	DownloadFinished  = core.DownloadFinished

	NativeZOrderAbove = core.NativeZOrderAbove
	NativeZOrderBelow = core.NativeZOrderBelow
)

// NewApp makes the application of this process on macOS, Windows or Linux. Its first CreateWindow or Run starts the
// native part, on the main goroutine. What another goroutine calls before Run, such as CreateWindow, waits for Run. A
// second application in the same process is refused with ErrPortOwnerExists.
func NewApp(opts ...AppOption) (core.App, error) {
	return newPlatformApp(func() AppOptions { return collectOptions(opts...) })
}

// ErrUnsupportedPlatform is returned by NewApp on operating systems without a native runtime backend.
var ErrUnsupportedPlatform = errors.New("runtime: unsupported platform")

// ProtocolHandlerFunc handles a custom URL scheme request (e.g., gouri://) and returns
// HTTP status code, response headers, and response body bytes.
type ProtocolHandlerFunc func(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (statusCode int, respHeaders map[string]string, respBody []byte)

// AppOptions holds platform-neutral configuration passed to NewApp.
type AppOptions struct {
	Startup            DesktopStartup
	ChannelInterceptor ChannelInterceptor
	// States contains the typed registrations added by WithState.
	States           []StateRegistration
	URISchemes       map[string]AsyncURIHandler
	RunEvent         RunEventHandler
	Setup            func(core.App) error
	SlimSetup        func(SlimApp) error
	Logger           *slog.Logger
	InitScripts      []string
	Router           func(ctx context.Context, raw []byte) (evalJS string, err error)
	DirectIPCHandler ipc.DirectIPCHandler
	// MainThreadCommands is what WithMainThreadCommands names.
	MainThreadCommands []string
	Scheme             string
	AssetProvider      core.AssetProvider
	ProtocolHandler    ProtocolHandlerFunc
	// ExtraProtocolHandlers holds handlers for additional URI schemes (for
	// example Tauri's "asset" protocol) registered next to Scheme.
	ExtraProtocolHandlers        map[string]ProtocolHandlerFunc
	SmokeTest                    bool
	SmokeTimeout                 time.Duration
	DevMode                      bool
	MenuItems                    []core.MenuItem
	AppMenu                      *AppMenu
	MenuHandler                  func(id string)
	MenuEvents                   []MenuEventHandler
	TrayIconEvents               []TrayIconEventHandler
	WindowEvents                 []WindowEventHandler
	WebviewEvents                []WebviewEventHandler
	OnPermissionRequest          PermissionRequestHandler
	OnWebviewPageLoad            WebviewPageLoadHandler
	OnWebviewProcessTerminate    func(Webview)
	OnWindowCloseRequested       func(label string) bool
	OnExitRequested              func() bool
	OnOpenURLs                   func(urls []string)
	OnReopen                     func(hasVisibleWindows bool) bool
	UserAgent                    string
	OnNavigation                 core.NavigationHandler
	OnPageLoad                   core.PageLoadHandler
	OnDownload                   core.DownloadHandler
	OnWindowFocusChanged         func(label string, focused bool)
	OnWindowResized              func(label string, width, height int)
	OnWindowMoved                func(label string, x, y int)
	OnWindowDestroyed            func(label string)
	OnWindowLiveResize           func(label string, resizing bool)
	OnWindowDPIChanged           func(label string, scaleFactor float64)
	OnWebContentProcessTerminate func(label string)
	DirectComposition            bool
	DataDirectory                string
	IPCPolicy                    *ipc.IPCPolicy
	CapabilityRouter             *ipc.Router
	LocalOrigins                 []string
	// TauriPlugins is what WithTauriPlugins adds.
	TauriPlugins []tauripluginref.Plugin
	// TauriRequestCommands is what WithTauriRequestCommands names.
	TauriRequestCommands []string
}

// AppOption configures a platform-native core.App created via NewApp.
type AppOption func(*AppOptions)

// WithSetup runs fn on the desktop event loop after the configured startup
// windows and assets are ready, before plugins receive the Ready event.
// Use it for the work of a Tauri Builder.setup callback. A returned error
// stops startup and is wrapped by Run. If both WithSetup and WithSlimSetup
// are given, the later option wins.
func WithSetup(fn func(core.App) error) AppOption {
	return func(o *AppOptions) {
		o.Setup = fn
		o.SlimSetup = nil
	}
}

// WithSlimSetup behaves like WithSetup (same moment, order, and error
// handling) but passes SlimApp so apps built with NewSlimApp do not link
// core.App or BindStruct. If both WithSetup and WithSlimSetup are given, the
// later option wins.
func WithSlimSetup(fn func(SlimApp) error) AppOption {
	return func(o *AppOptions) {
		o.SlimSetup = fn
		o.Setup = nil
	}
}

// WithLogger sets the structured logger used by the runtime.
func WithLogger(l *slog.Logger) AppOption {
	return func(o *AppOptions) {
		if l != nil {
			o.Logger = l
		}
	}
}

// WithInitScript appends a JavaScript snippet injected at document creation for every window.
func WithInitScript(js string) AppOption {
	return func(o *AppOptions) {
		if js != "" {
			o.InitScripts = append(o.InitScripts, js)
		}
	}
}

// WithRouter installs a custom IPC router function handling raw messages posted from JS.
func WithRouter(fn func(ctx context.Context, raw []byte) (evalJS string, err error)) AppOption {
	return func(o *AppOptions) {
		o.Router = fn
	}
}

// WithDirectIPCHandler installs a direct IPC handler invoked on both the
// single-hop /__ipc__/<cmd> custom-scheme fast-path and postMessage fallbacks
// with zero intermediate JSON envelope serialization.
func WithDirectIPCHandler(fn ipc.DirectIPCHandler) AppOption {
	return func(o *AppOptions) {
		o.DirectIPCHandler = fn
	}
}

// WithMainThreadCommands names commands that run on the main thread, one after the other in the order in which the pages
// call them, as a command of Tauri that is not async. The windows stand still meanwhile. Every other command runs on a
// goroutine of its own, and always those of Tauri's core that make a window, make, move or close a webview, or ask for the
// data stores of WebKit, because they wait for the main thread or must not run inside a callback of the webview.
func WithMainThreadCommands(names ...string) AppOption {
	return func(o *AppOptions) {
		o.MainThreadCommands = append(o.MainThreadCommands, names...)
	}
}

// WithTauriRequestCommands names application commands that read a Tauri
// request with tauricmd.NewRequest. For binary calls through the direct
// handler, the JSON argument is nil and the original bytes are available
// from the request. Other handlers still get the usual JSON byte array.
func WithTauriRequestCommands(names ...string) AppOption {
	return func(o *AppOptions) {
		o.TauriRequestCommands = append(o.TauriRequestCommands, names...)
	}
}

// WithRawIPCHandler installs a pre-encoded raw-byte IPC handler invoked on both
// the single-hop /__ipc__/<cmd> custom-scheme fast-path and postMessage fallbacks.
func WithRawIPCHandler(fn ipc.RawIPCHandler) AppOption {
	return func(o *AppOptions) {
		o.DirectIPCHandler = ipc.NewDirectIPCHandlerFromRaw(fn)
	}
}

// WithAssetProvider registers a core.AssetProvider for scheme (defaults to "gouri").
func WithAssetProvider(scheme string, provider core.AssetProvider) AppOption {
	return func(o *AppOptions) {
		if provider == nil {
			return
		}
		if trimmed := strings.TrimSpace(scheme); trimmed != "" {
			o.Scheme = trimmed
		}
		o.AssetProvider = provider
	}
}

// WithProtocolHandler registers a custom URL scheme request handler for scheme (defaults to "gouri").
// The first handler becomes the primary scheme; handlers for further schemes
// (such as "asset") are registered alongside it instead of replacing it.
func WithProtocolHandler(scheme string, fn ProtocolHandlerFunc) AppOption {
	return func(o *AppOptions) {
		if fn == nil {
			return
		}
		trimmed := strings.TrimSpace(scheme)
		if o.ProtocolHandler != nil && trimmed != "" && !strings.EqualFold(trimmed, o.Scheme) {
			if o.ExtraProtocolHandlers == nil {
				o.ExtraProtocolHandlers = make(map[string]ProtocolHandlerFunc)
			}
			o.ExtraProtocolHandlers[strings.ToLower(trimmed)] = fn
			return
		}
		if trimmed != "" {
			o.Scheme = trimmed
		}
		o.ProtocolHandler = fn
	}
}

// WithSmokeTest enables headless/offscreen smoke-test mode with a hard watchdog timeout.
func WithSmokeTest(timeout time.Duration) AppOption {
	return func(o *AppOptions) {
		o.SmokeTest = true
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		o.SmokeTimeout = timeout
	}
}

// WithDevMode explicitly enables or disables dev-server URL loading outside smoke-test mode.
func WithDevMode(enabled bool) AppOption {
	return func(o *AppOptions) {
		o.DevMode = enabled
	}
}

// AppMenu describes a desktop Tauri menu. Default selects Menu::default
// on the target platform. Otherwise an empty ID requests an automatically
// assigned ID and a non-nil empty submenu remains a submenu.
type AppMenu = core.AppMenu

// SetAppMenu replaces the menu of an already running application. Call
// it from WithSetup to mirror app.set_menu after the startup windows exist.
// Existing window-specific menus are preserved. Use WithAppMenu instead
// to provide the initial menu to the desktop builder.
func SetAppMenu(app SlimApp, menu AppMenu) error {
	a, ok := app.(interface {
		SetNativeAppMenu(AppMenu) error
	})
	if !ok {
		return errors.New("app menu: expected a running desktop application")
	}
	return a.SetNativeAppMenu(menu)
}

// WithAppMenu installs a native Tauri menu before opening any windows.
// Use the original accelerator strings, item IDs and predefined role names
// (such as Copy and CloseWindow). A nil Checked means an ordinary item.
// Without either menu option, only macOS supplies a default menu.
func WithAppMenu(menu AppMenu) AppOption {
	return func(o *AppOptions) {
		o.MenuItems = nil
		o.AppMenu = &menu
	}
}

// WithMenu configures declarative application menu items.
func WithMenu(items []core.MenuItem) AppOption {
	return func(o *AppOptions) {
		o.AppMenu = nil
		o.MenuItems = append([]core.MenuItem(nil), items...)
	}
}

// WithMenuHandler registers a callback for custom items in WithMenu.
// For Tauri menu events, use WithOnMenuEvent.
func WithMenuHandler(fn func(id string)) AppOption {
	return func(o *AppOptions) {
		o.MenuHandler = fn
	}
}

// WithOnWindowCloseRequested registers a callback invoked when a window close is requested.
// Return false to cancel the close (e.g., hide to tray instead), or true to allow it.
func WithOnWindowCloseRequested(fn func(label string) bool) AppOption {
	return func(o *AppOptions) {
		o.OnWindowCloseRequested = fn
	}
}

// WithOnExitRequested registers a callback invoked when application exit is requested.
// Return false to defer termination, or true to proceed.
func WithOnExitRequested(fn func() bool) AppOption {
	return func(o *AppOptions) {
		o.OnExitRequested = fn
	}
}

// WithOnOpenURLs registers a callback invoked when the OS opens custom URL schemes or files.
func WithOnOpenURLs(fn func(urls []string)) AppOption {
	return func(o *AppOptions) {
		o.OnOpenURLs = fn
	}
}

// WithOnReopen registers a callback invoked when the user activates/reopens the app.
func WithOnReopen(fn func(hasVisibleWindows bool) bool) AppOption {
	return func(o *AppOptions) {
		o.OnReopen = fn
	}
}

// WithUserAgent sets the default custom User-Agent applied to newly created windows
// when WindowOptions.UserAgent is empty.
func WithUserAgent(userAgent string) AppOption {
	return func(o *AppOptions) {
		o.UserAgent = userAgent
	}
}

// WithOnNavigation registers a navigation policy callback deciding whether each navigation proceeds.
func WithOnNavigation(fn core.NavigationHandler) AppOption {
	return func(o *AppOptions) {
		o.OnNavigation = fn
	}
}

// WithOnPageLoad registers a page load lifecycle observer callback.
func WithOnPageLoad(fn core.PageLoadHandler) AppOption {
	return func(o *AppOptions) {
		o.OnPageLoad = fn
	}
}

// WithOnDownload registers a download interception and completion callback.
func WithOnDownload(fn core.DownloadHandler) AppOption {
	return func(o *AppOptions) {
		o.OnDownload = fn
	}
}

// WithOnWindowFocusChanged registers a callback invoked whenever any window gains or loses focus.
func WithOnWindowFocusChanged(fn func(label string, focused bool)) AppOption {
	return func(o *AppOptions) {
		o.OnWindowFocusChanged = fn
	}
}

// WithOnWindowResized registers a callback invoked whenever any window's inner size changes.
func WithOnWindowResized(fn func(label string, width, height int)) AppOption {
	return func(o *AppOptions) {
		o.OnWindowResized = fn
	}
}

// WithOnWindowMoved reports a window's new outer position in physical pixels.
func WithOnWindowMoved(fn func(label string, x, y int)) AppOption {
	return func(o *AppOptions) {
		o.OnWindowMoved = fn
	}
}

// WithOnWindowDestroyed registers a callback invoked once when any window is destroyed.
func WithOnWindowDestroyed(fn func(label string)) AppOption {
	return func(o *AppOptions) {
		o.OnWindowDestroyed = fn
	}
}

// WithOnWindowLiveResize registers a callback invoked when interactive window resizing starts or ends.
func WithOnWindowLiveResize(fn func(label string, resizing bool)) AppOption {
	return func(o *AppOptions) {
		o.OnWindowLiveResize = fn
	}
}

// WithOnWindowDPIChanged registers a callback invoked when a window's display scale factor changes.
func WithOnWindowDPIChanged(fn func(label string, scaleFactor float64)) AppOption {
	return func(o *AppOptions) {
		o.OnWindowDPIChanged = fn
	}
}

// WithWindowLifecycleHooks installs a batch of cross-platform window and application lifecycle callbacks.
func WithWindowLifecycleHooks(hooks core.WindowLifecycleHooks) AppOption {
	return func(o *AppOptions) {
		if hooks.OnResized != nil {
			o.OnWindowResized = hooks.OnResized
		}
		if hooks.OnMoved != nil {
			o.OnWindowMoved = hooks.OnMoved
		}
		if hooks.OnFocused != nil {
			o.OnWindowFocusChanged = hooks.OnFocused
		}
		if hooks.OnCloseRequested != nil {
			o.OnWindowCloseRequested = hooks.OnCloseRequested
		}
		if hooks.OnDestroyed != nil {
			o.OnWindowDestroyed = hooks.OnDestroyed
		}
		if hooks.OnLiveResize != nil {
			o.OnWindowLiveResize = hooks.OnLiveResize
		}
		if hooks.OnDPIChanged != nil {
			o.OnWindowDPIChanged = hooks.OnDPIChanged
		}
		if hooks.OnExitRequested != nil {
			o.OnExitRequested = hooks.OnExitRequested
		}
		if hooks.OnReopen != nil {
			o.OnReopen = hooks.OnReopen
		}
	}
}

// WithOnWebContentProcessTerminate registers a recovery hook invoked when a WebView renderer/content process terminates abnormally.
func WithOnWebContentProcessTerminate(fn func(label string)) AppOption {
	return func(o *AppOptions) {
		o.OnWebContentProcessTerminate = fn
	}
}

// WithDataDirectory sets the directory in which the webviews keep what pages store: cookies, localStorage, IndexedDB
// and the cache. It must be an absolute path. Without it Gouri takes a directory of the application, which two
// programs with the same identifier share:
//
//	gourirt.WithDataDirectory(filepath.Join(home, "webview"))
//
// Pages do not find what they stored before in a new directory. The option has no effect on macOS, where WebKit
// chooses the place.
func WithDataDirectory(dir string) AppOption {
	return func(o *AppOptions) {
		o.DataDirectory = dir
	}
}

// WithDirectComposition is refused by NewApp on Windows with ErrPortUnavailable:
// WebView2 is hosted in a window, as in Tauri. On macOS and Linux this option is
// a no-op.
func WithDirectComposition(enabled bool) AppOption {
	return func(o *AppOptions) {
		o.DirectComposition = enabled
	}
}

// WithLocalOrigins names servers whose pages belong to the application besides
// its gouri:// protocol. An application that delivers its user interface from
// an HTTP server of its own needs it, because pages of other servers, on this
// machine too, are not trusted:
//
//	gourirt.WithLocalOrigins("http://127.0.0.1:8080")
//
// Each origin is exact; NewApp reports an error for wildcards. The devUrl does
// not need it during development.
func WithLocalOrigins(origins ...string) AppOption {
	return func(o *AppOptions) {
		o.LocalOrigins = append(o.LocalOrigins, origins...)
	}
}

// IsDevelopment reports whether the program runs under gouri dev, or with
// GOURI_DEV or GOURI_DEV_URL set by hand. It is false in every program made by
// gouri build.
func IsDevelopment() bool { return buildmode.Development() }

// WithCapabilityRouter binds a dedicated command router to this application's
// policy updates. Set the same initial policy on both. Use it only when the
// router belongs to this app and has no independent restrictions.
func WithCapabilityRouter(router *ipc.Router) AppOption {
	return func(o *AppOptions) { o.CapabilityRouter = router }
}

// WithIPCPolicy configures per-window and per-origin IPC capabilities enforced by the runtime.
func WithIPCPolicy(policy *ipc.IPCPolicy) AppOption {
	return func(o *AppOptions) {
		o.IPCPolicy = policy.Clone()
	}
}

// WithTauriPlugins adds plugins from pkg/tauriplugin or NewPluginBuilder in order. A plugin replaces an
// earlier one of the same name. A page needs a permission in the policy of WithIPCPolicy for each of their commands.
// They decide themselves which of their commands wait for something, so WithMainThreadCommands does not count for them.
func WithTauriPlugins(plugins ...tauripluginref.Plugin) AppOption {
	return func(o *AppOptions) {
		o.TauriPlugins = append(o.TauriPlugins, plugins...)
	}
}

func collectOptions(opts ...AppOption) AppOptions {
	cfg := AppOptions{
		Scheme: "gouri",
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if strings.TrimSpace(cfg.Scheme) == "" {
		cfg.Scheme = "gouri"
	}
	return cfg
}

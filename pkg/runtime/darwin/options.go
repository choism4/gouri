//go:build darwin && !ios

package darwin

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	pureobjc "github.com/ebitengine/purego/objc"
)

// Re-export WebView navigation, lifecycle, and download hook types.
type (
	NavigationType    = core.NavigationType
	NavigationRequest = core.NavigationRequest
	NavigationHandler = core.NavigationHandler
	PageLoadEventType = core.PageLoadEventType
	PageLoadEvent     = core.PageLoadEvent
	PageLoadHandler   = core.PageLoadHandler
	DownloadKind      = core.DownloadKind
	DownloadEvent     = core.DownloadEvent
	DownloadDecision  = core.DownloadDecision
	DownloadHandler   = core.DownloadHandler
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
)

// RouterFunc processes a raw IPC JSON payload from a webview and returns
// JavaScript code to evaluate back on the originating window.
type RouterFunc func(ctx context.Context, raw []byte) (evalJS string, err error)

// SchemeTask represents an active custom URL scheme request from WebKit
// (WKURLSchemeTask) that can be responded to synchronously or asynchronously.
type SchemeTask interface {
	URL() string
	Method() string
	Headers() map[string]string
	Body() []byte
	WindowLabel() string
	Respond(statusCode int, headers map[string]string, body []byte) error
	Fail(err error)
	Raw() pureobjc.ID
}

// SchemeHandler handles custom URL scheme requests registered with an App
// before WKWebView instantiation.
type SchemeHandler interface {
	StartURLSchemeTask(task SchemeTask)
	StopURLSchemeTask(task SchemeTask)
}

// SchemeHandlerFunc adapts a function into a SchemeHandler with a no-op StopURLSchemeTask.
type SchemeHandlerFunc func(task SchemeTask)

// StartURLSchemeTask implements SchemeHandler.
func (f SchemeHandlerFunc) StartURLSchemeTask(task SchemeTask) {
	f(task)
}

// StopURLSchemeTask implements SchemeHandler.
func (f SchemeHandlerFunc) StopURLSchemeTask(SchemeTask) {}

// ActivationPolicy controls how a macOS application appears in the Dock and menu bar.
type ActivationPolicy uintptr

const (
	// ActivationPolicyRegular displays the app in the Dock and menu bar as a normal foreground app.
	ActivationPolicyRegular ActivationPolicy = 0
	// ActivationPolicyAccessory hides the Dock icon and menu bar while still allowing windows.
	ActivationPolicyAccessory ActivationPolicy = 1
	// ActivationPolicyProhibited prevents the app from appearing in the Dock or creating UI.
	ActivationPolicyProhibited ActivationPolicy = 2
)

// Option configures a darwin App during NewApp.
type Option func(*App)

// WithLogger sets the structured logger used by the darwin runtime.
// Defaults to slog.New(slog.NewJSONHandler(os.Stderr, nil)).
func WithLogger(l *slog.Logger) Option {
	return func(a *App) {
		if l != nil {
			a.logger = l
		}
	}
}

// WithInitScript appends a JavaScript snippet to be injected into every window
// at WKUserScriptInjectionTimeAtDocumentStart.
func WithInitScript(js string) Option {
	return func(a *App) {
		if js != "" {
			a.initScripts = append(a.initScripts, js)
		}
	}
}

// WithRouter installs a custom IPC router function (such as pkg/ipc's Router)
// to handle raw messages posted from JS.
func WithRouter(fn func(ctx context.Context, raw []byte) (evalJS string, err error)) Option {
	return func(a *App) {
		a.router = fn
	}
}

// WithDirectIPCHandler installs a direct IPC handler invoked on both the
// single-hop /__ipc__/<cmd> custom-scheme fast-path and postMessage fallbacks
// with zero intermediate JSON envelope serialization.
func WithDirectIPCHandler(fn ipc.DirectIPCHandler) Option {
	return func(a *App) {
		a.directIPC = fn
	}
}

// WithRawIPCHandler installs a pre-encoded raw-byte IPC handler invoked on both
// the single-hop /__ipc__/<cmd> custom-scheme fast-path and postMessage fallbacks.
func WithRawIPCHandler(fn ipc.RawIPCHandler) Option {
	return func(a *App) {
		a.directIPC = ipc.NewDirectIPCHandlerFromRaw(fn)
	}
}

// WithAssetProvider registers a core.AssetProvider for the specified URL scheme
// (e.g., "gouri") using an internal WKURLSchemeHandler bridge.
func WithAssetProvider(scheme string, provider core.AssetProvider) Option {
	return func(a *App) {
		if scheme != "" && provider != nil {
			a.RegisterSchemeHandler(scheme, &assetProviderSchemeHandler{provider: provider})
		}
	}
}

// WithSchemeHandler registers a Go SchemeHandler for the specified URL scheme.
func WithSchemeHandler(scheme string, handler SchemeHandler) Option {
	return func(a *App) {
		a.RegisterSchemeHandler(scheme, handler)
	}
}

// WithObjCSchemeHandler registers a raw Objective-C WKURLSchemeHandler object ID
// for the specified URL scheme.
func WithObjCSchemeHandler(scheme string, handlerID pureobjc.ID) Option {
	return func(a *App) {
		a.RegisterObjCSchemeHandler(scheme, handlerID)
	}
}

// WithSmokeTest enables headless/accessory-friendly execution and a hard watchdog
// timeout that logs a structured JSON error and exits Run() with an error if the
// app does not Quit() before timeout elapses.
func WithSmokeTest(timeout time.Duration) Option {
	return func(a *App) {
		a.smokeTest = true
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		a.smokeTimeout = timeout
	}
}

// WithDevMode explicitly enables or disables dev-server URL loading from cfg.Build.DevURL
// when running outside smoke-test mode.
func WithDevMode(enabled bool) Option {
	return func(a *App) {
		a.devMode = enabled
	}
}

// WithMenu configures a custom declarative NSMenu hierarchy for the application.
// If omitted or empty, the runtime falls back to core.DefaultMenu.
func WithMenu(items []core.MenuItem) Option {
	return func(a *App) {
		a.menuItems = cloneMenuItems(items)
	}
}

// WithMenuHandler registers a callback invoked (on a background goroutine) whenever
// a custom menu item with a non-empty ID is clicked.
func WithMenuHandler(fn func(id string)) Option {
	return func(a *App) {
		a.menuHandler = fn
	}
}

// WithActivationPolicy sets the initial macOS NSApplicationActivationPolicy applied
// when initializing NSApplication.
func WithActivationPolicy(policy ActivationPolicy) Option {
	return func(a *App) {
		a.activationPolicy = policy
		a.hasActivationPolicy = true
	}
}

// WithOnWindowCloseRequested registers a callback invoked from NSWindowDelegate
// windowShouldClose: with the closing window's label. Return false to prevent the
// window from closing, or true to allow it.
func WithOnWindowCloseRequested(fn func(label string) bool) Option {
	return func(a *App) {
		a.onWindowCloseRequested = fn
	}
}

// WithOnExitRequested registers a callback invoked from NSApplicationDelegate
// applicationShouldTerminate: (Cmd+Q, app menu Quit, Dock quit, logout). Return
// false to prevent the exit (termination is cancelled), or true to let AppKit
// terminate the process; Run does not return in that case, so exit-time work
// belongs in this callback or in tauri://destroyed listeners.
func WithOnExitRequested(fn func() bool) Option {
	return func(a *App) {
		a.onExitRequested = fn
	}
}

// WithOnReopen registers a callback invoked from NSApplicationDelegate
// applicationShouldHandleReopen:hasVisibleWindows: when the user clicks the Dock icon.
func WithOnReopen(fn func(hasVisibleWindows bool) bool) Option {
	return func(a *App) {
		a.onReopen = fn
	}
}

// WithOnOpenURLs registers a callback invoked from NSApplicationDelegate
// application:openURLs: when macOS opens custom URL schemes or associated files.
func WithOnOpenURLs(fn func(urls []string)) Option {
	return func(a *App) {
		a.onOpenURLs = fn
	}
}

// WithUserAgent sets the default custom User-Agent applied to newly created WKWebView windows
// when WindowOptions.UserAgent is empty.
func WithUserAgent(userAgent string) Option {
	return func(a *App) {
		a.userAgent = userAgent
	}
}

// WithOnNavigation registers a navigation policy callback invoked by WKNavigationDelegate/WKUIDelegate.
func WithOnNavigation(fn core.NavigationHandler) Option {
	return func(a *App) {
		a.onNavigation = fn
	}
}

// WithOnPageLoad registers a page load lifecycle observer callback invoked by WKNavigationDelegate.
func WithOnPageLoad(fn core.PageLoadHandler) Option {
	return func(a *App) {
		a.onPageLoad = fn
	}
}

// WithOnDownload registers a download interception and completion callback invoked by WKDownloadDelegate.
func WithOnDownload(fn core.DownloadHandler) Option {
	return func(a *App) {
		a.onDownload = fn
	}
}

// WithOnWindowFocusChanged registers a callback invoked when any window gains or loses key focus.
func WithOnWindowFocusChanged(fn func(label string, focused bool)) Option {
	return func(a *App) {
		a.onWindowFocusChanged = fn
	}
}

// WithOnWindowResized registers a callback invoked when any window's content size changes.
func WithOnWindowResized(fn func(label string, width, height int)) Option {
	return func(a *App) {
		a.onWindowResized = fn
	}
}

// WithOnWindowDestroyed registers a callback invoked once when any window is destroyed.
func WithOnWindowDestroyed(fn func(label string)) Option {
	return func(a *App) {
		a.onWindowDestroyed = fn
	}
}

// WithOnWindowLiveResize registers a callback invoked when interactive window resizing starts or ends.
func WithOnWindowLiveResize(fn func(label string, resizing bool)) Option {
	return func(a *App) {
		a.onWindowLiveResize = fn
	}
}

// WithOnWindowDPIChanged registers a callback invoked when a window's backing scale factor changes.
func WithOnWindowDPIChanged(fn func(label string, scaleFactor float64)) Option {
	return func(a *App) {
		a.onWindowDPIChanged = fn
	}
}

// WithWindowLifecycleHooks installs a batch of cross-platform window and application lifecycle callbacks.
func WithWindowLifecycleHooks(hooks core.WindowLifecycleHooks) Option {
	return func(a *App) {
		a.SetWindowLifecycleHooks(hooks)
	}
}

// WithHighRefreshRate opts WKWebView out of WebKit's near-60fps rendering cap
// on high-refresh-rate displays when supported.
func WithHighRefreshRate(enabled bool) Option {
	return func(a *App) {
		a.highRefreshRate = enabled
	}
}

// WithOnWebContentProcessTerminate registers a recovery hook invoked when WKWebView's
// web content process terminates abnormally (webViewWebContentProcessDidTerminate:).
func WithOnWebContentProcessTerminate(fn func(label string)) Option {
	return func(a *App) {
		a.onWebContentProcessTerminate = fn
	}
}

// WithLocalOrigins names servers whose pages belong to the application besides
// its gouri:// protocol, for example a local HTTP server that delivers the user
// interface. Each origin is exact, such as "http://127.0.0.1:8080".
func WithLocalOrigins(origins ...string) Option {
	return func(a *App) {
		for _, raw := range origins {
			origin, err := ipc.ExactOrigin(raw)
			if err != nil {
				a.optionErr = errors.Join(a.optionErr, err)
				continue
			}
			a.localOrigins = append(a.localOrigins, origin)
		}
	}
}

// WithIPCPolicy configures per-window and per-origin IPC capabilities enforced by the runtime.
func WithIPCPolicy(policy *ipc.IPCPolicy) Option {
	return func(a *App) {
		a.ipcPolicy = policy.Clone()
	}
}

// WithIcon configures an application icon (PNG or any image format supported by
// NSImage initWithData:) applied via NSApplication.setApplicationIconImage: on startup.
// Useful for unbundled `go run` / `gouri dev` sessions.
func WithIcon(pngBytes []byte) Option {
	copied := append([]byte(nil), pngBytes...)
	return func(a *App) {
		a.appIcon = copied
	}
}

// SmokeTestOptionsFromEnv inspects os.Args for "--smoke-test" and the environment
// for GOURI_SMOKE_TEST=1/true/yes, returning WithSmokeTest options if enabled.
// Optional GOURI_SMOKE_TIMEOUT overrides the default 10s watchdog duration.
func SmokeTestOptionsFromEnv() []Option {
	enabled := false
	for _, arg := range os.Args[1:] {
		if arg == "--smoke-test" || strings.HasPrefix(arg, "--smoke-test=") {
			if arg == "--smoke-test" {
				enabled = true
				break
			}
			val := strings.TrimPrefix(arg, "--smoke-test=")
			if isTruthy(val) {
				enabled = true
				break
			}
		}
	}
	if !enabled && isTruthy(os.Getenv("GOURI_SMOKE_TEST")) {
		enabled = true
	}
	if !enabled {
		return nil
	}

	timeout := 10 * time.Second
	if raw := strings.TrimSpace(os.Getenv("GOURI_SMOKE_TIMEOUT")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			timeout = d
		}
	}
	return []Option{WithSmokeTest(timeout)}
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

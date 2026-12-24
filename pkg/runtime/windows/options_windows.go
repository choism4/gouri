//go:build windows

package windows

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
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

// Option configures a Windows App during NewApp.
type Option func(*App)

// WithLogger sets the structured logger used by the Windows runtime.
func WithLogger(l *slog.Logger) Option {
	return func(a *App) {
		if l != nil {
			a.logger = l
		}
	}
}

// WithInitScript appends a JavaScript snippet to be injected into every window
// via ICoreWebView2::AddScriptToExecuteOnDocumentCreated.
func WithInitScript(js string) Option {
	return func(a *App) {
		if js != "" {
			a.initScripts = append(a.initScripts, js)
		}
	}
}

// WithRouter installs a custom IPC router function to handle raw messages posted from JS.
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

// WithAssetProvider registers a core.AssetProvider for the specified URL scheme (e.g., "gouri").
func WithAssetProvider(scheme string, provider core.AssetProvider) Option {
	return func(a *App) {
		if scheme != "" && provider != nil {
			a.RegisterSchemeHandler(scheme, &AssetProviderSchemeHandler{Provider: provider})
		}
	}
}

// WithSchemeHandler registers a Go SchemeHandler for the specified URL scheme.
func WithSchemeHandler(scheme string, handler SchemeHandler) Option {
	return func(a *App) {
		a.RegisterSchemeHandler(scheme, handler)
	}
}

// WithSmokeTest enables offscreen/non-activating window execution and a hard watchdog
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

// WithMenu stores declarative menu items for API parity with darwin.
func WithMenu(items []core.MenuItem) Option {
	return func(a *App) {
		a.menuItems = append([]core.MenuItem(nil), items...)
	}
}

// WithMenuHandler registers a callback for custom menu item activations.
func WithMenuHandler(fn func(id string)) Option {
	return func(a *App) {
		a.menuHandler = fn
	}
}

// WithOnWindowCloseRequested registers a callback invoked from WM_CLOSE with the closing
// window's label. Return false to prevent closing (e.g., to hide to tray), or true to allow it.
func WithOnWindowCloseRequested(fn func(label string) bool) Option {
	return func(a *App) {
		a.onWindowCloseRequested = fn
	}
}

// WithOnExitRequested registers a callback invoked before application exit is finalized.
// Return false to defer termination, or true to proceed.
func WithOnExitRequested(fn func() bool) Option {
	return func(a *App) {
		a.onExitRequested = fn
	}
}

// WithOnOpenURLs registers a callback invoked when deep-link URLs or files are dispatched to the app.
func WithOnOpenURLs(fn func(urls []string)) Option {
	return func(a *App) {
		a.onOpenURLs = fn
	}
}

// WithOnReopen registers a callback invoked when the app is reactivated/reopened.
// On Windows, this provides cross-platform parity with macOS Dock reopen activation.
func WithOnReopen(fn func(hasVisibleWindows bool) bool) Option {
	return func(a *App) {
		a.onReopen = fn
	}
}

// WithUserDataFolder overrides the WebView2 user data folder path.
func WithUserDataFolder(dir string) Option {
	return func(a *App) {
		a.userDataFolder = strings.TrimSpace(dir)
	}
}

// WithBrowserExecutableFolder overrides the optional fixed-version WebView2 runtime path.
func WithBrowserExecutableFolder(dir string) Option {
	return func(a *App) {
		a.browserExecutableFolder = strings.TrimSpace(dir)
	}
}

// WithUserAgent sets the default custom User-Agent applied to newly created WebView2 windows
// when WindowOptions.UserAgent is empty.
func WithUserAgent(userAgent string) Option {
	return func(a *App) {
		a.userAgent = userAgent
	}
}

// WithOnNavigation registers a navigation policy callback invoked by WebView2 NavigationStarting/NewWindowRequested.
func WithOnNavigation(fn core.NavigationHandler) Option {
	return func(a *App) {
		a.onNavigation = fn
	}
}

// WithOnPageLoad registers a page load lifecycle observer callback invoked by WebView2 NavigationStarting/Completed.
func WithOnPageLoad(fn core.PageLoadHandler) Option {
	return func(a *App) {
		a.onPageLoad = fn
	}
}

// WithOnDownload registers a download interception and completion callback invoked by WebView2 DownloadStarting.
func WithOnDownload(fn core.DownloadHandler) Option {
	return func(a *App) {
		a.onDownload = fn
	}
}

// WithOnWindowFocusChanged registers a callback invoked whenever a window gains or loses focus.
func WithOnWindowFocusChanged(fn func(label string, focused bool)) Option {
	return func(a *App) {
		a.onWindowFocusChanged = fn
	}
}

// WithOnWindowResized registers a callback invoked when any window's client size changes.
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

// WithOnWindowLiveResize registers a callback invoked on WM_ENTERSIZEMOVE / WM_EXITSIZEMOVE.
func WithOnWindowLiveResize(fn func(label string, resizing bool)) Option {
	return func(a *App) {
		a.onWindowLiveResize = fn
	}
}

// WithOnWindowDPIChanged registers a callback invoked on WM_DPICHANGED with the new scale factor.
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

// WithDirectComposition enables DirectComposition visual hosting via
// ICoreWebView2Environment3::CreateCoreWebView2CompositionController so callers
// can layer native swapchain visuals behind or above the WebView2 visual tree.
func WithDirectComposition(enabled bool) Option {
	return func(a *App) {
		a.useDirectComposition = enabled
	}
}

// WithOnWebContentProcessTerminate registers a recovery hook invoked when WebView2's
// browser/renderer process fails (ICoreWebView2::add_ProcessFailed).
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

// WithIcon sets a default runtime window icon (encoded PNG or ICO bytes) applied
// via WM_SETICON to newly created windows. When omitted or empty, windows retain
// the executable's embedded icon resource (32512) loaded onto the window class.
func WithIcon(data []byte) Option {
	copied := append([]byte(nil), data...)
	return func(a *App) {
		a.defaultIcon = copied
	}
}

// SmokeTestOptionsFromEnv inspects os.Args for "--smoke-test" and the environment
// for GOURI_SMOKE_TEST=1/true/yes, returning WithSmokeTest options if enabled.
func SmokeTestOptionsFromEnv() []Option {
	enabled := false
	for _, arg := range os.Args[1:] {
		if arg == "--smoke-test" || strings.HasPrefix(arg, "--smoke-test=") {
			if arg == "--smoke-test" {
				enabled = true
				break
			}
			if isTruthy(strings.TrimPrefix(arg, "--smoke-test=")) {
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

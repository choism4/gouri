//go:build linux && (!android || !gouri_port)

package linux

import (
	"context"
	"errors"
	"log/slog"
	"os"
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

// Option configures a linux App during NewApp.
type Option func(*App)

// WithLogger sets the structured logger used by the linux runtime.
// Defaults to slog.New(slog.NewJSONHandler(os.Stderr, nil)).
func WithLogger(l *slog.Logger) Option {
	return func(a *App) {
		if l != nil {
			a.logger = l
		}
	}
}

// WithInitScript appends a JavaScript snippet to be injected into every window
// at WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START.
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
// (e.g., "gouri") using an internal WebKitGTK URI scheme handler bridge.
func WithAssetProvider(scheme string, provider core.AssetProvider) Option {
	return func(a *App) {
		if scheme != "" && provider != nil {
			a.mu.Lock()
			a.assetProvider = provider
			a.mu.Unlock()
			a.RegisterSchemeHandler(scheme, a.buildDefaultSchemeHandler(provider))
		}
	}
}

// WithBinaryRegistry mounts an *ipc.BinaryRegistry on the default "gouri://"
// custom scheme handler so gouri://localhost/binary/<name> and gouri://binary/<name>
// bypass JSON serialization.
func WithBinaryRegistry(binaries *ipc.BinaryRegistry) Option {
	return func(a *App) {
		if binaries != nil {
			a.mu.Lock()
			a.binaries = binaries
			a.mu.Unlock()
			a.refreshDefaultSchemeHandler()
		}
	}
}

// WithLocalFileRoot authorizes one or more local filesystem directories for
// serving convertFileSrc URLs over the default "gouri://" scheme handler.
func WithLocalFileRoot(roots ...string) Option {
	return func(a *App) {
		parsed := makeLocalFileRoots(roots)
		if len(parsed) > 0 {
			a.mu.Lock()
			a.localRoots = append(a.localRoots, parsed...)
			a.mu.Unlock()
			a.refreshDefaultSchemeHandler()
		}
	}
}

// WithSchemeHandler registers a Go SchemeHandler for the specified URL scheme.
func WithSchemeHandler(scheme string, handler SchemeHandler) Option {
	return func(a *App) {
		a.RegisterSchemeHandler(scheme, handler)
	}
}

// WithSmokeTest enables smoke-test mode (compatible with both desktop displays
// and xvfb-run) with a hard watchdog timeout that logs a structured JSON error
// and exits Run() with an error if the app does not Quit() before timeout elapses.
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

// WithMenu configures a custom declarative menu hierarchy for the application.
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

// WithOnWindowCloseRequested registers a callback invoked from GTK3 delete-event with
// the closing window's label. Return false to prevent closing (e.g., hide to tray), or true to allow it.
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
// On Linux, this provides cross-platform parity with macOS Dock reopen activation.
func WithOnReopen(fn func(hasVisibleWindows bool) bool) Option {
	return func(a *App) {
		a.onReopen = fn
	}
}

// WithUserAgent sets the default custom User-Agent applied to newly created WebKitGTK windows
// when WindowOptions.UserAgent is empty.
func WithUserAgent(userAgent string) Option {
	return func(a *App) {
		a.userAgent = userAgent
	}
}

// WithOnNavigation registers a navigation policy callback invoked by WebKitGTK decide-policy.
func WithOnNavigation(fn core.NavigationHandler) Option {
	return func(a *App) {
		a.onNavigation = fn
	}
}

// WithOnPageLoad registers a page load lifecycle observer callback invoked by WebKitGTK load-changed/load-failed.
func WithOnPageLoad(fn core.PageLoadHandler) Option {
	return func(a *App) {
		a.onPageLoad = fn
	}
}

// WithOnDownload registers a download interception and completion callback invoked by WebKitGTK download-started.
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

// WithOnWindowResized registers a callback invoked when any window's size changes.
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

// WithOnWindowLiveResize registers a callback invoked on interactive resize transitions.
func WithOnWindowLiveResize(fn func(label string, resizing bool)) Option {
	return func(a *App) {
		a.onWindowLiveResize = fn
	}
}

// WithOnWindowDPIChanged registers a callback invoked when a window's display scale factor changes.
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

// WithOnWebContentProcessTerminate registers a recovery hook invoked when WebKitGTK's
// web process terminates abnormally (web-process-terminated signal).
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

// WithIcon configures a default runtime window icon (encoded PNG or other format
// supported by gdk_pixbuf_loader) applied to newly created GTK windows via
// gtk_window_set_icon.
func WithIcon(pngBytes []byte) Option {
	copied := append([]byte(nil), pngBytes...)
	return func(a *App) {
		a.defaultIcon = copied
	}
}

// SmokeTestOptionsFromEnv inspects os.Args for "--smoke-test" and the environment
// for GOURI_SMOKE_TEST=1/true/yes, returning WithSmokeTest options if enabled.
// Optional GOURI_SMOKE_TIMEOUT overrides the default 10s watchdog duration.
func SmokeTestOptionsFromEnv() []Option {
	enabled, timeout := parseSmokeTestConfig(
		os.Args[1:],
		os.Getenv("GOURI_SMOKE_TEST"),
		os.Getenv("GOURI_SMOKE_TIMEOUT"),
	)
	if !enabled {
		return nil
	}
	return []Option{WithSmokeTest(timeout)}
}

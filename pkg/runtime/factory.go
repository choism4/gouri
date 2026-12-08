package runtime

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

// ErrUnsupportedPlatform is returned by NewApp on operating systems without a native runtime backend.
var ErrUnsupportedPlatform = errors.New("runtime: unsupported platform")

// ProtocolHandlerFunc handles a custom URL scheme request (e.g., gouri://) and returns
// HTTP status code, response headers, and response body bytes.
type ProtocolHandlerFunc func(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (statusCode int, respHeaders map[string]string, respBody []byte)

// AppOptions holds platform-neutral configuration passed to NewApp.
type AppOptions struct {
	Logger          *slog.Logger
	InitScripts     []string
	Router          func(ctx context.Context, raw []byte) (evalJS string, err error)
	Scheme          string
	AssetProvider   core.AssetProvider
	ProtocolHandler ProtocolHandlerFunc
	SmokeTest       bool
	SmokeTimeout    time.Duration
	DevMode         bool
	MenuItems              []core.MenuItem
	MenuHandler            func(id string)
	OnWindowCloseRequested func(label string) bool
	OnExitRequested        func() bool
	OnOpenURLs             func(urls []string)
	OnReopen               func(hasVisibleWindows bool) bool
}

// AppOption configures a platform-native core.App created via NewApp.
type AppOption func(*AppOptions)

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
func WithProtocolHandler(scheme string, fn ProtocolHandlerFunc) AppOption {
	return func(o *AppOptions) {
		if fn == nil {
			return
		}
		if trimmed := strings.TrimSpace(scheme); trimmed != "" {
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

// WithMenu configures declarative application menu items.
func WithMenu(items []core.MenuItem) AppOption {
	return func(o *AppOptions) {
		o.MenuItems = append([]core.MenuItem(nil), items...)
	}
}

// WithMenuHandler registers a callback invoked when a custom menu item is activated.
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

// NewApp constructs the native OS runtime implementing core.App for the active GOOS.
func NewApp(opts ...AppOption) (core.App, error) {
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
	return newPlatformApp(cfg)
}

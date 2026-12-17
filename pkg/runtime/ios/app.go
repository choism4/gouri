// Package ios is the iOS runtime backend for Gouri.
//
// Unlike the desktop backends (pkg/runtime/darwin, windows, linux), the iOS
// backend does not own the process or the window: UIKit owns both. The app
// entry point is a Swift host (see mobile/ios/template) that creates a
// WKWebView and links the Go core as a static archive built with
// -buildmode=c-archive (see mobile/ios/gocore). This package is the
// host-neutral Go side of that arrangement:
//
//   - It implements core.App so command registration (Bind/BindStruct) and
//     configuration look the same as on desktop.
//   - HandleInvoke is the synchronous JS -> Go -> JS round trip the Swift
//     host calls through the C ABI: request JSON in, resolve JS out.
//   - Emit (unsolicited Go -> JS) needs a Host that can evaluate JavaScript
//     in the webview. Across the C ABI that requires a registered callback,
//     which is not wired up yet; without a Host, Emit returns ErrNoHost
//     instead of silently dropping the event.
//
// This package deliberately imports only pkg/core and pkg/ipc. It must not
// import pkg/runtime/darwin, pkg/protocol, or pkg/plugin: GOOS=ios also
// satisfies the "darwin" build tag, so those packages' darwin files (AppKit
// assumptions, purego) activate on iOS and do not compile with
// CGO_ENABLED=0. See mobile/ios/DESIGN.md.
//
// The platform-neutral code in this file has no build tag so it compiles and
// is unit-tested on any host; iOS-only declarations live in host_ios.go.
package ios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

var (
	_ core.App    = (*App)(nil)
	_ core.Window = (*Window)(nil)
)

// ErrNoHost is returned when an operation needs the Swift/UIKit host
// (evaluating JS, loading a URL) but none was registered with WithHost.
var ErrNoHost = errors.New("ios: no host registered (see WithHost)")

// ErrSingleWindow is returned by CreateWindow when a window already exists.
// iOS apps have one fullscreen webview; multi-window (iPad scenes) is not
// supported yet.
var ErrSingleWindow = errors.New("ios: only one window is supported")

// Host is implemented by the native side hosting the WKWebView. On iOS the
// implementation lives in Swift and reaches Go through the C ABI; in tests
// it is a fake. Implementations must be safe to call from any goroutine and
// must hop to the main thread themselves before touching UIKit/WebKit.
type Host interface {
	// EvalJS evaluates JavaScript in the webview.
	EvalJS(js string) error
	// LoadURL navigates the webview.
	LoadURL(url string) error
}

// App implements core.App for iOS. The zero value is not usable; use NewApp.
type App struct {
	mu     sync.RWMutex
	cfg    core.Config
	hasCfg bool
	host   Host
	logger *slog.Logger
	window *Window

	router *ipc.Router

	quitOnce sync.Once
	quitCh   chan struct{}
}

// Option configures an App created via NewApp.
type Option func(*App)

// WithHost registers the native host used by Emit and Window.Eval/LoadURL.
func WithHost(h Host) Option {
	return func(a *App) {
		if h != nil {
			a.host = h
		}
	}
}

// WithLogger sets the structured logger used by the runtime.
func WithLogger(l *slog.Logger) Option {
	return func(a *App) {
		if l != nil {
			a.logger = l
		}
	}
}

// WithRouter installs a pre-configured IPC router (for example one shared
// with plugin registration) instead of a fresh one.
func WithRouter(r *ipc.Router) Option {
	return func(a *App) {
		if r != nil {
			a.router = r
		}
	}
}

// NewApp creates an iOS Gouri app. It does not start any native loop: UIKit
// owns the main run loop and calls into Go through HandleInvoke.
func NewApp(opts ...Option) (*App, error) {
	a := &App{
		router: ipc.NewRouter(),
		quitCh: make(chan struct{}),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}
	return a, nil
}

// Configure stores the app configuration. Window size/title fields are
// desktop concepts and are ignored on iOS (fullscreen webview); product
// name/identifier are expected to match the Xcode project, which is the
// source of truth for bundle metadata.
func (a *App) Configure(cfg core.Config) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = cfg
	a.hasCfg = true
	return nil
}

// Config returns the stored configuration and whether Configure was called.
func (a *App) Config() (core.Config, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg, a.hasCfg
}

// Bind registers an invoke command handler.
func (a *App) Bind(command string, handler core.InvokeHandler) {
	a.router.Bind(command, handler)
}

// BindStruct registers the exported methods of receiver as invoke commands,
// using the same reflection binder as the desktop runtimes.
func (a *App) BindStruct(receiver any) error {
	return a.router.BindStruct(receiver)
}

// Router exposes the underlying IPC router for advanced registration
// (fallback handlers, policies, plugin wiring).
func (a *App) Router() *ipc.Router {
	return a.router
}

// Emit sends an event to JS listeners. It requires a Host; see ErrNoHost.
func (a *App) Emit(event string, payload any) error {
	js, err := ipc.FormatEmitJS(event, payload)
	if err != nil {
		return err
	}
	host := a.getHost()
	if host == nil {
		return ErrNoHost
	}
	return host.EvalJS(js)
}

// CreateWindow returns the single fullscreen window. The first call creates
// it; subsequent calls return ErrSingleWindow. Size/title options are
// accepted for API parity and ignored.
func (a *App) CreateWindow(opts core.WindowOptions) (core.Window, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.window != nil {
		return nil, ErrSingleWindow
	}
	label := opts.Label
	if label == "" {
		label = core.DefaultWindowLabel
	}
	a.window = &Window{app: a, id: label, title: opts.Title}
	return a.window, nil
}

// Run blocks until Quit is called. On iOS the UIKit run loop is already
// running on the main thread, so Run is only for API parity with desktop
// (call it on a goroutine if at all); it never touches UIKit.
func (a *App) Run() error {
	<-a.quitCh
	return nil
}

// Quit unblocks Run. It does not terminate the iOS app; iOS apps are not
// expected to quit themselves.
func (a *App) Quit() {
	a.quitOnce.Do(func() { close(a.quitCh) })
}

// HandleInvoke runs one invoke request (the JSON the JS bridge posts to
// window.webkit.messageHandlers.gouri) and returns the JavaScript the host
// must evaluate in the webview to settle the pending promise
// (window.__GOURI_INTERNALS__.resolve(...)).
//
// It is safe for concurrent use and may block for as long as the command
// handler blocks, so the host must call it off the main thread.
func (a *App) HandleInvoke(ctx context.Context, raw []byte) (string, error) {
	resp := a.router.HandleRaw(ctx, raw)
	return ipc.FormatResolveJS(resp)
}

// HandleInvokeJSON is HandleInvoke returning the raw InvokeResponse JSON
// instead of resolve JS, for hosts that prefer to wrap it themselves.
func (a *App) HandleInvokeJSON(ctx context.Context, raw []byte) ([]byte, error) {
	resp := a.router.HandleRaw(ctx, raw)
	return json.Marshal(resp)
}

// InitScript returns the document-start user script the host injects into
// the WKWebView: the shared Gouri bridge (window.__GOURI__ /
// window.__TAURI_INTERNALS__) with the direct-IPC fetch transport disabled,
// because the iOS scheme handler does not serve /__ipc__/ yet; invoke falls
// back to WKScriptMessageHandler postMessage, which is the transport
// HandleInvoke implements.
func (a *App) InitScript() string {
	label := core.DefaultWindowLabel
	a.mu.RLock()
	if a.window != nil {
		label = a.window.id
	}
	a.mu.RUnlock()
	labelJSON, err := json.Marshal(label)
	if err != nil {
		labelJSON = []byte(`"main"`)
	}
	return fmt.Sprintf("window.__GOURI_WINDOW_LABEL__ = %s;\n", labelJSON) +
		ipc.BridgeScript() +
		"\nif (window.__GOURI_INTERNALS__) { window.__GOURI_INTERNALS__.directIPC = false; }\n"
}

func (a *App) getHost() Host {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.host
}

// Window is the single fullscreen iOS webview window.
type Window struct {
	app   *App
	id    string
	title string

	mu     sync.Mutex
	closed bool
}

// ID returns the window label.
func (w *Window) ID() string { return w.id }

// SetTitle records the title; iOS has no window chrome to show it in.
func (w *Window) SetTitle(title string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.title = title
}

// SetSize is a no-op: the webview is always fullscreen on iOS.
func (w *Window) SetSize(width, height int) {}

// Eval evaluates JavaScript in the webview via the Host.
func (w *Window) Eval(js string) error {
	host := w.app.getHost()
	if host == nil {
		return ErrNoHost
	}
	return host.EvalJS(js)
}

// LoadURL navigates the webview via the Host.
func (w *Window) LoadURL(url string) error {
	host := w.app.getHost()
	if host == nil {
		return ErrNoHost
	}
	return host.LoadURL(url)
}

// Close marks the window closed. It does not tear down the WKWebView; the
// host owns its lifecycle.
func (w *Window) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	return nil
}

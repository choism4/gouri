//go:build windows

package windows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	syswv2 "github.com/choism4/gouri/internal/port/sys/webview2"
)

var (
	_ core.App                       = (*App)(nil)
	_ core.NativeWindowController    = (*App)(nil)
	_ core.NativeChildHost           = (*App)(nil)
	_ core.MainThreadDispatcher      = (*App)(nil)
	_ core.WindowLifecycleHookSetter = (*App)(nil)
	_ core.MonitorProvider           = (*App)(nil)
)

// App implements core.App using Win32 windows and Microsoft Edge WebView2 (Zero-Cgo).
type App struct {
	mu                      sync.RWMutex
	cfg                     core.Config
	hasCfg                  bool
	logger                  *slog.Logger
	initScripts             []string
	router                  func(ctx context.Context, raw []byte) (evalJS string, err error)
	directIPC               ipc.DirectIPCHandler
	handlers                map[string]core.InvokeHandler
	schemeHandlers          map[string]SchemeHandler
	windows                 []*Window
	smokeTest               bool
	smokeTimeout            time.Duration
	devMode                 bool
	userDataFolder          string
	tempUserDataFolder      string
	browserExecutableFolder string

	menuItems   []core.MenuItem
	menuHandler func(id string)

	onWindowCloseRequested func(label string) bool
	onExitRequested        func() bool
	onReopen               func(hasVisibleWindows bool) bool
	onOpenURLs             func(urls []string)

	userAgent                    string
	onNavigation                 core.NavigationHandler
	onPageLoad                   core.PageLoadHandler
	onDownload                   core.DownloadHandler
	onWindowFocusChanged         func(label string, focused bool)
	onWindowResized              func(label string, width, height int)
	onWindowDestroyed            func(label string)
	onWindowLiveResize           func(label string, resizing bool)
	onWindowDPIChanged           func(label string, scaleFactor float64)
	onWebContentProcessTerminate func(label string)
	useDirectComposition         bool
	defaultIcon                  []byte
	appliedAUMID                 string
	ipcPolicy                    *ipc.IPCPolicy
	ipcResponses                 *ipc.ResponseStore
	directInflight               *ipc.DirectInflightTracker

	running      atomic.Bool
	quitOnce     sync.Once
	quitCh       chan struct{}
	mainThreadID atomic.Uint32

	runErrMu sync.Mutex
	runErr   error

	initMu       sync.Mutex
	mainInited   bool
	comInited    bool
	dispatchHWND uintptr
	dispatcher   *winMainDispatcher

	envMu       sync.Mutex
	env         *ICoreWebView2Environment
	envCreating bool
	envErr      error
	envWaiters  []func(*ICoreWebView2Environment, error)
}

// NewApp creates a new Windows Gouri runtime App.
func NewApp(opts ...Option) (*App, error) {
	a := &App{
		logger:         slog.New(slog.NewJSONHandler(os.Stderr, nil)),
		handlers:       make(map[string]core.InvokeHandler),
		schemeHandlers: make(map[string]SchemeHandler),
		ipcResponses:   ipc.NewResponseStore(),
		directInflight: ipc.NewDirectInflightTracker(ipc.DefaultDirectInflightGrace),
		quitCh:         make(chan struct{}),
	}
	a.dispatcher = newWinMainDispatcher(a.postDispatchWakeup)
	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}
	return a, nil
}

// Logger returns the structured logger configured on the App.
func (a *App) Logger() *slog.Logger {
	a.mu.RLock()
	l := a.logger
	a.mu.RUnlock()
	return l
}

// Configure applies application configuration, including optional embedded fs.FS assets.
func (a *App) Configure(cfg core.Config) error {
	a.mu.Lock()
	a.cfg = cfg
	a.hasCfg = true
	csp := strings.TrimSpace(cfg.App.Security.CSP)

	if cfg.Assets != nil {
		if _, exists := a.schemeHandlers["gouri"]; !exists {
			a.schemeHandlers["gouri"] = &AssetProviderSchemeHandler{
				Provider: &fsAssetProvider{fsys: cfg.Assets},
				CSP:      csp,
			}
		}
	}
	if csp != "" {
		for _, h := range a.schemeHandlers {
			if ap, ok := h.(*AssetProviderSchemeHandler); ok && ap.CSP == "" {
				ap.CSP = csp
			}
		}
	}
	a.mu.Unlock()
	a.applyAppUserModelID()
	return nil
}

// AppIdentifier returns the trimmed application identifier from Configure, or "" if unset.
func (a *App) AppIdentifier() string {
	if a == nil {
		return ""
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	if !a.hasCfg {
		return ""
	}
	return NormalizeAppUserModelID(a.cfg.Identifier)
}

func (a *App) applyAppUserModelID() {
	if a == nil {
		return
	}
	a.mu.Lock()
	var id string
	if a.hasCfg {
		id = NormalizeAppUserModelID(a.cfg.Identifier)
	}
	if id == "" || id == a.appliedAUMID {
		a.mu.Unlock()
		return
	}
	a.appliedAUMID = id
	a.mu.Unlock()

	syswin32.SetProcessAppUserModelID(id)
}

// Bind registers an IPC invoke handler for command.
func (a *App) Bind(command string, handler core.InvokeHandler) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if handler == nil {
		delete(a.handlers, command)
		return
	}
	a.handlers[command] = handler
}

// BindStruct reflects exported methods on receiver and binds them as lowerCamelCase IPC commands.
func (a *App) BindStruct(receiver any) error {
	return BindStructMethods(receiver, a.Bind)
}

// RegisterSchemeHandler registers a Go SchemeHandler for a custom URL scheme (e.g., "gouri").
func (a *App) RegisterSchemeHandler(scheme string, handler SchemeHandler) {
	lower := strings.ToLower(strings.TrimSpace(scheme))
	if lower == "" || handler == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if ap, ok := handler.(*AssetProviderSchemeHandler); ok && ap.CSP == "" && a.hasCfg {
		ap.CSP = strings.TrimSpace(a.cfg.App.Security.CSP)
	}
	a.schemeHandlers[lower] = handler
}

// Emit broadcasts an event to all open windows by dispatching a DOM CustomEvent
// named "gouri://<event>" with detail set to the JSON-marshaled payload.
func (a *App) Emit(event string, payload any) error {
	return a.EmitTo("", event, payload)
}

// EmitTo dispatches a DOM CustomEvent named "gouri://<event>" to the window matching label.
// If label is empty or "*", the event is broadcast to all open windows.
func (a *App) EmitTo(label string, event string, payload any) error {
	js, err := BuildEmitJS(event, payload)
	if err != nil {
		return err
	}

	target := strings.TrimSpace(label)
	if target != "" && target != "*" {
		w, ok := a.WindowByLabel(target)
		if !ok {
			return fmt.Errorf("window %q not found", target)
		}
		return w.Eval(js)
	}

	a.mu.RLock()
	wins := append([]*Window(nil), a.windows...)
	a.mu.RUnlock()

	var firstErr error
	for _, w := range wins {
		if err := w.Eval(js); err != nil && !errors.Is(err, ErrWindowClosed) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// SetMenu stores declarative menu items for API parity with darwin.
func (a *App) SetMenu(items []core.MenuItem) error {
	a.mu.Lock()
	a.menuItems = append([]core.MenuItem(nil), items...)
	a.mu.Unlock()
	// Existing windows get the new bar now; windows created later get it at creation.
	for _, w := range a.Windows() {
		if err := a.dispatchMainSync(func() { a.applyCoreMenuOnMain(w) }); err != nil {
			return err
		}
	}
	return nil
}

// CreateWindow creates and initializes a native Win32 window hosting a WebView2 instance.
// Safe to call from any goroutine before or after Run().
func (a *App) CreateWindow(opts core.WindowOptions) (core.Window, error) {
	a.mu.RLock()
	cfg := a.cfg
	hasCfg := a.hasCfg
	a.mu.RUnlock()

	opts.Label = strings.TrimSpace(opts.Label)
	if opts.Label == "" {
		opts.Label = core.DefaultWindowLabel
	}
	if a.WindowExists(opts.Label) {
		return nil, fmt.Errorf("window %q already exists", opts.Label)
	}
	if opts.Title == "" {
		if hasCfg && cfg.ProductName != "" {
			opts.Title = cfg.ProductName
		} else {
			opts.Title = "Gouri"
		}
	}
	if opts.Width <= 0 {
		opts.Width = core.DefaultWindowWidth
	}
	if opts.Height <= 0 {
		opts.Height = core.DefaultWindowHeight
	}

	var win *Window
	if err := a.onMain(func() (err error) {
		win, err = a.createAndRegisterOnMain(opts)
		return err
	}); err != nil {
		return nil, err
	}

	targetURL := a.resolveInitialURL(opts)
	if targetURL != "" {
		if err := win.LoadURL(targetURL); err != nil {
			_ = win.Close()
			return nil, err
		}
	}

	return win, nil
}

func (a *App) resolveInitialURL(opts core.WindowOptions) string {
	a.mu.RLock()
	cfg := a.cfg
	hasCfg := a.hasCfg
	smokeTest := a.smokeTest
	devMode := a.devMode
	_, hasGouri := a.schemeHandlers["gouri"]
	a.mu.RUnlock()

	return ResolveInitialURL(
		opts,
		cfg,
		hasCfg,
		smokeTest,
		devMode,
		hasGouri,
		os.Getenv("GOURI_DEV_URL"),
		os.Getenv("GOURI_DEV"),
	)
}

func (a *App) traceLifecycle() bool {
	if a == nil {
		return false
	}
	if a.smokeTest {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("GOURI_DEBUG"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func (a *App) ensureWebView2EnvironmentOnMain(cb func(env *ICoreWebView2Environment, err error)) {
	a.envMu.Lock()
	if a.env != nil {
		env := a.env
		a.envMu.Unlock()
		cb(env, nil)
		return
	}
	if a.envErr != nil {
		err := a.envErr
		a.envMu.Unlock()
		cb(nil, err)
		return
	}
	a.envWaiters = append(a.envWaiters, cb)
	if a.envCreating {
		a.envMu.Unlock()
		return
	}
	a.envCreating = true
	a.envMu.Unlock()

	loader, err := syswv2.LoadWebView2Loader()
	if err != nil {
		a.finishWebView2Environment(nil, err)
		return
	}

	userDataDir, err := a.resolveUserDataFolder()
	if err != nil {
		a.finishWebView2Environment(nil, err)
		return
	}

	a.mu.RLock()
	browserDir := a.browserExecutableFolder
	schemes := make([]string, 0, len(a.schemeHandlers))
	for s := range a.schemeHandlers {
		schemes = append(schemes, s)
	}
	a.mu.RUnlock()

	envOpts := syswv2.NewEnvOptionsCOM(schemes, DefaultWebView2BrowserArguments, loader.TargetCompatibleVersion())
	envOptsEntry := syswv2.LookupEnvOptionsPrimary(envOpts)
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(envOpts))

	handler := syswv2.NewEnvCompletedHandler(func(hr uintptr, env *ICoreWebView2Environment) {
		if !SucceededHRESULT(hr) || env == nil {
			a.finishWebView2Environment(nil, fmt.Errorf("windows: WebView2 environment creation failed: HRESULT 0x%08x", uint32(hr)))
			return
		}
		if a.traceLifecycle() {
			var schemeQueries, schemeNameCalls, hasAuthorityCalls int32
			if envOptsEntry != nil {
				schemeQueries = envOptsEntry.CustomSchemeQueries.Load()
				for _, regPtr := range envOptsEntry.SchemeRegistrations {
					if reg := syswv2.LookupCustomScheme(regPtr); reg != nil {
						schemeNameCalls += reg.SchemeNameCalls.Load()
						hasAuthorityCalls += reg.HasAuthorityCalls.Load()
					}
				}
			}
			a.logger.Info("webview2_env_ready",
				"loader", loader.DLLPath,
				"isInternal", loader.IsInternal,
				"targetVersion", loader.TargetCompatibleVersion(),
				"customSchemeQueries", schemeQueries,
				"schemeNameCalls", schemeNameCalls,
				"hasAuthorityCalls", hasAuthorityCalls,
			)
		}
		env.AddRef()
		a.finishWebView2Environment(env, nil)
	})
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(handler))

	if err := loader.CreateEnvironmentWithOptions(browserDir, userDataDir, envOpts, handler); err != nil {
		a.finishWebView2Environment(nil, err)
	}
}

func (a *App) finishWebView2Environment(env *ICoreWebView2Environment, err error) {
	a.envMu.Lock()
	a.envCreating = false
	if err != nil {
		a.envErr = err
	} else {
		a.env = env
	}
	waiters := a.envWaiters
	a.envWaiters = nil
	a.envMu.Unlock()

	if err != nil {
		a.logger.Error("webview2_environment_failed", "error", err.Error())
		if a.smokeTest {
			a.setRunErr(err)
			a.Quit()
		}
	}

	for _, w := range waiters {
		w(env, err)
	}
}

func (a *App) resolveUserDataFolder() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.userDataFolder != "" {
		if err := os.MkdirAll(a.userDataFolder, 0o755); err != nil {
			return "", fmt.Errorf("create WebView2 userDataFolder %q: %w", a.userDataFolder, err)
		}
		return a.userDataFolder, nil
	}

	if a.smokeTest {
		if a.tempUserDataFolder == "" {
			dir, err := os.MkdirTemp("", "gouri-wv2-smoke-*")
			if err != nil {
				return "", fmt.Errorf("create temp WebView2 userDataFolder: %w", err)
			}
			a.tempUserDataFolder = dir
		}
		return a.tempUserDataFolder, nil
	}

	baseDir, err := os.UserCacheDir()
	if err != nil || strings.TrimSpace(baseDir) == "" {
		baseDir = os.TempDir()
	}
	appID := strings.TrimSpace(a.cfg.Identifier)
	if appID == "" {
		appID = strings.TrimSpace(a.cfg.ProductName)
	}
	if appID == "" {
		appID = "gouri-app"
	}
	safeID := sanitizeFolderToken(appID)
	dir := filepath.Join(baseDir, "Gouri", safeID, "WebView2")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create WebView2 userDataFolder %q: %w", dir, err)
	}
	a.userDataFolder = dir
	return dir, nil
}

func sanitizeFolderToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	res := strings.Trim(b.String(), "._")
	if res == "" {
		return "gouri-app"
	}
	return res
}

func (a *App) lookupHandler(cmd string) core.InvokeHandler {
	a.mu.RLock()
	h := a.handlers[cmd]
	a.mu.RUnlock()
	return h
}

func (a *App) getRouter() func(ctx context.Context, raw []byte) (string, error) {
	a.mu.RLock()
	r := a.router
	a.mu.RUnlock()
	return r
}

func (a *App) getDirectIPC() ipc.DirectIPCHandler {
	a.mu.RLock()
	h := a.directIPC
	a.mu.RUnlock()
	return h
}

func (a *App) lookupSchemeHandler(scheme string) SchemeHandler {
	a.mu.RLock()
	h := a.schemeHandlers[strings.ToLower(strings.TrimSpace(scheme))]
	a.mu.RUnlock()
	return h
}

func (a *App) removeWindow(target *Window) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := a.windows[:0]
	for _, w := range a.windows {
		if w != target {
			out = append(out, w)
		}
	}
	a.windows = out
	return len(a.windows)
}

// --- Lifecycle Hook Accessors & Dispatch Helpers ---

func (a *App) getOnWindowCloseRequested() func(label string) bool {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onWindowCloseRequested
	a.mu.RUnlock()
	return fn
}

func (a *App) getOnExitRequested() func() bool {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onExitRequested
	a.mu.RUnlock()
	return fn
}

func (a *App) getOnReopen() func(hasVisibleWindows bool) bool {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onReopen
	a.mu.RUnlock()
	return fn
}

func (a *App) getOnOpenURLs() func(urls []string) {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onOpenURLs
	a.mu.RUnlock()
	return fn
}

// SetOnWindowCloseRequested registers or replaces the window close interception callback.
func (a *App) SetOnWindowCloseRequested(fn func(label string) bool) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onWindowCloseRequested = fn
	a.mu.Unlock()
}

// SetOnExitRequested registers or replaces the application quit interception callback.
func (a *App) SetOnExitRequested(fn func() bool) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onExitRequested = fn
	a.mu.Unlock()
}

// SetOnReopen registers or replaces the app reactivation/reopen callback.
func (a *App) SetOnReopen(fn func(hasVisibleWindows bool) bool) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onReopen = fn
	a.mu.Unlock()
}

// SetOnOpenURLs registers or replaces the deep-link URL open callback.
func (a *App) SetOnOpenURLs(fn func(urls []string)) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onOpenURLs = fn
	a.mu.Unlock()
}

// SetOnWindowFocusChanged registers or replaces the focus-change callback at runtime.
func (a *App) SetOnWindowFocusChanged(fn func(label string, focused bool)) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onWindowFocusChanged = fn
	a.mu.Unlock()
}

func (a *App) getOnWindowFocusChanged() func(label string, focused bool) {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onWindowFocusChanged
	a.mu.RUnlock()
	return fn
}

// SetOnWindowResized registers or replaces the resize callback at runtime.
func (a *App) SetOnWindowResized(fn func(label string, width, height int)) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onWindowResized = fn
	a.mu.Unlock()
}

func (a *App) getOnWindowResized() func(label string, width, height int) {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onWindowResized
	a.mu.RUnlock()
	return fn
}

// SetOnWindowDestroyed registers or replaces the window-destroyed callback at runtime.
func (a *App) SetOnWindowDestroyed(fn func(label string)) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onWindowDestroyed = fn
	a.mu.Unlock()
}

func (a *App) getOnWindowDestroyed() func(label string) {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onWindowDestroyed
	a.mu.RUnlock()
	return fn
}

// SetOnWindowLiveResize registers or replaces the live-resize start/end callback at runtime.
func (a *App) SetOnWindowLiveResize(fn func(label string, resizing bool)) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onWindowLiveResize = fn
	a.mu.Unlock()
}

func (a *App) getOnWindowLiveResize() func(label string, resizing bool) {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onWindowLiveResize
	a.mu.RUnlock()
	return fn
}

// SetOnWindowDPIChanged registers or replaces the DPI-change callback at runtime.
func (a *App) SetOnWindowDPIChanged(fn func(label string, scaleFactor float64)) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onWindowDPIChanged = fn
	a.mu.Unlock()
}

func (a *App) getOnWindowDPIChanged() func(label string, scaleFactor float64) {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onWindowDPIChanged
	a.mu.RUnlock()
	return fn
}

// SetWindowLifecycleHooks installs a batch of cross-platform lifecycle callbacks.
func (a *App) SetWindowLifecycleHooks(hooks core.WindowLifecycleHooks) {
	if a == nil {
		return
	}
	a.mu.Lock()
	if hooks.OnResized != nil {
		a.onWindowResized = hooks.OnResized
	}
	if hooks.OnFocused != nil {
		a.onWindowFocusChanged = hooks.OnFocused
	}
	if hooks.OnCloseRequested != nil {
		a.onWindowCloseRequested = hooks.OnCloseRequested
	}
	if hooks.OnDestroyed != nil {
		a.onWindowDestroyed = hooks.OnDestroyed
	}
	if hooks.OnLiveResize != nil {
		a.onWindowLiveResize = hooks.OnLiveResize
	}
	if hooks.OnDPIChanged != nil {
		a.onWindowDPIChanged = hooks.OnDPIChanged
	}
	if hooks.OnExitRequested != nil {
		a.onExitRequested = hooks.OnExitRequested
	}
	if hooks.OnReopen != nil {
		a.onReopen = hooks.OnReopen
	}
	a.mu.Unlock()
}

// SetOnWebContentProcessTerminate registers or replaces the WebView2 ProcessFailed recovery hook.
func (a *App) SetOnWebContentProcessTerminate(fn func(label string)) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onWebContentProcessTerminate = fn
	a.mu.Unlock()
}

func (a *App) getOnWebContentProcessTerminate() func(label string) {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onWebContentProcessTerminate
	a.mu.RUnlock()
	return fn
}

// SetIPCPolicy configures or replaces the per-window and per-origin IPC policy.
func (a *App) SetIPCPolicy(policy *ipc.IPCPolicy) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.ipcPolicy = policy.Clone()
	a.mu.Unlock()
}

func (a *App) getUserAgent() string {
	if a == nil {
		return ""
	}
	a.mu.RLock()
	ua := a.userAgent
	a.mu.RUnlock()
	return ua
}

func (a *App) getOnNavigation() core.NavigationHandler {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onNavigation
	a.mu.RUnlock()
	return fn
}

func (a *App) getOnPageLoad() core.PageLoadHandler {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onPageLoad
	a.mu.RUnlock()
	return fn
}

func (a *App) getOnDownload() core.DownloadHandler {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	fn := a.onDownload
	a.mu.RUnlock()
	return fn
}

func (a *App) getIPCPolicy() *ipc.IPCPolicy {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	pol := a.ipcPolicy
	a.mu.RUnlock()
	return pol
}

// RequestExit invokes the OnExitRequested hook (if configured) and calls Quit() when allowed.
// Returns true if exit proceeded, or false if the hook cancelled/deferred exit.
func (a *App) RequestExit() bool {
	if cb := a.getOnExitRequested(); cb != nil {
		allow := callBoolCallbackSafe(a.Logger(), "on_exit_requested_panic", true, cb)
		if !allow {
			return false
		}
	}
	a.Quit()
	return true
}

// HandleReopen invokes the OnReopen hook, or brings the primary window to the user
// when no window is visible.
func (a *App) HandleReopen(hasVisibleWindows bool) bool {
	if cb := a.getOnReopen(); cb != nil {
		return callBoolCallbackSafe(a.Logger(), "on_reopen_panic", true, func() bool {
			return cb(hasVisibleWindows)
		})
	}
	if !hasVisibleWindows {
		wins := a.Windows()
		if len(wins) > 0 {
			// Show alone does not activate, and Focus alone skips hidden and
			// minimized windows.
			_ = wins[0].Show()
			_ = wins[0].Unminimize()
			_ = wins[0].Focus()
		}
	}
	return true
}

// DispatchOpenURLs delivers incoming deep-link URLs to OnOpenURLs and emits "gouri://open-urls".
func (a *App) DispatchOpenURLs(urls []string) {
	if len(urls) == 0 {
		return
	}
	copied := append([]string(nil), urls...)
	if cb := a.getOnOpenURLs(); cb != nil {
		func() {
			defer func() {
				if r := recover(); r != nil {
					a.Logger().Error("on_open_urls_panic", "panic", fmt.Sprintf("%v", r))
				}
			}()
			cb(append([]string(nil), copied...))
		}()
	}
	_ = a.Emit("gouri://open-urls", copied)
}

// --- Multi-Window & plugin.FullWindowController / WindowGeometryController Methods ---

// NewWindow is a cross-platform alias for CreateWindow.
func (a *App) NewWindow(opts core.WindowOptions) (core.Window, error) {
	return a.CreateWindow(opts)
}

// GetWindow is a cross-platform alias for WindowByLabel.
func (a *App) GetWindow(label string) (*Window, bool) {
	return a.WindowByLabel(label)
}

// WindowByLabel returns the active window matching label, if present.
func (a *App) WindowByLabel(label string) (*Window, bool) {
	if a == nil {
		return nil, false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, w := range a.windows {
		if w != nil && w.id == label {
			return w, true
		}
	}
	return nil, false
}

// Windows returns a snapshot of all currently open windows.
func (a *App) Windows() []*Window {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]*Window, 0, len(a.windows))
	for _, w := range a.windows {
		if w != nil {
			out = append(out, w)
		}
	}
	return out
}

// WindowExists reports whether an active window with label exists.
func (a *App) WindowExists(label string) bool {
	_, ok := a.WindowByLabel(label)
	return ok
}

// ListWindows returns the labels of all currently open windows.
func (a *App) ListWindows() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	labels := make([]string, 0, len(a.windows))
	for _, w := range a.windows {
		if w != nil {
			labels = append(labels, w.id)
		}
	}
	return labels
}

// SetWindowTitle updates the title of the window matching label.
func (a *App) SetWindowTitle(label, title string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	w.SetTitle(title)
	return nil
}

// SetWindowSize sets the inner (client) size of the window matching label, in
// physical pixels.
func (a *App) SetWindowSize(label string, width, height int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	w.SetSize(width, height)
	return nil
}

// SetWindowPosition moves the outer origin of the window matching label to (x, y)
// in physical screen pixels, top-left origin.
func (a *App) SetWindowPosition(label string, x, y int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetPosition(x, y)
}

// ShowWindow makes the window matching label visible, see Window.Show.
func (a *App) ShowWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Show()
}

// HideWindow hides the window matching label.
func (a *App) HideWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Hide()
}

// FocusWindow brings the window matching label to the front, see Window.Focus.
func (a *App) FocusWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Focus()
}

// IsWindowVisible reports whether the window matching label is currently visible.
func (a *App) IsWindowVisible(label string) (bool, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return false, fmt.Errorf("window %q not found", label)
	}
	return w.IsVisible(), nil
}

// CloseWindow asks the window matching label to close, exactly as its title-bar
// close button does (Tauri Window::close): WM_CLOSE runs the close-requested flow,
// which emits tauri://close-requested and keeps the window when a JS
// onCloseRequested listener or OnWindowCloseRequested intercepts it. darwin and
// linux behave the same. DestroyWindow closes without the event. The request is
// posted, so it is handled by the message loop and never nested in a caller's
// callback; before Run starts the window is closed directly.
func (a *App) CloseWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	if !a.running.Load() {
		return w.Close()
	}
	hwnd := w.HWND()
	if hwnd == 0 {
		return ErrWindowClosed
	}
	if r, _, err := syswin32.ProcPostMessageW.Call(hwnd, WM_CLOSE, 0, 0); r == 0 {
		return fmt.Errorf("windows: PostMessage(WM_CLOSE) to %q: %v", label, err)
	}
	return nil
}

// DestroyWindow force-closes the window matching label, bypassing close-requested handlers.
func (a *App) DestroyWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Close()
}

// SetCloseRequestedListener tracks whether label has active JS onCloseRequested interceptors.
func (a *App) SetCloseRequestedListener(label string, active bool) error {
	w, err := a.resolveTargetWindow(nil, label)
	if err != nil {
		return err
	}
	w.jsCloseListener.Store(active)
	return nil
}

// StartDragging initiates native Win32 caption dragging on the window matching label.
func (a *App) StartDragging(label string) error {
	w, err := a.resolveTargetWindow(nil, label)
	if err != nil {
		return err
	}
	return w.StartDragging()
}

// ToggleMaximize toggles Win32 maximized/restored state on the window matching label.
func (a *App) ToggleMaximize(label string) error {
	w, err := a.resolveTargetWindow(nil, label)
	if err != nil {
		return err
	}
	return w.ToggleMaximize()
}

// MinimizeWindow minimizes the window matching label.
func (a *App) MinimizeWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Minimize()
}

// UnminimizeWindow restores a minimized window matching label.
func (a *App) UnminimizeWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Unminimize()
}

// MaximizeWindow maximizes the window matching label.
func (a *App) MaximizeWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Maximize()
}

// UnmaximizeWindow restores a maximized window matching label.
func (a *App) UnmaximizeWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Unmaximize()
}

// IsWindowMaximized reports whether the window matching label is currently maximized.
func (a *App) IsWindowMaximized(label string) (bool, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return false, fmt.Errorf("window %q not found", label)
	}
	return w.IsMaximized(), nil
}

// IsWindowMinimized reports whether the window matching label is currently minimized.
func (a *App) IsWindowMinimized(label string) (bool, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return false, fmt.Errorf("window %q not found", label)
	}
	return w.IsMinimized(), nil
}

// IsWindowFullscreen reports whether the window matching label is currently fullscreen.
func (a *App) IsWindowFullscreen(label string) (bool, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return false, fmt.Errorf("window %q not found", label)
	}
	return w.IsFullscreen(), nil
}

// SetWindowFullscreen enters or exits borderless fullscreen mode for the window matching label.
func (a *App) SetWindowFullscreen(label string, fullscreen bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetFullscreen(fullscreen)
}

// IsWindowFocused reports whether the window matching label currently has focus.
func (a *App) IsWindowFocused(label string) (bool, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return false, fmt.Errorf("window %q not found", label)
	}
	return w.IsFocused(), nil
}

// WindowInnerSize returns the inner (client) size of the window matching label, in
// physical pixels.
func (a *App) WindowInnerSize(label string) (int, int, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("window %q not found", label)
	}
	width, height := w.InnerSize()
	return width, height, nil
}

// WindowOuterSize returns the outer (frame) size of the window matching label, in
// physical pixels.
func (a *App) WindowOuterSize(label string) (int, int, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("window %q not found", label)
	}
	width, height := w.OuterSize()
	return width, height, nil
}

// WindowInnerPosition returns the client area origin of the window matching label,
// in physical screen pixels with a top-left origin.
func (a *App) WindowInnerPosition(label string) (int, int, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("window %q not found", label)
	}
	x, y := w.InnerPosition()
	return x, y, nil
}

// WindowOuterPosition returns the outer origin of the window matching label, in
// physical screen pixels with a top-left origin.
func (a *App) WindowOuterPosition(label string) (int, int, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("window %q not found", label)
	}
	x, y := w.OuterPosition()
	return x, y, nil
}

// WindowScaleFactor returns the display scale factor of the window matching label.
func (a *App) WindowScaleFactor(label string) (float64, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, fmt.Errorf("window %q not found", label)
	}
	return w.ScaleFactor(), nil
}

// CenterWindow centers the window matching label on its monitor work area.
func (a *App) CenterWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Center()
}

// SetWindowResizable enables or disables user resizing of the window matching label.
func (a *App) SetWindowResizable(label string, resizable bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetResizable(resizable)
}

// SetWindowMinSize sets the minimum inner (client) size of the window matching
// label, in physical pixels.
func (a *App) SetWindowMinSize(label string, width, height int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetMinSize(width, height)
}

// SetWindowTheme sets the Win32 DWM dark/light title bar theme ("dark", "light", or "").
func (a *App) SetWindowTheme(label, theme string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetTheme(theme)
}

// SetWindowAlwaysOnTop sets whether the window matching label stays above normal windows.
func (a *App) SetWindowAlwaysOnTop(label string, alwaysOnTop bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetAlwaysOnTop(alwaysOnTop)
}

// SetWindowDecorations enables or disables native title bar and frame chrome on the window matching label.
func (a *App) SetWindowDecorations(label string, decorations bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetDecorations(decorations)
}

// SetWindowBackgroundColor sets the native backdrop color on the window matching label
// using normalized sRGB RGBA channels in [0, 1].
func (a *App) SetWindowBackgroundColor(label string, r, g, b, aVal float64) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetBackgroundColor(r, g, b, aVal)
}

// SetAppIcon sets the default runtime window icon (encoded PNG or ICO bytes) for
// future windows and applies it to all currently open windows via WM_SETICON.
// Passing an empty slice clears the runtime override so windows revert to the
// executable's embedded class icon (resource 32512).
func (a *App) SetAppIcon(data []byte) error {
	if a == nil {
		return errors.New("windows: app is nil")
	}
	var rgba []byte
	var width, height int
	if len(data) > 0 {
		var err error
		rgba, width, height, err = DecodeIconRGBA(data)
		if err != nil {
			return err
		}
	}
	copied := append([]byte(nil), data...)
	a.mu.Lock()
	a.defaultIcon = copied
	wins := append([]*Window(nil), a.windows...)
	a.mu.Unlock()

	var firstErr error
	for _, w := range wins {
		if w == nil {
			continue
		}
		var err error
		if len(copied) == 0 {
			err = w.SetIcon(nil, 0, 0)
		} else {
			err = w.SetIcon(rgba, width, height)
		}
		if err != nil && !errors.Is(err, ErrWindowClosed) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// SetWindowIcon sets the runtime icon of the window matching label from tightly-packed
// 32-bit RGBA pixel data via WM_SETICON (ICON_BIG and ICON_SMALL). Passing nil, 0, 0
// clears the runtime override so Win32 falls back to the registered window class icon.
func (a *App) SetWindowIcon(label string, rgba []byte, width, height int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetIcon(rgba, width, height)
}

// SetWindowIconBytes decodes encoded PNG or ICO bytes and sets the runtime icon of
// the window matching label via WM_SETICON. Passing an empty slice clears the override.
func (a *App) SetWindowIconBytes(label string, data []byte) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetIconBytes(data)
}

// WindowHWND returns the top-level Win32 HWND for the window matching label (0 if not found or closed).
func (a *App) WindowHWND(label string) uintptr {
	if a == nil {
		return 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.HWND()
}

// WindowWebViewHWND returns the WebView2 host child HWND (or top-level HWND before
// WebView2 creates its child surface) for the window matching label.
func (a *App) WindowWebViewHWND(label string) uintptr {
	if a == nil {
		return 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.WebViewHWND()
}

// WindowIsVisible reports whether the window matching label is currently visible,
// returning false safely for nil apps, unknown labels, or closed windows.
func (a *App) WindowIsVisible(label string) bool {
	if a == nil {
		return false
	}
	visible, err := a.IsWindowVisible(label)
	if err != nil {
		return false
	}
	return visible
}

// WindowDPIScale returns the DPI scale factor of the window matching label (0 if not found).
func (a *App) WindowDPIScale(label string) float64 {
	if a == nil {
		return 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.ScaleFactor()
}

// WindowNativeHandle implements core.NativeWindowController, returning the top-level HWND for label.
func (a *App) WindowNativeHandle(label string) uintptr {
	return a.WindowHWND(label)
}

// WindowWebViewHandle implements core.NativeWindowController, returning the WebView2 child HWND for label.
func (a *App) WindowWebViewHandle(label string) uintptr {
	return a.WindowWebViewHWND(label)
}

// WindowToplevelHandle implements core.NativeWindowController, returning the top-level HWND for label.
func (a *App) WindowToplevelHandle(label string) uintptr {
	return a.WindowHWND(label)
}

// WindowBackingScale implements core.NativeWindowController, returning the DPI scale factor for label.
func (a *App) WindowBackingScale(label string) float64 {
	return a.WindowDPIScale(label)
}

// AttachNativeChildView reparents a caller-owned child HWND into the window matching label
// and orders it above or below sibling child windows.
func (a *App) AttachNativeChildView(label string, childHWND uintptr, zOrder core.NativeZOrder) error {
	if a == nil {
		return errors.New("windows: app is nil")
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return fmt.Errorf("window %q not found", label)
	}
	return w.AttachChildView(childHWND, zOrder)
}

// DetachNativeChildView unparents a previously attached child HWND from the window matching label.
func (a *App) DetachNativeChildView(label string, childHWND uintptr) error {
	if a == nil {
		return errors.New("windows: app is nil")
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return fmt.Errorf("window %q not found", label)
	}
	return w.DetachChildView(childHWND)
}

// WindowCompositionDevice returns the IDCompositionDevice* (as uintptr) for label when
// DirectComposition hosting is active, or 0 otherwise.
func (a *App) WindowCompositionDevice(label string) uintptr {
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.CompositionDevice()
}

// WindowCompositionRootVisual returns the root IDCompositionVisual* (as uintptr) for label, or 0.
func (a *App) WindowCompositionRootVisual(label string) uintptr {
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.CompositionRootVisual()
}

// WindowCompositionWebViewVisual returns the WebView2 IDCompositionVisual* (as uintptr) for label, or 0.
func (a *App) WindowCompositionWebViewVisual(label string) uintptr {
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.CompositionWebViewVisual()
}

// AttachCompositionVisual inserts a caller-owned IDCompositionVisual* below or above
// the WebView2 visual in the window's DirectComposition visual tree.
func (a *App) AttachCompositionVisual(label string, visual uintptr, zOrder core.NativeZOrder) error {
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return fmt.Errorf("window %q not found", label)
	}
	return w.AttachCompositionVisual(visual, zOrder)
}

// CommitComposition commits pending DirectComposition visual tree changes for label.
func (a *App) CommitComposition(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return fmt.Errorf("window %q not found", label)
	}
	return w.CommitComposition()
}

// ReloadWindow reloads the active document in the window matching label.
func (a *App) ReloadWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Reload()
}

// PrimaryHWND returns the native HWND of the primary/first open window (0 if none).
func (a *App) PrimaryHWND() uintptr {
	if a == nil {
		return 0
	}
	if w, ok := a.WindowByLabel(core.DefaultWindowLabel); ok {
		return w.HWND()
	}
	a.mu.RLock()
	var first *Window
	if len(a.windows) > 0 {
		first = a.windows[0]
	}
	a.mu.RUnlock()
	if first != nil {
		return first.HWND()
	}
	return 0
}

func (a *App) resolveTargetWindow(sender *Window, label string) (*Window, error) {
	trimmed := strings.TrimSpace(label)
	if trimmed != "" {
		w, ok := a.WindowByLabel(trimmed)
		if !ok {
			return nil, fmt.Errorf("window %q not found", trimmed)
		}
		return w, nil
	}
	if sender != nil {
		return sender, nil
	}
	if w, ok := a.WindowByLabel(core.DefaultWindowLabel); ok {
		return w, nil
	}
	a.mu.RLock()
	var first *Window
	if len(a.windows) > 0 {
		first = a.windows[0]
	}
	a.mu.RUnlock()
	if first != nil {
		return first, nil
	}
	return nil, fmt.Errorf("window %q not found", core.DefaultWindowLabel)
}

func (a *App) handleBuiltinWindowCommand(sender *Window, req core.InvokeRequest) (core.InvokeResponse, bool) {
	var isDrag, isToggleMax bool
	switch req.Cmd {
	case "plugin:window|start_dragging", "__gouri_internal_start_dragging":
		isDrag = true
	case "plugin:window|toggle_maximize", "plugin:window|internal_toggle_maximize", "__gouri_internal_toggle_maximize":
		isToggleMax = true
	default:
		return core.InvokeResponse{}, false
	}

	var args struct {
		Label string `json:"label"`
	}
	if len(req.Args) > 0 && string(req.Args) != "null" {
		_ = json.Unmarshal(req.Args, &args)
	}

	target, err := a.resolveTargetWindow(sender, args.Label)
	if err != nil {
		return core.NewInvokeErrorResponse(req.ID, err), true
	}

	if isDrag {
		err = target.StartDragging()
	} else if isToggleMax {
		err = target.ToggleMaximize()
	}
	if err != nil {
		return core.NewInvokeErrorResponse(req.ID, err), true
	}
	return core.NewInvokeResponse(req.ID, nil), true
}


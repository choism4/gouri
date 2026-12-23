//go:build darwin

package darwin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsApplicationActivationPolicyRegular   = uintptr(0)
	nsApplicationActivationPolicyAccessory = uintptr(1)
	nsEventTypeApplicationDefined          = uintptr(15)
	nsTerminateCancel                      = uintptr(0)
	nsTerminateNow                         = uintptr(1)
)

func init() {
	// Pin the main goroutine to macOS OS thread 0 before any caller code runs so
	// AppKit/WebKit initialization and DispatchMainSync never deadlock off the main thread.
	runtime.LockOSThread()
}

var (
	_ core.App                       = (*App)(nil)
	_ core.NativeWindowController    = (*App)(nil)
	_ core.NativeChildHost           = (*App)(nil)
	_ core.MainThreadDispatcher      = (*App)(nil)
	_ core.WindowLifecycleHookSetter = (*App)(nil)
	_ core.MonitorProvider           = (*App)(nil)
)

var (
	appDelegateOnce sync.Once
	appDelegateCls  pureobjc.Class
	appDelegateErr  error

	appDelegateMu       sync.RWMutex
	appDelegateRegistry = make(map[pureobjc.ID]*App)
)

// App implements core.App using macOS Cocoa (NSApplication/NSWindow) and WebKit (WKWebView).
type App struct {
	mu                 sync.RWMutex
	cfg                core.Config
	hasCfg             bool
	logger             *slog.Logger
	initScripts        []string
	router             func(ctx context.Context, raw []byte) (evalJS string, err error)
	directIPC          ipc.DirectIPCHandler
	handlers           map[string]core.InvokeHandler
	schemeHandlers     map[string]SchemeHandler
	objcSchemeHandlers map[string]pureobjc.ID
	ownedSchemeIDs     []pureobjc.ID
	windows            []*Window
	events ipc.EventListeners

	smokeTest           bool
	smokeTimeout        time.Duration
	devMode             bool
	activationPolicy    ActivationPolicy
	hasActivationPolicy bool
	appIcon             []byte

	onWindowCloseRequested func(label string) bool
	onExitRequested        func() bool
	onReopen               func(hasVisibleWindows bool) bool
	onOpenURLs             func(urls []string)
	userAgent              string
	onNavigation                 core.NavigationHandler
	onPageLoad                   core.PageLoadHandler
	onDownload                   core.DownloadHandler
	onWindowFocusChanged         func(label string, focused bool)
	onWindowResized              func(label string, width, height int)
	onWindowDestroyed            func(label string)
	onWindowLiveResize           func(label string, resizing bool)
	onWindowDPIChanged           func(label string, scaleFactor float64)
	onWebContentProcessTerminate func(label string)
	highRefreshRate              bool
	ipcPolicy                    *ipc.IPCPolicy
	ipcResponses                 *ipc.ResponseStore
	directInflight               *ipc.DirectInflightTracker

	running  atomic.Bool
	quitOnce sync.Once
	quitCh   chan struct{}

	runErrMu sync.Mutex
	runErr   error

	nsApp       pureobjc.ID
	appDelegate pureobjc.ID

	menuItems   []core.MenuItem
	menuHandler func(id string)
	menuTarget  pureobjc.ID

	menuMu          sync.RWMutex
	menuItemIDs     map[pureobjc.ID]string
	menuItemEnabled map[pureobjc.ID]bool
}

// NewApp creates a new macOS Gouri runtime App and loads required Cocoa/WebKit frameworks.
func NewApp(opts ...Option) (*App, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return nil, fmt.Errorf("darwin: load frameworks: %w", err)
	}

	a := &App{
		logger:             slog.New(slog.NewJSONHandler(os.Stderr, nil)),
		handlers:           make(map[string]core.InvokeHandler),
		schemeHandlers:     make(map[string]SchemeHandler),
		objcSchemeHandlers: make(map[string]pureobjc.ID),
		ipcResponses:       ipc.NewResponseStore(),
		directInflight:     ipc.NewDirectInflightTracker(ipc.DefaultDirectInflightGrace),
		quitCh:             make(chan struct{}),
	}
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
	defer a.mu.Unlock()
	a.cfg = cfg
	a.hasCfg = true
	csp := strings.TrimSpace(cfg.App.Security.CSP)

	if cfg.Assets != nil {
		_, hasGo := a.schemeHandlers["gouri"]
		_, hasObjC := a.objcSchemeHandlers["gouri"]
		if !hasGo && !hasObjC {
			a.schemeHandlers["gouri"] = &assetProviderSchemeHandler{
				provider: &fsAssetProvider{fsys: cfg.Assets},
				csp:      csp,
			}
		}
	}
	if csp != "" {
		for _, h := range a.schemeHandlers {
			if ap, ok := h.(*assetProviderSchemeHandler); ok && ap.csp == "" {
				ap.csp = csp
			}
		}
	}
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
	return strings.TrimSpace(a.cfg.Identifier)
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
	return bindStructMethods(receiver, a.Bind)
}

// RegisterSchemeHandler registers a Go SchemeHandler for a custom URL scheme (e.g., "gouri").
// Must be called before CreateWindow / Run so handlers are attached to WKWebViewConfiguration.
func (a *App) RegisterSchemeHandler(scheme string, handler SchemeHandler) {
	if scheme == "" || handler == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if ap, ok := handler.(*assetProviderSchemeHandler); ok && ap.csp == "" && a.hasCfg {
		ap.csp = strings.TrimSpace(a.cfg.App.Security.CSP)
	}
	a.schemeHandlers[scheme] = handler
}

// RegisterObjCSchemeHandler registers a pre-built Objective-C WKURLSchemeHandler ID
// for the given URL scheme. Must be called before CreateWindow / Run.
func (a *App) RegisterObjCSchemeHandler(scheme string, handlerID pureobjc.ID) {
	if scheme == "" || handlerID == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.objcSchemeHandlers[scheme] = handlerID
}

func buildEmitJS(event string, payload any) (string, error) {
	eventNameJSON, err := json.Marshal("gouri://" + event)
	if err != nil {
		return "", fmt.Errorf("emit: marshal event name: %w", err)
	}
	var detailBytes []byte
	if payload == nil {
		detailBytes = []byte("null")
	} else {
		detailBytes, err = json.Marshal(ipc.NormalizeNilSlices(payload))
		if err != nil {
			return "", fmt.Errorf("emit: marshal payload: %w", err)
		}
	}
	return fmt.Sprintf("window.dispatchEvent(new CustomEvent(%s, { detail: %s }));",
		string(eventNameJSON), sanitizeJSONForEval(detailBytes)), nil
}

// Emit broadcasts an event to all windows; see EmitTo.
func (a *App) Emit(event string, payload any) error {
	return a.EmitTo("", event, payload)
}

// EmitTo sends an event to the window label, or to all windows if label is empty
// or "*". Pages get it in two ways: listeners registered with
// plugin:event|listen are chosen as Tauri's emit_to does, by the target they
// registered with, in whichever window they are; and the page of the addressed
// window gets a DOM CustomEvent named "gouri://<event>".
func (a *App) EmitTo(label string, event string, payload any) error {
	target := strings.TrimSpace(label)
	if target == "" || target == "*" {
		return a.EmitToTarget(ipc.EventTarget{Kind: ipc.EventTargetAny}, event, payload)
	}
	w, ok := a.WindowByLabel(target)
	if !ok {
		return fmt.Errorf("window %q not found", target)
	}
	return a.emit(event, payload, payload, []*Window{w}, ipc.EventFilterForTarget(ipc.EventTarget{Kind: ipc.EventTargetAnyLabel, Label: target}))
}

// EmitToTarget is EmitTo for any kind of target. As in Tauri it is no error if
// nothing has the label.
func (a *App) EmitToTarget(target ipc.EventTarget, event string, payload any) error {
	dom := a.windowList()
	if target.Kind != ipc.EventTargetAny && target.Kind != ipc.EventTargetApp {
		dom = nil
		if w, ok := a.WindowByLabel(target.Label); ok {
			dom = []*Window{w}
		}
	}
	return a.emit(event, payload, payload, dom, ipc.EventFilterForTarget(target))
}

// emit sends payload to the listeners filter selects and domPayload as a DOM
// event to the windows in dom.
func (a *App) emit(event string, payload, domPayload any, dom []*Window, filter ipc.EventFilter) error {
	var firstErr error
	if len(dom) > 0 {
		js, err := buildEmitJS(event, domPayload)
		if err != nil {
			return err
		}
		for _, w := range dom {
			if err := w.Eval(js); err != nil && !errors.Is(err, ErrWindowClosed) && firstErr == nil {
				firstErr = err
			}
		}
	}
	if err := a.emitToListeners(event, payload, filter); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

// emitToListeners reaches only pages that registered a listener with
// plugin:event|listen, so only pages that are allowed to listen.
func (a *App) emitToListeners(event string, payload any, filter ipc.EventFilter) error {
	wins := a.windowList()
	webviews := make([]ipc.CallerWebview, len(wins))
	for i, w := range wins {
		webviews[i] = w.callerWebview()
	}
	return ipc.EmitToListeners(&a.events, webviews, event, payload, filter)
}

// emitCreated announces a new window as attach_webview and WindowBuilder::build do.
func (a *App) emitCreated(label string) {
	payload := map[string]any{"label": label}
	_ = a.emitToListeners("tauri://webview-created", payload, nil)
	_ = a.emitToListeners("tauri://window-created", payload, nil)
}

func (a *App) windowList() []*Window {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]*Window(nil), a.windows...)
}

// CreateWindow creates and optionally shows a native NSWindow hosting a WKWebView.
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
	var createErr error
	objc.DispatchMainSync(func() {
		a.ensureNSAppOnMain()
		win, createErr = a.createWindowOnMain(opts)
	})
	if createErr != nil {
		return nil, createErr
	}

	a.mu.Lock()
	for _, existing := range a.windows {
		if existing != nil && existing.id == opts.Label {
			a.mu.Unlock()
			_ = win.Close()
			return nil, fmt.Errorf("window %q already exists", opts.Label)
		}
	}
	a.windows = append(a.windows, win)
	a.mu.Unlock()
	if win.isClosed() { // by a hook, before it was registered
		a.removeWindow(win)
		return nil, ErrWindowClosed
	}

	targetURL := a.resolveInitialURL(opts)
	if targetURL != "" {
		if err := win.LoadURL(targetURL); err != nil {
			_ = win.Close()
			return nil, err
		}
	}

	a.emitCreated(win.id)
	return win, nil
}

const (
	defaultGouriBaseURL  = "gouri://localhost/"
	defaultGouriEntryURL = "gouri://localhost/"
)

// resolveInitialURL determines the initial URL to load for a newly created window.
//
// Full URLs (http://, https://, gouri://, file://, about:) are returned directly.
// Relative paths (e.g., "index.html", "/hub", "?window=project-manager") resolve
// cleanly against the active dev base URL (when GOURI_DEV_URL or GOURI_DEV=1/devMode
// is active outside smoke-test mode) or gouri://localhost/.
func (a *App) resolveInitialURL(opts core.WindowOptions) string {
	baseURL, hasBase := a.resolveBaseURL()

	// Tauri's prepare_webview ignores "index.html" to simplify the URL.
	if explicit := strings.TrimSpace(opts.URL); explicit != "" && !(explicit == "index.html" && baseURL != "") {
		lower := strings.ToLower(explicit)
		if strings.Contains(explicit, "://") || strings.HasPrefix(lower, "about:") {
			return explicit
		}
		if baseURL == "" {
			baseURL = defaultGouriBaseURL
		}
		return resolveRelativeURL(baseURL, explicit)
	}

	if baseURL != "" {
		if strings.EqualFold(baseURL, defaultGouriBaseURL) {
			return defaultGouriEntryURL
		}
		return baseURL
	}
	if hasBase {
		return defaultGouriEntryURL
	}
	return ""
}

func (a *App) resolveBaseURL() (string, bool) {
	if envDevURL := strings.TrimSpace(os.Getenv("GOURI_DEV_URL")); envDevURL != "" {
		return envDevURL, true
	}

	a.mu.RLock()
	cfg := a.cfg
	hasCfg := a.hasCfg
	smokeTest := a.smokeTest
	devMode := a.devMode
	_, hasGo := a.schemeHandlers["gouri"]
	_, hasObjC := a.objcSchemeHandlers["gouri"]
	hasGouriScheme := hasGo || hasObjC
	a.mu.RUnlock()

	if !smokeTest && (devMode || isTruthy(os.Getenv("GOURI_DEV"))) && hasCfg {
		if devURL := strings.TrimSpace(cfg.Build.DevURL); devURL != "" {
			return devURL, true
		}
	}
	if hasGouriScheme || hasCfg {
		return defaultGouriBaseURL, true
	}
	return "", false
}

func resolveRelativeURL(baseURL, rel string) string {
	baseParsed, baseErr := url.Parse(baseURL)
	relParsed, relErr := url.Parse(rel)
	if baseErr == nil && relErr == nil {
		if baseParsed.Path == "" {
			baseParsed.Path = "/"
		}
		return baseParsed.ResolveReference(relParsed).String()
	}
	if strings.HasPrefix(rel, "?") || strings.HasPrefix(rel, "#") {
		return strings.TrimRight(baseURL, "/") + "/" + rel
	}
	return strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(rel, "/")
}

// Run pins the calling goroutine to the OS main thread, initializes NSApplication,
// opens configured windows if none have been created yet, and enters [NSApp run].
func (a *App) Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var initErr error
	objc.AutoreleasePool(func() {
		initErr = a.initAppOnMain()
	})
	if initErr != nil {
		return initErr
	}

	a.mu.RLock()
	needDefaultWindows := len(a.windows) == 0 && a.hasCfg && len(a.cfg.App.Windows) > 0
	var cfgWindows []core.WindowOptions
	if needDefaultWindows {
		cfgWindows = append([]core.WindowOptions(nil), a.cfg.App.Windows...)
	}
	smokeTest := a.smokeTest
	smokeTimeout := a.smokeTimeout
	a.mu.RUnlock()

	for _, wOpts := range cfgWindows {
		if _, err := a.CreateWindow(wOpts); err != nil {
			return fmt.Errorf("create configured window %q: %w", wOpts.Label, err)
		}
	}

	if !smokeTest {
		objc.AutoreleasePool(func() {
			a.nsApp.Send(objc.Sel("activateIgnoringOtherApps:"), true)
		})
	}

	var watchdog *time.Timer
	if smokeTest {
		if smokeTimeout <= 0 {
			smokeTimeout = 10 * time.Second
		}
		a.logger.Info("smoke_test_started", "timeout", smokeTimeout.String())
		watchdog = time.AfterFunc(smokeTimeout, func() {
			a.logger.Error("smoke_test_timeout",
				"timeout", smokeTimeout.String(),
				"error", "smoke test timed out before Quit()",
			)
			a.setRunErr(fmt.Errorf("smoke test timed out after %s", smokeTimeout))
			a.Quit()
		})
	}

	// [NSApp stop:] only affects a running loop; if Quit() already ran (for
	// example from a handler during startup), entering run would never return.
	select {
	case <-a.quitCh:
	default:
		a.running.Store(true)
		a.nsApp.Send(objc.Sel("run"))
		a.running.Store(false)
	}

	if watchdog != nil {
		watchdog.Stop()
	}

	a.cleanupOnExit()
	return a.getRunErr()
}

// Quit cleanly stops the NSApplication run loop from any goroutine.
func (a *App) Quit() {
	a.quitOnce.Do(func() {
		close(a.quitCh)
		stopFn := func() {
			nsApp := a.nsApp
			if nsApp == 0 {
				nsApp = sharedApplication()
			}
			if nsApp == 0 {
				return
			}
			nsApp.Send(objc.Sel("stop:"), pureobjc.ID(0))
			event := pureobjc.ID(objc.Class("NSEvent")).Send(
				objc.Sel("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:"),
				nsEventTypeApplicationDefined,
				objc.NSMakePoint(0, 0),
				uintptr(0),
				float64(0),
				int(0),
				pureobjc.ID(0),
				int16(0),
				int(0),
				int(0),
			)
			if event != 0 {
				nsApp.Send(objc.Sel("postEvent:atStart:"), event, true)
			}
		}

		if objc.IsMainThread() {
			objc.AutoreleasePool(stopFn)
		} else {
			objc.DispatchMainAsync(stopFn)
		}
	})
}

func (a *App) setRunErr(err error) {
	a.runErrMu.Lock()
	if a.runErr == nil {
		a.runErr = err
	}
	a.runErrMu.Unlock()
}

func (a *App) getRunErr() error {
	a.runErrMu.Lock()
	err := a.runErr
	a.runErrMu.Unlock()
	return err
}

func (a *App) ensureNSAppOnMain() {
	if a.nsApp != 0 {
		return
	}
	nsApp := sharedApplication()
	a.mu.RLock()
	hasPolicy := a.hasActivationPolicy
	policy := uintptr(a.activationPolicy)
	smokeTest := a.smokeTest
	appIcon := append([]byte(nil), a.appIcon...)
	a.mu.RUnlock()

	if !hasPolicy {
		if smokeTest {
			policy = nsApplicationActivationPolicyAccessory
		} else {
			policy = nsApplicationActivationPolicyRegular
		}
	}
	nsApp.Send(objc.Sel("setActivationPolicy:"), policy)
	a.nsApp = nsApp
	if len(appIcon) > 0 {
		_ = applyAppIconOnMain(nsApp, appIcon)
	}
}

// SetAppIcon sets the macOS Dock and Application Switcher icon via
// NSApplication.setApplicationIconImage: using an NSImage decoded from pngBytes
// (PNG or any image format accepted by NSImage initWithData:). Passing an empty
// slice clears the override back to the default icon. Safe to call from any
// goroutine (dispatches to the AppKit main thread).
func (a *App) SetAppIcon(pngBytes []byte) error {
	if a == nil {
		return errors.New("darwin: app is nil")
	}
	data := append([]byte(nil), pngBytes...)
	a.mu.Lock()
	a.appIcon = data
	a.mu.Unlock()

	var opErr error
	objc.DispatchMainSync(func() {
		a.ensureNSAppOnMain()
		opErr = applyAppIconOnMain(a.nsApp, data)
	})
	return opErr
}

func applyAppIconOnMain(nsApp pureobjc.ID, data []byte) error {
	if nsApp == 0 {
		return errors.New("darwin: NSApplication unavailable")
	}
	if len(data) == 0 {
		nsApp.Send(objc.Sel("setApplicationIconImage:"), pureobjc.ID(0))
		return nil
	}
	imgCls := pureobjc.ID(objc.Class("NSImage"))
	if imgCls == 0 {
		return errors.New("darwin: AppKit NSImage class unavailable")
	}
	nsData := objc.NSData(data)
	if nsData == 0 {
		return errors.New("darwin: failed to allocate NSData for app icon")
	}
	img := imgCls.Send(objc.Sel("alloc")).Send(objc.Sel("initWithData:"), nsData)
	if img == 0 {
		return errors.New("darwin: NSImage initWithData: failed")
	}
	defer objc.Release(img)
	nsApp.Send(objc.Sel("setApplicationIconImage:"), img)
	return nil
}

// SetActivationPolicy updates the macOS NSApplicationActivationPolicy at runtime.
// Returns true if the policy was updated or was already equal to policy.
func (a *App) SetActivationPolicy(policy ActivationPolicy) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	a.activationPolicy = policy
	a.hasActivationPolicy = true
	a.mu.Unlock()

	var ok bool
	objc.DispatchMainSync(func() {
		nsApp := a.nsApp
		if nsApp == 0 {
			nsApp = sharedApplication()
			a.nsApp = nsApp
		}
		if nsApp != 0 {
			ok = objc.SendBoolWithUintptr(nsApp, objc.Sel("setActivationPolicy:"), uintptr(policy))
			if !ok && ActivationPolicy(objc.SendUintptr(nsApp, objc.Sel("activationPolicy"))) == policy {
				ok = true
			}
		}
	})
	return ok
}

// ActivationPolicy returns the current macOS NSApplicationActivationPolicy.
func (a *App) ActivationPolicy() ActivationPolicy {
	if a == nil {
		return ActivationPolicyRegular
	}
	var current ActivationPolicy
	objc.DispatchMainSync(func() {
		nsApp := a.nsApp
		if nsApp == 0 {
			nsApp = sharedApplication()
		}
		if nsApp != 0 {
			current = ActivationPolicy(objc.SendUintptr(nsApp, objc.Sel("activationPolicy")))
		}
	})
	return current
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

// SetOnReopen registers or replaces the Dock icon reopen callback.
func (a *App) SetOnReopen(fn func(hasVisibleWindows bool) bool) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onReopen = fn
	a.mu.Unlock()
}

// SetOnOpenURLs registers or replaces the OS URL scheme / file open callback.
func (a *App) SetOnOpenURLs(fn func(urls []string)) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onOpenURLs = fn
	a.mu.Unlock()
}

// SetOnNavigation registers or replaces the WebView navigation policy callback.
func (a *App) SetOnNavigation(fn core.NavigationHandler) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onNavigation = fn
	a.mu.Unlock()
}

// SetOnPageLoad registers or replaces the WebView page load lifecycle callback.
func (a *App) SetOnPageLoad(fn core.PageLoadHandler) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onPageLoad = fn
	a.mu.Unlock()
}

// SetOnDownload registers or replaces the WebView download interception callback.
func (a *App) SetOnDownload(fn core.DownloadHandler) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.onDownload = fn
	a.mu.Unlock()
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

// SetOnWindowDPIChanged registers or replaces the backing-scale-change callback at runtime.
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
// Non-nil fields replace the corresponding hooks; nil fields leave existing hooks untouched.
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

// DispatchMainAsync schedules fn to execute asynchronously on the macOS main thread.
func (a *App) DispatchMainAsync(fn func()) {
	if fn == nil {
		return
	}
	objc.DispatchMainAsync(fn)
}

// DispatchMainSync executes fn synchronously on the macOS main thread.
func (a *App) DispatchMainSync(fn func()) {
	if fn == nil {
		return
	}
	objc.DispatchMainSync(fn)
}

// SetOnWebContentProcessTerminate registers or replaces the renderer termination recovery hook.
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

func (a *App) getIPCPolicy() *ipc.IPCPolicy {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	pol := a.ipcPolicy
	a.mu.RUnlock()
	return pol
}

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

// handleShouldTerminate answers applicationShouldTerminate: (Cmd+Q, the app
// menu Quit item, Dock quit, logout, restart and shutdown). Like Tauri's
// RunEvent::ExitRequested, the OnExitRequested hook may prevent the exit; only
// an explicit prevention cancels termination. Otherwise termination proceeds so
// system logout is never blocked, and applicationWillTerminate: runs the exit
// teardown before AppKit ends the process.
func (a *App) handleShouldTerminate() uintptr {
	if cb := a.getOnExitRequested(); cb != nil {
		allow := callBoolCallbackSafe(a.Logger(), "on_exit_requested_panic", true, cb)
		if !allow {
			a.Logger().Info("app_terminate_prevented")
			return nsTerminateCancel
		}
	}
	return nsTerminateNow
}

// handleWillTerminate runs from applicationWillTerminate: on the main thread.
// AppKit exits the process after it returns, so [NSApp run] never returns to
// Run; windows are torn down here so tauri://destroyed listeners still fire,
// matching tao's applicationWillTerminate -> LoopDestroyed.
func (a *App) handleWillTerminate() {
	a.mu.RLock()
	wins := append([]*Window(nil), a.windows...)
	a.mu.RUnlock()
	a.Logger().Info("app_will_terminate", "windows", len(wins))
	a.Quit()
	for _, w := range wins {
		if err := w.Close(); err != nil {
			a.Logger().Warn("app_will_terminate_close_failed", "label", w.id, "error", err.Error())
		}
	}
}

func (a *App) handleReopen(hasVisibleWindows bool) bool {
	if cb := a.getOnReopen(); cb != nil {
		return callBoolCallbackSafe(a.Logger(), "on_reopen_panic", true, func() bool {
			return cb(hasVisibleWindows)
		})
	}
	if !hasVisibleWindows {
		wins := a.Windows()
		if len(wins) > 0 {
			// Each does one thing only, as in Tauri.
			_ = wins[0].Show()
			_ = wins[0].Unminimize()
			_ = wins[0].Focus()
		}
	}
	return true
}

func (a *App) handleOpenURLs(urls []string) {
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

func callBoolCallbackSafe(logger *slog.Logger, event string, fallback bool, fn func() bool) (res bool) {
	res = fallback
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Error(event, "panic", fmt.Sprintf("%v", r))
			}
			res = fallback
		}
	}()
	return fn()
}

func callVoidCallbackSafe(logger *slog.Logger, event string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Error(event, "panic", fmt.Sprintf("%v", r))
			}
		}
	}()
	fn()
}

func (a *App) appDisplayName() string {
	a.mu.RLock()
	hasCfg := a.hasCfg
	name := strings.TrimSpace(a.cfg.ProductName)
	a.mu.RUnlock()
	if hasCfg && name != "" {
		return name
	}
	return "Gouri"
}

func (a *App) initAppOnMain() error {
	a.ensureNSAppOnMain()
	if _, err := a.installMainMenuOnMain(); err != nil {
		return err
	}

	if a.appDelegate == 0 {
		cls, err := ensureAppDelegateClass()
		if err != nil {
			return err
		}
		del := pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		if del == 0 {
			return errors.New("alloc GouriAppDelegate returned nil")
		}
		appDelegateMu.Lock()
		appDelegateRegistry[del] = a
		appDelegateMu.Unlock()

		a.nsApp.Send(objc.Sel("setDelegate:"), del)
		a.appDelegate = del
	}
	return nil
}

func (a *App) cleanupOnExit() {
	a.mu.Lock()
	wins := append([]*Window(nil), a.windows...)
	a.windows = nil
	ownedSchemes := append([]pureobjc.ID(nil), a.ownedSchemeIDs...)
	a.ownedSchemeIDs = nil
	del := a.appDelegate
	a.appDelegate = 0
	menuTarget := a.menuTarget
	a.menuTarget = 0
	a.mu.Unlock()

	a.menuMu.Lock()
	a.menuItemIDs = nil
	a.menuItemEnabled = nil
	a.menuMu.Unlock()

	for _, w := range wins {
		_ = w.Close()
	}

	objc.AutoreleasePool(func() {
		if menuTarget != 0 {
			menuTargetMu.Lock()
			delete(menuTargetApps, menuTarget)
			menuTargetMu.Unlock()
			objc.Release(menuTarget)
		}
		if del != 0 {
			if a.nsApp != 0 {
				a.nsApp.Send(objc.Sel("setDelegate:"), pureobjc.ID(0))
			}
			appDelegateMu.Lock()
			delete(appDelegateRegistry, del)
			appDelegateMu.Unlock()
			objc.Release(del)
		}
		for _, id := range ownedSchemes {
			releaseObjCSchemeHandler(id)
		}
	})
}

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

// SetWindowSize resizes the content area of the window matching label.
func (a *App) SetWindowSize(label string, width, height int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	w.SetSize(width, height)
	return nil
}

// SetWindowPosition moves the frame origin of the window matching label.
func (a *App) SetWindowPosition(label string, x, y int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetPosition(x, y)
}

// ShowWindow makes the window matching label visible. It does not activate the application.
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

// FocusWindow focuses and brings to front the window matching label, unless it is
// hidden or minimized.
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

// WindowNSView returns the native container NSView handle (as uintptr) for the
// window matching label, returning 0 safely for nil apps, unknown labels, closed
// windows, or headless instances.
func (a *App) WindowNSView(label string) uintptr {
	if a == nil {
		return 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.NSView()
}

// WindowWKWebView returns the native WKWebView pointer (as uintptr) for the
// window matching label, or 0 if not found or closed.
func (a *App) WindowWKWebView(label string) uintptr {
	if a == nil {
		return 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.WKWebView()
}

// WindowNSWindow returns the native NSWindow pointer (as uintptr) for the
// window matching label, or 0 if not found or closed.
func (a *App) WindowNSWindow(label string) uintptr {
	if a == nil {
		return 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.NSWindow()
}

// WindowNativeHandle implements core.NativeWindowController, returning the
// container NSView* handle for label (0 if not found or closed).
func (a *App) WindowNativeHandle(label string) uintptr {
	return a.WindowNSView(label)
}

// WindowWebViewHandle implements core.NativeWindowController, returning the
// WKWebView* handle for label (0 if not found or closed).
func (a *App) WindowWebViewHandle(label string) uintptr {
	return a.WindowWKWebView(label)
}

// WindowToplevelHandle implements core.NativeWindowController, returning the
// NSWindow* handle for label (0 if not found or closed).
func (a *App) WindowToplevelHandle(label string) uintptr {
	return a.WindowNSWindow(label)
}

// WindowBackingScale implements core.NativeWindowController, returning the
// backing scale factor for label (0 if not found or closed).
func (a *App) WindowBackingScale(label string) float64 {
	if a == nil {
		return 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.ScaleFactor()
}

// AttachNativeChildView attaches a caller-owned NSView* to the window's container
// view positioned either below (core.NativeZOrderBelow) or above
// (core.NativeZOrderAbove) its WKWebView.
func (a *App) AttachNativeChildView(label string, childNSView uintptr, zOrder core.NativeZOrder) error {
	if a == nil {
		return errors.New("darwin: app is nil")
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return fmt.Errorf("window %q not found", label)
	}
	return w.AttachChildView(childNSView, zOrder)
}

// DetachNativeChildView removes a previously attached NSView* from its superview.
func (a *App) DetachNativeChildView(label string, childNSView uintptr) error {
	if a == nil {
		return errors.New("darwin: app is nil")
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return fmt.Errorf("window %q not found", label)
	}
	return w.DetachChildView(childNSView)
}

// ReloadWindow reloads the active document in the window matching label.
func (a *App) ReloadWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Reload()
}

// WindowIsVisible reports whether the window matching label is currently visible,
// returning false safely for nil apps, unknown labels, or headless instances.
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

// CloseWindow requests that the window matching label close, as the native
// close button does (Tauri Window::close): tauri://close-requested is emitted
// first, and the window stays open when OnWindowCloseRequested blocks it or a JS
// onCloseRequested listener is active (that listener destroys the window unless
// it called preventDefault).
func (a *App) CloseWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	if !w.closeRequested() {
		return nil
	}
	return w.Close()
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

// StartDragging initiates native macOS dragging on the window matching label
// (or the primary window when label is empty).
func (a *App) StartDragging(label string) error {
	w, err := a.resolveTargetWindow(nil, label)
	if err != nil {
		return err
	}
	return w.StartDragging()
}

// ToggleMaximize toggles native macOS zoom/maximize on the window matching label
// (or the primary window when label is empty).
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

// UnminimizeWindow deminiaturizes the window matching label.
func (a *App) UnminimizeWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Unminimize()
}

// MaximizeWindow maximizes/zooms the window matching label if not already zoomed.
func (a *App) MaximizeWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Maximize()
}

// UnmaximizeWindow restores a zoomed/maximized window matching label.
func (a *App) UnmaximizeWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Unmaximize()
}

// IsWindowMaximized reports whether the window matching label is currently maximized/zoomed.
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

// IsWindowFullscreen reports whether the window matching label is currently in macOS full screen mode.
func (a *App) IsWindowFullscreen(label string) (bool, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return false, fmt.Errorf("window %q not found", label)
	}
	return w.IsFullscreen(), nil
}

// SetWindowFullscreen enters or exits macOS full screen mode for the window matching label.
func (a *App) SetWindowFullscreen(label string, fullscreen bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetFullscreen(fullscreen)
}

// IsWindowFocused reports whether the window matching label is currently the key/focused window.
func (a *App) IsWindowFocused(label string) (bool, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return false, fmt.Errorf("window %q not found", label)
	}
	return w.IsFocused(), nil
}

// WindowInnerSize returns the content area width and height of the window matching label.
func (a *App) WindowInnerSize(label string) (int, int, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("window %q not found", label)
	}
	width, height := w.InnerSize()
	return width, height, nil
}

// WindowOuterSize returns the full window frame width and height of the window matching label.
func (a *App) WindowOuterSize(label string) (int, int, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("window %q not found", label)
	}
	width, height := w.OuterSize()
	return width, height, nil
}

// WindowInnerPosition returns the content area origin (x, y) of the window matching label.
func (a *App) WindowInnerPosition(label string) (int, int, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("window %q not found", label)
	}
	x, y := w.InnerPosition()
	return x, y, nil
}

// WindowOuterPosition returns the outer frame origin (x, y) of the window matching label.
func (a *App) WindowOuterPosition(label string) (int, int, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("window %q not found", label)
	}
	x, y := w.OuterPosition()
	return x, y, nil
}

// WindowScaleFactor returns the display backing scale factor of the window matching label.
func (a *App) WindowScaleFactor(label string) (float64, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, fmt.Errorf("window %q not found", label)
	}
	return w.ScaleFactor(), nil
}

// CenterWindow centers the window matching label on its screen.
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

// SetWindowMinSize sets the minimum content area dimensions of the window matching label.
func (a *App) SetWindowMinSize(label string, width, height int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetMinSize(width, height)
}

// SetWindowTheme sets the macOS NSWindow appearance ("dark", "light", or "" for system default).
func (a *App) SetWindowTheme(label, theme string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetTheme(theme)
}

// SetWindowAlwaysOnTop sets whether the window matching label floats above normal windows.
func (a *App) SetWindowAlwaysOnTop(label string, alwaysOnTop bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetAlwaysOnTop(alwaysOnTop)
}

// SetWindowDecorations toggles native window chrome/title bar for the window matching label.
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

// SetWebviewZoom sets the WKWebView page zoom scale factor for the window matching label.
func (a *App) SetWebviewZoom(label string, factor float64) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetZoom(factor)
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

func (a *App) removeWindow(w *Window) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, existing := range a.windows {
		if existing == w {
			a.windows = append(a.windows[:i], a.windows[i+1:]...)
			break
		}
	}
	return len(a.windows)
}

func (a *App) lookupHandler(cmd string) core.InvokeHandler {
	a.mu.RLock()
	h := a.handlers[cmd]
	a.mu.RUnlock()
	if h == nil {
		h = ipc.BuiltinEventHandler(cmd)
	}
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

var (
	appClassOnce sync.Once
	appClass     pureobjc.Class
	appClassErr  error
)

const nsEventTypeKeyUp = uintptr(11)

// ensureApplicationClass registers GouriApplication, an NSApplication subclass
// whose sendEvent: forwards the keyUp of Command shortcuts to the key window.
// AppKit swallows those keyUps (the keyDown went through performKeyEquivalent:),
// so pages never saw keyup for Cmd+<key>; tao's TaoApp applies the same fix.
// The super call uses the static NSApplication class, never the receiver's
// dynamic class, so it is safe if NSApp is isa-swizzled.
func ensureApplicationClass() (pureobjc.Class, error) {
	appClassOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			appClassErr = err
			return
		}
		superCls := pureobjc.GetClass("NSApplication")
		cls, err := pureobjc.RegisterClass(
			"GouriApplication",
			superCls,
			nil,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("sendEvent:"),
					Fn: func(self pureobjc.ID, cmd pureobjc.SEL, event pureobjc.ID) {
						if event != 0 &&
							objc.SendUintptr(event, objc.Sel("type")) == nsEventTypeKeyUp &&
							objc.SendUintptr(event, objc.Sel("modifierFlags"))&nsEventModifierFlagCommand != 0 {
							// Target the event's own window (the key window for real
							// keyboard input), falling back to keyWindow like tao.
							target := event.Send(objc.Sel("window"))
							if target == 0 {
								target = self.Send(objc.Sel("keyWindow"))
							}
							if target != 0 {
								target.Send(objc.Sel("sendEvent:"), event)
								return
							}
						}
						objc.SendSuperUintptrWithID(self, superCls, cmd, event)
					},
				},
			},
		)
		if err != nil {
			appClassErr = fmt.Errorf("register GouriApplication: %w", err)
			return
		}
		appClass = cls
	})
	return appClass, appClassErr
}

// sharedApplication returns NSApp, creating it as a GouriApplication when no
// application object exists yet. If something else created NSApp first, that
// instance is returned unchanged.
func sharedApplication() pureobjc.ID {
	cls, err := ensureApplicationClass()
	if err != nil || cls == 0 {
		return pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
	}
	return pureobjc.ID(cls).Send(objc.Sel("sharedApplication"))
}

func ensureAppDelegateClass() (pureobjc.Class, error) {
	appDelegateOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			appDelegateErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("NSApplicationDelegate"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriAppDelegate",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("applicationShouldTerminate:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID) uintptr {
						appDelegateMu.RLock()
						app := appDelegateRegistry[self]
						appDelegateMu.RUnlock()
						if app != nil {
							return app.handleShouldTerminate()
						}
						return nsTerminateCancel
					},
				},
				{
					Cmd: objc.Sel("applicationShouldHandleReopen:hasVisibleWindows:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID, hasVisibleWindows bool) bool {
						appDelegateMu.RLock()
						app := appDelegateRegistry[self]
						appDelegateMu.RUnlock()
						if app == nil {
							return true
						}
						return app.handleReopen(hasVisibleWindows)
					},
				},
				{
					Cmd: objc.Sel("application:openURLs:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID, urlsID pureobjc.ID) {
						objc.AutoreleasePool(func() {
							appDelegateMu.RLock()
							app := appDelegateRegistry[self]
							appDelegateMu.RUnlock()
							if app == nil {
								return
							}
							urls := objc.GoStringArray(urlsID)
							app.handleOpenURLs(urls)
						})
					},
				},
				{
					Cmd: objc.Sel("applicationShouldTerminateAfterLastWindowClosed:"),
					Fn: func(_self pureobjc.ID, _cmd pureobjc.SEL, _app pureobjc.ID) bool {
						return false
					},
				},
				{
					Cmd: objc.Sel("applicationWillTerminate:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						appDelegateMu.RLock()
						app := appDelegateRegistry[self]
						appDelegateMu.RUnlock()
						if app != nil {
							app.handleWillTerminate()
						}
					},
				},
				{
					Cmd: objc.Sel("applicationSupportsSecureRestorableState:"),
					Fn: func(_self pureobjc.ID, _cmd pureobjc.SEL, _app pureobjc.ID) bool {
						return true
					},
				},
			},
		)
		if err != nil {
			appDelegateErr = fmt.Errorf("register GouriAppDelegate: %w", err)
			return
		}
		appDelegateCls = cls
	})
	return appDelegateCls, appDelegateErr
}

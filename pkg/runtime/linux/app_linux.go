//go:build linux

package linux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

var (
	_ core.App                       = (*App)(nil)
	_ core.NativeWindowController    = (*App)(nil)
	_ core.MainThreadDispatcher      = (*App)(nil)
	_ core.WindowLifecycleHookSetter = (*App)(nil)
	_ core.MonitorProvider           = (*App)(nil)
)

// App implements core.App using Linux GTK3 (GtkWindow) and WebKitGTK (WebKitWebView)
// via Zero-Cgo github.com/ebitengine/purego dynamic loading.
type App struct {
	mu             sync.RWMutex
	libs           *nativeLibs
	cfg            core.Config
	hasCfg         bool
	logger         *slog.Logger
	media          *mediaLoopback
	initScripts    []string
	router         func(ctx context.Context, raw []byte) (evalJS string, err error)
	directIPC      ipc.DirectIPCHandler
	handlers       map[string]core.InvokeHandler
	schemeHandlers map[string]SchemeHandler
	assetProvider  core.AssetProvider
	binaries       *ipc.BinaryRegistry
	localRoots     []localFileRoot
	windows        []*Window
	events ipc.EventListeners

	smokeTest    bool
	smokeTimeout time.Duration
	devMode      bool

	running       atomic.Bool
	quitRequested atomic.Bool
	quitOnce      sync.Once
	quitCh        chan struct{}

	runErrMu sync.Mutex
	runErr   error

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
	defaultIcon                  []byte
	appliedPrgname               string
	appliedAppName               string
	ipcPolicy                    *ipc.IPCPolicy
	ipcResponses                 *ipc.ResponseStore
	directInflight               *ipc.DirectInflightTracker
}

// NewApp creates a new Linux Gouri runtime App and dynamically loads the GTK3
// and WebKitGTK shared libraries (preferring WebKit2GTK 4.1 with 4.0 fallback).
func NewApp(opts ...Option) (*App, error) {
	libs, err := loadNativeLibs()
	if err != nil {
		return nil, err
	}

	a := &App{
		libs:           libs,
		logger:         slog.New(slog.NewJSONHandler(os.Stderr, nil)),
		handlers:       make(map[string]core.InvokeHandler),
		schemeHandlers: make(map[string]SchemeHandler),
		ipcResponses:   ipc.NewResponseStore(),
		directInflight: ipc.NewDirectInflightTracker(ipc.DefaultDirectInflightGrace),
		quitCh:         make(chan struct{}),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}
	a.media = newMediaLoopback(a.logger, a.schemeHandler, DispatchMainAsync)
	return a, nil
}

// schemeHandler returns the handler registered for scheme, or nil.
func (a *App) schemeHandler(scheme string) SchemeHandler {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.schemeHandlers[scheme]
}

// Logger returns the structured logger configured on the App.
func (a *App) Logger() *slog.Logger {
	a.mu.RLock()
	l := a.logger
	a.mu.RUnlock()
	return l
}

// WebKitABI returns the dynamically loaded WebKit2GTK ABI version ("4.1" or "4.0").
func (a *App) WebKitABI() WebKitABI {
	if a == nil || a.libs == nil || a.libs.resolved == nil {
		return ""
	}
	return a.libs.resolved.WebKitABI
}

// Configure applies application configuration, including optional embedded fs.FS assets.
func (a *App) Configure(cfg core.Config) error {
	a.mu.Lock()
	a.cfg = cfg
	a.hasCfg = true
	csp := strings.TrimSpace(cfg.App.Security.CSP)
	if cfg.Assets != nil {
		a.assetProvider = &fsAssetProvider{fsys: cfg.Assets}
		if existing, has := a.schemeHandlers["gouri"]; !has {
			a.schemeHandlers["gouri"] = &assetProviderSchemeHandler{
				provider:   a.assetProvider,
				binaries:   a.binaries,
				localRoots: append([]localFileRoot(nil), a.localRoots...),
				csp:        csp,
			}
		} else if ap, isDefault := existing.(*assetProviderSchemeHandler); isDefault && ap.provider == nil {
			ap.provider = a.assetProvider
		}
	}
	if csp != "" {
		for _, h := range a.schemeHandlers {
			if ap, isDefault := h.(*assetProviderSchemeHandler); isDefault && ap.csp == "" {
				ap.csp = csp
			}
		}
	}
	a.mu.Unlock()
	a.applyAppIdentity()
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

func (a *App) applyAppIdentity() {
	if a == nil || a.libs == nil {
		return
	}
	a.mu.Lock()
	if !a.hasCfg {
		a.mu.Unlock()
		return
	}
	prgname, appName := ResolveLinuxAppIdentity(a.cfg)
	setPrg := prgname != "" && prgname != a.appliedPrgname
	setApp := appName != "" && appName != a.appliedAppName
	if setPrg {
		a.appliedPrgname = prgname
	}
	if setApp {
		a.appliedAppName = appName
	}
	l := a.libs
	a.mu.Unlock()

	if setPrg && l.gSetPrgname != nil {
		l.gSetPrgname(prgname)
	}
	if setApp && l.gSetApplicationName != nil {
		l.gSetApplicationName(appName)
	}
}

func (a *App) buildDefaultSchemeHandler(provider core.AssetProvider) SchemeHandler {
	a.mu.RLock()
	binaries := a.binaries
	roots := append([]localFileRoot(nil), a.localRoots...)
	csp := ""
	if a.hasCfg {
		csp = strings.TrimSpace(a.cfg.App.Security.CSP)
	}
	a.mu.RUnlock()
	return &assetProviderSchemeHandler{
		provider:   provider,
		binaries:   binaries,
		localRoots: roots,
		csp:        csp,
	}
}

func (a *App) refreshDefaultSchemeHandler() {
	a.mu.Lock()
	csp := ""
	if a.hasCfg {
		csp = strings.TrimSpace(a.cfg.App.Security.CSP)
	}
	if h, ok := a.schemeHandlers["gouri"]; ok {
		if ap, isDefault := h.(*assetProviderSchemeHandler); isDefault {
			ap.binaries = a.binaries
			ap.localRoots = append([]localFileRoot(nil), a.localRoots...)
			if ap.csp == "" && csp != "" {
				ap.csp = csp
			}
		}
	} else if a.assetProvider != nil || a.binaries != nil || len(a.localRoots) > 0 {
		a.schemeHandlers["gouri"] = &assetProviderSchemeHandler{
			provider:   a.assetProvider,
			binaries:   a.binaries,
			localRoots: append([]localFileRoot(nil), a.localRoots...),
			csp:        csp,
		}
	}
	a.mu.Unlock()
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
// Must be called before CreateWindow / Run so handlers are attached to WebKitWebContext.
func (a *App) RegisterSchemeHandler(scheme string, handler SchemeHandler) {
	if scheme == "" || handler == nil {
		return
	}
	a.mu.Lock()
	a.schemeHandlers[scheme] = handler
	a.mu.Unlock()

	if a.running.Load() {
		DispatchMainAsync(func() {
			registerSchemeOnWebContext(a.libs, scheme, handler)
		})
	}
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

// CreateWindow creates and optionally shows a native GtkWindow hosting a WebKitWebView.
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
	opts.ClampSize()

	var win *Window
	var createErr error
	DispatchMainSync(func() {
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

func (a *App) resolveInitialURL(opts core.WindowOptions) string {
	a.mu.RLock()
	cfg := a.cfg
	hasCfg := a.hasCfg
	smokeTest := a.smokeTest
	devMode := a.devMode
	_, hasGouriScheme := a.schemeHandlers["gouri"]
	a.mu.RUnlock()

	return resolveWindowInitialURL(
		opts,
		cfg,
		hasCfg,
		smokeTest,
		devMode,
		hasGouriScheme,
		os.Getenv("GOURI_DEV_URL"),
		os.Getenv("GOURI_DEV"),
	)
}

func ensureGTKInitialized(l *nativeLibs) error {
	gtkInitMu.Lock()
	defer gtkInitMu.Unlock()
	if gtkInitialized {
		return nil
	}
	if l.gtkInitCheck(0, 0) == 0 {
		return errors.New("linux: gtk_init_check failed (no graphical display available; ensure DISPLAY or WAYLAND_DISPLAY is set, or run under xvfb-run)")
	}
	gtkInitialized = true
	gtkMainTID.Store(currentTID())
	return nil
}

// Run pins the calling goroutine to the OS main thread, initializes GTK3,
// opens configured windows if none have been created yet, and enters gtk_main().
func (a *App) Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Set GLib prgname / application_name before gtk_init_check so X11 WM_CLASS
	// and Wayland xdg_toplevel app_id match the configured identifier.
	a.applyAppIdentity()

	if err := ensureGTKInitialized(a.libs); err != nil {
		return err
	}
	gtkMainTID.Store(currentTID())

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

	if !a.quitRequested.Load() {
		a.running.Store(true)
		gtkLoopRunning.Store(true)
		a.libs.gtkMain()
		gtkLoopRunning.Store(false)
		a.running.Store(false)
	}

	if watchdog != nil {
		watchdog.Stop()
	}

	a.cleanupOnExit()
	return a.getRunErr()
}

// Quit cleanly stops the GTK main loop from any goroutine.
func (a *App) Quit() {
	a.quitOnce.Do(func() {
		a.quitRequested.Store(true)
		close(a.quitCh)

		stopFn := func() {
			if a.libs != nil && a.libs.gtkMainLevel() > 0 {
				a.libs.gtkMainQuit()
			}
		}

		if IsMainThread() {
			stopFn()
		} else {
			DispatchMainAsync(stopFn)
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

func (a *App) cleanupOnExit() {
	a.mu.Lock()
	wins := append([]*Window(nil), a.windows...)
	a.windows = nil
	a.mu.Unlock()

	if a.media != nil {
		if err := a.media.Close(); err != nil {
			a.Logger().Error("media_loopback_close", "error", err)
		}
	}

	for _, w := range wins {
		_ = w.Close()
	}
}

// SetMenu stores a declarative menu hierarchy for subsequently created windows.
func (a *App) SetMenu(items []core.MenuItem) error {
	a.mu.Lock()
	a.menuItems = cloneMenuItems(items)
	a.mu.Unlock()
	return nil
}

// buildGTKMenuBarOnMain builds the window's menu bar. Item accelerators are
// registered on accelGroup, which the caller attaches to the GtkWindow.
func (a *App) buildGTKMenuBarOnMain(w *Window, items []core.MenuItem, accelGroup uintptr) (uintptr, []uintptr) {
	l := a.libs
	if l.gtkMenuBarNew == nil || l.gtkMenuNew == nil || l.gtkMenuItemNewWithLabel == nil ||
		l.gtkMenuItemSetSubmenu == nil || l.gtkMenuShellAppend == nil {
		return 0, nil
	}
	menuBar := l.gtkMenuBarNew()
	if menuBar == 0 {
		return 0, nil
	}
	setAccelerator := func(item uintptr, role, accelerator string, hasID bool) {
		gtkAccel, register := gtkMenuItemAccelerator(role, accelerator, hasID)
		if gtkAccel == "" || l.gtkAcceleratorParse == nil {
			return
		}
		var key, mods uint32
		l.gtkAcceleratorParse(gtkAccel, &key, &mods)
		if key == 0 {
			a.Logger().Warn("menu_accelerator_invalid", "accelerator", accelerator)
			return
		}
		if register {
			if accelGroup != 0 && l.gtkWidgetAddAccelerator != nil {
				l.gtkWidgetAddAccelerator(item, "activate", accelGroup, key, mods, gtkAccelVisible)
			}
			return
		}
		if l.gtkBinGetChild != nil && l.gtkAccelLabelSetAccel != nil {
			if label := l.gtkBinGetChild(item); label != 0 {
				l.gtkAccelLabelSetAccel(label, key, mods)
			}
		}
	}

	var actionIDs []uintptr
	var populate func(shell uintptr, specs []core.MenuItem)
	populate = func(shell uintptr, specs []core.MenuItem) {
		for _, spec := range specs {
			roleNorm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(spec.Role), "_", ""))
			if roleNorm == "separator" {
				if l.gtkSeparatorMenuItemNew != nil {
					if sep := l.gtkSeparatorMenuItemNew(); sep != 0 {
						l.gtkMenuShellAppend(shell, sep)
					}
				}
				continue
			}

			label := strings.TrimSpace(spec.Label)
			if label == "" {
				label = spec.ID
			}
			if label == "" {
				label = spec.Role
			}
			if label == "" {
				continue
			}

			var item uintptr
			if spec.Checked != nil && l.gtkCheckMenuItemNewWithLabel != nil {
				item = l.gtkCheckMenuItemNewWithLabel(label)
				if item != 0 && l.gtkCheckMenuItemSetActive != nil {
					l.gtkCheckMenuItemSetActive(item, gbool(*spec.Checked))
				}
			} else {
				item = l.gtkMenuItemNewWithLabel(label)
			}
			if item == 0 {
				continue
			}
			if !spec.IsEnabled() && l.gtkWidgetSetSensitive != nil {
				l.gtkWidgetSetSensitive(item, 0)
			}
			if len(spec.Submenu) == 0 {
				setAccelerator(item, roleNorm, spec.Accelerator, strings.TrimSpace(spec.ID) != "")
			}

			if len(spec.Submenu) > 0 {
				sub := l.gtkMenuNew()
				if sub != 0 {
					populate(sub, spec.Submenu)
					l.gtkMenuItemSetSubmenu(item, sub)
				}
			} else if spec.ID != "" || roleNorm != "" {
				actID := menuActionNextID.Add(1)
				if actID == 0 {
					actID = menuActionNextID.Add(1)
				}
				menuActionMu.Lock()
				menuActions[actID] = menuActionBinding{
					app:  a,
					win:  w,
					id:   spec.ID,
					role: roleNorm,
				}
				menuActionMu.Unlock()
				actionIDs = append(actionIDs, actID)
				l.gSignalConnectData(item, "activate", ensureMenuActivateTrampoline(), actID, 0, 0)
			}

			l.gtkMenuShellAppend(shell, item)
		}
	}

	populate(menuBar, items)
	return menuBar, actionIDs
}

func (a *App) dispatchMenuAction(b menuActionBinding) {
	switch b.role {
	case "quit":
		a.RequestExit()
		return
	case "close":
		// muda's CloseWindow item calls gtk_window_close, which asks first.
		if b.win != nil {
			_ = b.win.RequestClose()
		}
		return
	case "minimize":
		if b.win != nil && b.win.gtkWin != 0 && a.libs.gtkWindowIconify != nil {
			a.libs.gtkWindowIconify(b.win.gtkWin)
		}
		return
	case "zoom":
		if b.win != nil {
			_ = b.win.ToggleMaximize()
		}
		return
	case "togglefullscreen":
		if b.win != nil && b.win.gtkWin != 0 && a.libs.gtkWindowFullscreen != nil {
			a.libs.gtkWindowFullscreen(b.win.gtkWin)
		}
		return
	}
	if cmd, ok := gtkEditingCommand(b.role); ok {
		if b.win == nil || a.libs.webkitWebViewExecuteEditingCommand == nil {
			return
		}
		if _, wv, live := b.win.liveHandles(); live && wv != 0 {
			a.libs.webkitWebViewExecuteEditingCommand(wv, cmd)
		}
		return
	}

	if b.id == "" {
		return
	}
	a.mu.RLock()
	handler := a.menuHandler
	a.mu.RUnlock()

	if handler != nil {
		go func(menuID string) {
			defer func() {
				if r := recover(); r != nil {
					a.Logger().Error("menu_handler_panic", "id", menuID, "panic", fmt.Sprintf("%v", r))
				}
			}()
			handler(menuID)
		}(b.id)
	}
	go func(menuID string) {
		if err := a.Emit("menu-event", map[string]any{"id": menuID}); err != nil {
			a.Logger().Error("menu_event_emit_failed", "id", menuID, "error", err.Error())
		}
	}(b.id)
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

// SetOnReopen registers or replaces the reactivation/reopen callback.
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

// SetOnWindowDPIChanged registers or replaces the scale-factor-change callback at runtime.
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

// DispatchMainAsync schedules fn to execute asynchronously on the GTK main loop.
func (a *App) DispatchMainAsync(fn func()) {
	if fn == nil {
		return
	}
	DispatchMainAsync(fn)
}

// DispatchMainSync executes fn synchronously on the GTK main loop.
func (a *App) DispatchMainSync(fn func()) {
	if fn == nil {
		return
	}
	DispatchMainSync(fn)
}

// SetOnWebContentProcessTerminate registers or replaces the WebKitGTK process termination recovery hook.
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

// HandleReopen invokes the OnReopen hook (or shows the primary window when no windows are visible).
func (a *App) HandleReopen(hasVisibleWindows bool) bool {
	if cb := a.getOnReopen(); cb != nil {
		return callBoolCallbackSafe(a.Logger(), "on_reopen_panic", true, func() bool {
			return cb(hasVisibleWindows)
		})
	}
	if !hasVisibleWindows {
		wins := a.Windows()
		if len(wins) > 0 {
			_ = wins[0].Show()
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

// SetWindowSize resizes the window matching label.
func (a *App) SetWindowSize(label string, width, height int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	w.SetSize(width, height)
	return nil
}

// SetWindowPosition moves the window matching label to (x, y).
func (a *App) SetWindowPosition(label string, x, y int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetPosition(x, y)
}

// ShowWindow makes the window matching label visible.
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

// FocusWindow focuses and presents the window matching label.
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

// WindowXID returns the realized X11 Window XID for the window matching label,
// or 0 on non-X11 backends (such as Wayland), nil apps, unknown labels, or closed windows.
func (a *App) WindowXID(label string) uintptr {
	if a == nil {
		return 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.XID()
}

// WindowWebViewOffset returns the WebKitWebView origin relative to the toplevel
// GtkWindow (for example, offset below a GTK menu bar) and the window's scale factor.
func (a *App) WindowWebViewOffset(label string) (x, y int, scale float64) {
	if a == nil {
		return 0, 0, 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0, 0, 0
	}
	return w.WebViewOffset()
}

// WindowNativeHandle implements core.NativeWindowController, returning the X11
// Window XID when running on X11, or the toplevel GtkWindow* pointer otherwise.
func (a *App) WindowNativeHandle(label string) uintptr {
	if a == nil {
		return 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	if xid := w.XID(); xid != 0 {
		return xid
	}
	return w.NativeHandle()
}

// WindowWebViewHandle implements core.NativeWindowController, returning the
// WebKitWebView* pointer (GtkWidget*) for label, or 0 if not found or closed.
func (a *App) WindowWebViewHandle(label string) uintptr {
	if a == nil {
		return 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.WebViewHandle()
}

// WindowToplevelHandle implements core.NativeWindowController, returning the
// toplevel GtkWindow* pointer for label, or 0 if not found or closed.
func (a *App) WindowToplevelHandle(label string) uintptr {
	if a == nil {
		return 0
	}
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return 0
	}
	return w.NativeHandle()
}

// WindowBackingScale implements core.NativeWindowController, returning the
// display scale factor for label (0 if not found or closed).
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

// ReloadWindow reloads the active document in the window matching label.
func (a *App) ReloadWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok || w == nil {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Reload()
}

// CloseWindow asks the window matching label to close, like Tauri's close():
// GTK delivers the same delete-event as the native close button, so
// tauri://close-requested is emitted and the OnWindowCloseRequested hook or a
// JS onCloseRequested listener can keep the window open.
func (a *App) CloseWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.RequestClose()
}

// DestroyWindow closes the window matching label immediately, bypassing
// close-requested handlers (Tauri's destroy()).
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

// StartDragging initiates native GTK3 dragging on the window matching label.
func (a *App) StartDragging(label string) error {
	w, err := a.resolveTargetWindow(nil, label)
	if err != nil {
		return err
	}
	return w.StartDragging()
}

// ToggleMaximize toggles maximize on the window matching label.
func (a *App) ToggleMaximize(label string) error {
	w, err := a.resolveTargetWindow(nil, label)
	if err != nil {
		return err
	}
	return w.ToggleMaximize()
}

// MinimizeWindow minimizes/iconifies the window matching label.
func (a *App) MinimizeWindow(label string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.Minimize()
}

// UnminimizeWindow restores/deiconifies the window matching label.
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

// SetWindowFullscreen enters or exits GTK3 fullscreen mode for the window matching label.
func (a *App) SetWindowFullscreen(label string, fullscreen bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetFullscreen(fullscreen)
}

// IsWindowFocused reports whether the window matching label is currently focused/active.
func (a *App) IsWindowFocused(label string) (bool, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return false, fmt.Errorf("window %q not found", label)
	}
	return w.IsFocused(), nil
}

// WindowInnerSize returns the inner content width and height of the window matching label.
func (a *App) WindowInnerSize(label string) (int, int, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("window %q not found", label)
	}
	width, height := w.InnerSize()
	return width, height, nil
}

// WindowOuterSize returns the outer window frame width and height of the window matching label.
func (a *App) WindowOuterSize(label string) (int, int, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("window %q not found", label)
	}
	width, height := w.OuterSize()
	return width, height, nil
}

// WindowInnerPosition returns the inner content screen origin (x, y) of the window matching label.
func (a *App) WindowInnerPosition(label string) (int, int, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("window %q not found", label)
	}
	x, y := w.InnerPosition()
	return x, y, nil
}

// WindowOuterPosition returns the outer window frame origin (x, y) of the window matching label.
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

// CenterWindow centers the window matching label on screen.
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

// SetWindowMinSize sets the minimum size request of the window matching label.
func (a *App) SetWindowMinSize(label string, width, height int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetMinSize(width, height)
}

// SetWindowTheme sets the GTK3 dark/light theme preference ("dark", "light", or "").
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

// SetWindowDecorations enables or disables native GTK3 window decorations on the window matching label.
func (a *App) SetWindowDecorations(label string, decorations bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetDecorations(decorations)
}

// SetAppIcon sets the default runtime icon (encoded PNG or other gdk_pixbuf_loader
// format) for future windows and applies it to all currently open GTK windows.
// Passing an empty slice clears the runtime icon.
func (a *App) SetAppIcon(pngBytes []byte) error {
	if a == nil {
		return errors.New("linux: app is nil")
	}
	copied := append([]byte(nil), pngBytes...)
	a.mu.Lock()
	a.defaultIcon = copied
	wins := append([]*Window(nil), a.windows...)
	l := a.libs
	a.mu.Unlock()

	if l != nil && l.gtkWindowSetDefaultIcon != nil && gtkInitialized {
		var defaultErr error
		DispatchMainSync(func() {
			if len(copied) == 0 {
				l.gtkWindowSetDefaultIcon(0)
				return
			}
			pixbuf, err := l.pixbufFromBytes(copied)
			if err != nil {
				defaultErr = err
				return
			}
			l.gtkWindowSetDefaultIcon(pixbuf)
			l.gObjectUnref(pixbuf)
		})
		if defaultErr != nil {
			return defaultErr
		}
	}

	var firstErr error
	for _, w := range wins {
		if w == nil {
			continue
		}
		if err := w.SetIconBytes(copied); err != nil && !errors.Is(err, ErrWindowClosed) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// SetWindowIcon sets the GTK window icon for label from tightly-packed 32-bit RGBA
// pixel data via gdk_pixbuf_loader and gtk_window_set_icon. Passing (nil, 0, 0) clears it.
func (a *App) SetWindowIcon(label string, rgba []byte, width, height int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetIcon(rgba, width, height)
}

// SetWindowIconBytes sets the GTK window icon for label from encoded image bytes
// (e.g. PNG) via gdk_pixbuf_loader and gtk_window_set_icon. Passing empty clears it.
func (a *App) SetWindowIconBytes(label string, data []byte) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.SetIconBytes(data)
}

// OpenDialog opens a native GTK3 file/directory chooser dialog.
func (a *App) OpenDialog(ctx context.Context, opts OpenDialogOptions) ([]string, bool, error) {
	var parent uintptr
	if w, err := a.resolveTargetWindow(nil, ""); err == nil && w != nil {
		parent = w.NativeHandle()
	}
	return OpenFileDialog(ctx, parent, opts)
}

// SaveDialog opens a native GTK3 save-file chooser dialog.
func (a *App) SaveDialog(ctx context.Context, opts SaveDialogOptions) (string, bool, error) {
	var parent uintptr
	if w, err := a.resolveTargetWindow(nil, ""); err == nil && w != nil {
		parent = w.NativeHandle()
	}
	return SaveFileDialog(ctx, parent, opts)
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

func (a *App) handleBuiltinDialogCommand(ctx context.Context, sender *Window, req core.InvokeRequest) (core.InvokeResponse, bool) {
	var parent uintptr
	if sender != nil {
		parent = sender.NativeHandle()
	}
	switch req.Cmd {
	case "plugin:dialog|open":
		var opts OpenDialogOptions
		if len(req.Args) > 0 && string(req.Args) != "null" {
			if err := json.Unmarshal(req.Args, &opts); err != nil {
				return core.NewInvokeErrorResponse(req.ID, err), true
			}
		}
		paths, ok, err := OpenFileDialog(ctx, parent, opts)
		if err != nil {
			return core.NewInvokeErrorResponse(req.ID, err), true
		}
		if !ok || len(paths) == 0 {
			return core.NewInvokeResponse(req.ID, nil), true
		}
		if opts.Multiple {
			return core.NewInvokeResponse(req.ID, paths), true
		}
		return core.NewInvokeResponse(req.ID, paths[0]), true

	case "plugin:dialog|save":
		var opts SaveDialogOptions
		if len(req.Args) > 0 && string(req.Args) != "null" {
			if err := json.Unmarshal(req.Args, &opts); err != nil {
				return core.NewInvokeErrorResponse(req.ID, err), true
			}
		}
		p, ok, err := SaveFileDialog(ctx, parent, opts)
		if err != nil {
			return core.NewInvokeErrorResponse(req.ID, err), true
		}
		if !ok || p == "" {
			return core.NewInvokeResponse(req.ID, nil), true
		}
		return core.NewInvokeResponse(req.ID, p), true

	case "plugin:dialog|ask", "plugin:dialog|confirm":
		var opts AskDialogOptions
		if len(req.Args) > 0 && string(req.Args) != "null" {
			_ = json.Unmarshal(req.Args, &opts)
		}
		confirmed, err := AskDialog(ctx, opts)
		if err != nil {
			return core.NewInvokeErrorResponse(req.ID, err), true
		}
		return core.NewInvokeResponse(req.ID, confirmed), true

	case "plugin:dialog|message":
		var opts MessageDialogOptions
		if len(req.Args) > 0 && string(req.Args) != "null" {
			_ = json.Unmarshal(req.Args, &opts)
		}
		if err := MessageDialog(ctx, opts); err != nil {
			return core.NewInvokeErrorResponse(req.ID, err), true
		}
		return core.NewInvokeResponse(req.ID, nil), true

	default:
		return core.InvokeResponse{}, false
	}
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

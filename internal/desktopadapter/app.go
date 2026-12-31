package desktopadapter

import (
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/htmldoc"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

var (
	// ErrStopped is the answer to everything that needs the event loop after its end.
	ErrStopped = errors.New("runtime: the application has ended")
	// ErrRunning is the answer to a Run inside or beside another one.
	ErrRunning = errors.New("runtime: Run is already active")
	// ErrWrongThread rejects a Run that cannot own the native event loop.
	ErrWrongThread = errors.New("runtime: Run must be called on the main thread; call it from the main goroutine")
	// ErrBusy is the answer to Run while a window or the application is being made on its thread.
	ErrBusy = errors.New("runtime: Run cannot be called while a window is being made")
	// ErrRestart says that the application asked for a restart and has no Options.Restart.
	ErrRestart = errors.New("runtime: restart is not available")
)

// ExitError is the result of Run if the application asked for an exit code other than zero. The
// adapter never ends the process itself. The Run of pkg/runtime does it with this code.
type ExitError struct{ Code int32 }

func (e ExitError) Error() string { return fmt.Sprintf("runtime: exit code %d", e.Code) }

// Options is what an application is made of.
type Options struct {
	// Setup is the application callback after the configured windows and assets
	// are ready. It runs once, before the Ready event.
	Setup        func() error
	WindowEvents *WindowEvents // optional public plugin bindings
	Settings     Settings
	Logger       *slog.Logger // nil for slog.Default

	// SmokeTimeout ends a smoke test, after ten seconds if it is not positive.
	SmokeTimeout time.Duration

	// Hooks are the callbacks of the application. OnExitRequested can refuse an exit that the user or
	// the page asks for; Quit and the end of the last window do not ask, as in the current backends.
	// A plugin of the port can prevent both. OnDestroyed gets each window once.
	Hooks *Hooks

	// Restart starts the program again with the Env that the application was built with. If a restart was
	// asked for, it is called once, in the last event of the loop, after the cleanup and with the windows
	// that are left still there, as in Tauri. Run then lets go of the rest and returns, without an error if
	// that worked. The adapter never ends the process, so main has to when Run has returned.
	Restart func(tauriutils.Env) error

	// Runtime makes the event loop.
	Runtime tauriruntime.RuntimeType
	// AnyThread permits the caller of Run to choose the UI thread until
	// the first native window or event loop has been created.
	AnyThread bool
	// Thread identifies the thread of the caller and says whether it is the main one of the process.
	Thread func() (id uint64, main bool)
	// Windows makes the window and its webview. It runs on the owner thread.
	Windows WindowFactory
	// Connect is how the later steps bring in their parts. The functions run in order on the owner
	// thread, once, before tauri.Builder.Build. An error ends the setup.
	Connect []func(*tauri.Builder, *tauri.Context, Application) (*tauri.Builder, error)
	// LocalOrigins lists additional exact origins treated as the application's
	// own content (mirrors runtime.WithLocalOrigins).
	LocalOrigins []string
	// Policy is WithIPCPolicy, for every window of the application. It needs IPC.
	Policy *ipc.IPCPolicy
	// IPC connects what enforces Policy and WindowOptions.DisableIPC, after Connect.
	IPC IPCGate
	// Menus is the backend of the menu plugin. It serves this application only.
	Menus *Menus
	// Trays is the backend of the tray plugin. It needs Menus.
	Trays *Trays
	// MenuKeysFromPage reports a public Go menu shortcut pressed while the page has the focus on
	// Windows. A Tauri menu leaves the key to the page. It needs Menus.
	MenuKeysFromPage bool
	// Built runs on the owner thread when the application is built, before its first window.
	Built func()
	// Native is what the port has no function for.
	Native Native
	// OnRunEvent observes raw tauri.RunEvent values in Tauri's order before
	// desktopadapter translates or synthesizes lifecycle callbacks (for example,
	// before forgetAll runs on RunEventExit).
	OnRunEvent func(tauri.RunEvent)
	// RunEvent is the application callback after plugin dispatch.
	RunEvent tauri.RunCallback
	// Builder is tauri.NewBuilder if it is nil.
	Builder func(tauriruntime.RuntimeType) *tauri.Builder
}

// The life of an application. It only goes forward.
type phase int

const (
	collecting phase = iota // no native object exists
	building                // on the owner thread, inside tauri.Builder.Build
	built                   // the loop exists, does not turn yet, and queues what it gets
	running
	stopping // the loop is over, windows are being let go
	ended
)

// App is the lifecycle of one application: tauri.App on its event loop, with the promises of
// core.App about threads, order and errors. The core.App is internal/desktopapp.App, which stands on it.
//
// The first CreateWindow or Run on the UI thread builds the application, and that thread stays
// its owner. No lock is held while a callback runs.
type App struct {
	opts        Options
	policyWrite sync.Mutex // serializes additions and full IPC policy replacements

	mu            sync.Mutex
	phase         phase
	entered       bool // Run was called
	owner         uint64
	config        core.Config
	configured    bool
	converted     Application
	built         Application // the configuration that the port has
	native        *tauri.App
	handle        tauriruntime.RuntimeHandle
	proxy         tauriruntime.EventLoopProxy
	making        int      // calls of createWindow, which can be nested
	quitEarly     bool     // Quit came before the application was built
	schemes       []string // of tauri.Context
	quits         int         // requests of Quit that the loop has not answered
	exiting       bool        // RunEventExit was delivered; shutdown cannot be prevented
	turned        bool        // the loop has the application now, and Close of it does nothing
	gone          bool        // a window went while the loop turned
	restart       bool        // the last event came with a restart
	restartErr    error
	watchdog      error       // the smoke test ran out of time
	smokeTimer    *time.Timer // stopped when Run returns
	smokeDeadline time.Time   // next watchdog deadline; moved on by each accepted ExitRequested
	smokeWarned   bool        // smoke_test_shutdown_pending was already logged
	configuredErr error // failure creating configured windows in setup
	cause         error // why the application ended before Run
	tasks         []*task
	waiting       bool // the log says that work waits for Run
	windows       []*NativeWindow
	leaving       []*NativeWindow // closed, but the port still has them and their labels
	shown         map[string]*ipc.PageCall
	warnedPage    map[string]*ipc.PageCall
	asked         map[string]bool // see askLoad
	htmlDocs      map[string]*htmldoc.Tracker
	icon          *image.Image // of every new window
	ipc           *policySlot  // what decides about pages, nil until it is connected
	authority     *port.RuntimeAuthority
}

// TauriHandle is the *tauri.AppHandle for the functions of pkg/tauriplugin, or nil while the application is not built.
func (a *App) TauriHandle() any {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.native == nil {
		return nil
	}
	return a.native.Handle()
}

// New reserves the process for one application, and only then calls collect, which may run code of
// the user. If anything fails the process is free again.
func New(collect func() (Options, error)) (*App, error) {
	return desktopowner.Construct(func() (*App, error) {
		o, err := collect()
		if err != nil {
			return nil, err
		}
		for _, part := range []struct {
			name    string
			missing bool
		}{{"runtime", o.Runtime == nil}, {"thread", o.Thread == nil}, {"window factory", o.Windows == nil}} {
			if part.missing {
				return nil, fmt.Errorf("%w: no %s", desktopowner.ErrUnavailable, part.name)
			}
		}
		if o.Policy != nil && o.IPC == nil {
			return nil, errNoIPCGate
		}
		if len(o.LocalOrigins) > 0 {
			validated := make([]string, 0, len(o.LocalOrigins))
			for _, raw := range o.LocalOrigins {
				origin, err := ipc.ExactOrigin(raw)
				if err != nil {
					return nil, err
				}
				validated = append(validated, origin)
			}
			o.LocalOrigins = validated
		}
		o.Policy = o.Policy.Clone()
		if o.Logger == nil {
			o.Logger = slog.Default()
		}
		if o.Builder == nil {
			o.Builder = tauri.NewBuilder
		}
		a := &App{opts: o}
		if o.AnyThread {
			// Pre-Run calls from the creator can build windows immediately.
			a.owner, _ = o.Thread()
		}
		desktopowner.SetProcess(a)
		desktopowner.SetDialog(a)
		if o.Trays != nil && o.Menus == nil {
			return nil, fmt.Errorf("%w: tray icons without menus", desktopowner.ErrUnavailable)
		}
		if o.Menus != nil {
			o.Menus.init(a)
			a.opts.Connect = append(slices.Clip(a.opts.Connect), o.Menus.connect)
			desktopowner.SetMenus(o.Menus)
			if o.Trays != nil {
				o.Trays.init(o.Menus)
				desktopowner.SetTrays(o.Trays)
			}
		}
		if o.WindowEvents != nil {
			p := pluginApp{App: a, options: *o.WindowEvents}
			a.opts.Connect = append(slices.Clip(a.opts.Connect), p.connect)
		}
		return a, nil
	})
}

// Configure takes the configuration and reports what the port cannot take, for example a label. It
// works at any time until the application ends. After the first CreateWindow or Run it is for the
// windows that are made later, and for the configured ones if Run has not begun. A setting that the port has
// used by then gives a LateConfigureError if it changes, and the log names one that has no effect.
func (a *App) checkSecurityConfig(cfg core.Config) error {
	a.mu.Lock()
	policy, logger := a.opts.Policy, a.opts.Logger
	a.mu.Unlock()
	err := ipc.CheckSecurityConfig(policy, cfg.App.Security)
	if err != nil && policy == nil {
		logger.Warn("security_config_not_applied", "error", err.Error())
		return nil
	}
	return err
}

// InvokeKey is the secret of the scripts, once the application is built.
func InvokeKey(a *App) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.native == nil {
		return ""
	}
	return a.native.InvokeKey()
}

func (a *App) Configure(cfg core.Config) error {
	if err := a.checkSecurityConfig(cfg); err != nil {
		return err
	}
	converted, err := ConvertConfig(cfg, a.opts.Settings)
	if err != nil {
		return err
	}
	if len(converted.DisableIPC) > 0 && a.opts.IPC == nil {
		return errNoIPCGate
	}
	cfg.App.Windows = slices.Clone(cfg.App.Windows)
	var ignored []string
	a.mu.Lock()
	switch {
	case a.phase >= stopping:
		err = a.stopped()
	case a.phase == collecting:
		a.config, a.configured, a.converted = cfg, true, converted
	default:
		ignored, err = a.configureLate(cfg, converted)
	}
	a.mu.Unlock()
	if ignored != nil {
		a.opts.Logger.Warn("late_configure_ignored", "settings", ignored)
	}
	return err
}

// stopped needs the lock.
func (a *App) stopped() error {
	if a.cause != nil {
		return fmt.Errorf("%w: %w", ErrStopped, a.cause)
	}
	return ErrStopped
}

// build makes the event loop and tauri.App once on the UI thread. A failure is final:
// a process has one event loop, and starting another backend is never an answer.
func (a *App) build() error {
	id, _ := a.opts.Thread()
	a.mu.Lock()
	return a.buildLocked(id)
}

// buildLocked takes the configuration before releasing the lock. It always unlocks.
func (a *App) buildLocked(id uint64) error {
	switch {
	case a.opts.AnyThread && a.owner != id:
		a.mu.Unlock()
		return ErrWrongThread
	case a.phase == building:
		a.mu.Unlock()
		return errors.New("runtime: the application is still being built")
	case a.phase >= stopping:
		defer a.mu.Unlock()
		return a.stopped()
	case a.phase != collecting:
		a.mu.Unlock()
		return nil
	}
	a.phase, a.owner = building, id
	converted, configured := a.converted, a.configured
	tauriDefaults := a.config.App.TauriWindowDefaults
	if a.built = converted; !configured {
		a.built, _ = ConvertConfig(core.Config{}, a.opts.Settings) // what a setting that is not given means
	}
	a.mu.Unlock()

	if ignored := buildmode.Ignored(a.opts.Settings.DevMode); len(ignored) > 0 {
		a.opts.Logger.Warn("production_build_ignores_dev_settings", "ignored", ignored)
	}
	dev := a.opts.Settings.development()
	context := &tauri.Context{
		Dev:         dev,
		Devtools:    dev || buildmode.Development(),
		DefaultMenu: tauri.DefaultMenu,
		// Upstream crates/tauri/src/scope/mod.rs:53-72: when protocol-asset is
		// disabled, Scopes::allow_file and Scopes::allow_directory are Ok(())
		// no-ops. configureFiles wraps this hook when assetProtocol.enable is true.
		AllowDrop: func(string, bool, bool) {},
		MainThread: func() bool {
			id, _ := a.opts.Thread()
			return id == a.owner
		},
		ExitReturns:    true,
		RestartProcess: a.restartProcess,
	}
	if configured {
		context.Config, context.PackageInfo = converted.Config, converted.Package
		context.TauriCrateVersion = converted.TauriCrateVersion
		context.TauriPluginVersions = converted.TauriPluginVersions
		context.TauriDependencies = converted.TauriDependencies
		context.TauriConfigSource = converted.TauriConfigSource
		context.JSONConfigOrder = converted.features.JSONConfigOrder
		serdeVersion := converted.TauriDependencies["tauri/serde_json"]
		context.JSONFeatures = serdejson.Features{
			PreserveOrder:  converted.features.JSONPreserveOrder,
			FloatRoundtrip: converted.features.JSONFloatRoundtrip,
			Ryu:            serdejson.UsesRyu(serdeVersion),
		}.WithPrecision(converted.features.JSONArbitraryPrecision, serdeVersion)
		context.Unstable = converted.features.Unstable
		context.WebviewDataURL = converted.features.WebviewDataURL
		context.URLPattern = converted.features.URLPattern
		context.DisableTray = converted.features.disableTray
		context.Devtools = context.Devtools || converted.features.Devtools
		if converted.features.source {
			context.ImageDecoder = image.DecoderFor(converted.features.ImagePNG, converted.features.ImageICO)
		}
		if converted.Config.App.TrayIcon != nil {
			context.BuildTray = func(h *tauri.AppHandle, cfg *tauriutils.TrayIconConfig) error {
				img, err := a.decodeIcon(converted.TrayIconData)
				if err != nil {
					return fmt.Errorf("app.trayIcon: %w", err)
				}
				if img == nil {
					return errors.New("app.trayIcon: missing embedded icon data")
				}
				id := "main"
				if cfg.ID != nil {
					id = *cfg.ID
				}
				b := tauri.NewTrayIconBuilderWithID(id).
					Icon(*img).IconAsTemplate(cfg.IconIsTemplate || cfg.IconAsTemplate).
					ShowMenuOnLeftClick(cfg.ShowMenuOnLeftClick).ShowMenuOnRightClick(cfg.ShowMenuOnRightClick)
				if name := cfg.AutosaveName; name != nil {
					b.AutosaveName(*name)
				}
				if cfg.Title != nil {
					b.Title(*cfg.Title)
				}
				if cfg.Tooltip != nil {
					b.Tooltip(*cfg.Tooltip)
				}
				icon, err := b.Build(h)
				if err != nil {
					return fmt.Errorf("app.trayIcon: %w", err)
				}
				icon.Close() // the app resource table retains its own handle
				return nil
			}
		}
		// Run creates the declared windows only when none were supplied.
		// Existing windows must not change the application's config.
		context.HostCreatesWindows = true
	}

	done := false
	var err error
	defer func() {
		if !done { // failed or panicked
			a.end(err)
		}
	}()
	if context.Config.App.Security.Pattern.Use == "isolation" {
		page := converted.Isolation
		if page == nil || len(page.HTML) == 0 {
			err = errors.New("app.security.pattern: missing isolation page, build with gouri build or gouri dev")
			return err
		}
		context.Pattern, err = tauri.NewEmbeddedIsolationPattern(page.HTML, page.Scripts, page.Styles)
		if err != nil {
			return err
		}
	}
	if context.Authority == nil {
		var source *Application
		if context.Dev && converted.features.source {
			source = &converted
		}
		if context.Authority, err = buildRuntimeAuthority(a.policy(), a.effectiveGOOS(), source); err != nil {
			err = fmt.Errorf("runtime: build runtime authority: %w", err)
			return err
		}
	}
	if set := a.opts.Native.identity; configured && set != nil {
		set(converted.Config.Identifier, converted.Package.Name, tauriDefaults)
	}
	if tauriDefaults && context.Dev {
		context.AppIcon = converted.dockIcon()
		context.SetAppIcon = a.opts.Native.SetDockIcon
	}
	if len(converted.WindowIconData) > 0 {
		var icon *image.Image
		if icon, err = a.decodeIcon(converted.WindowIconData); err != nil {
			err = fmt.Errorf("app.windowIconData: %w", err)
			return err
		}
		context.DefaultIcon = &tauriruntime.Icon{RGBA: icon.RGBA(), Width: icon.Width(), Height: icon.Height()}
	} else if context.DefaultIcon == nil {
		context.DefaultIcon = loadDefaultWindowIcon(a.effectiveGOOS())
	}
	native, err := a.connect(context, converted)
	if err != nil {
		err = fmt.Errorf("runtime: build the application: %w", err)
		return err
	}
	done = true
	native.ResourcesTable().Add(processCleanup{})
	if a.opts.Settings.SmokeTest && a.opts.Settings.GOOS == "darwin" {
		native.SetActivationPolicy(tauriruntime.ActivationPolicyAccessory) // not in the Dock
	}

	handle := native.Handle().RuntimeHandle()
	proxy := handle.CreateProxy()
	a.mu.Lock()
	a.native, a.handle, a.proxy, a.phase = native, handle, proxy, built
	queued := len(a.tasks)
	a.quits = min(a.quits, 1)
	a.quitEarly = a.quits > 0
	a.mu.Unlock()
	for range queued {
		_ = proxy.SendEvent(wake{})
	}
	a.watchLiveResize()
	if a.opts.Built != nil {
		a.opts.Built()
	}
	return nil
}

// processCleanup is in the resource table of the application, so every CleanupBeforeExit lets go of what
// public plugins hold for the process, such as the lock of single_instance.
type processCleanup struct{}

func (processCleanup) ResourceName() string { return "processCleanup" }
func (processCleanup) Close()               { desktopowner.Cleanup() }

func (a *App) connect(context *tauri.Context, converted Application) (*tauri.App, error) {
	context.ShouldTerminate = a.exitAllowed
	b := a.opts.Builder(a.opts.Runtime)
	if a.opts.AnyThread {
		var err error
		b, err = b.AnyThread()
		if err != nil {
			return nil, err
		}
	}
	for _, part := range a.opts.Connect {
		var err error
		if b, err = part(b, context, converted); err != nil {
			return nil, err
		}
	}
	a.schemes = context.Schemes
	b, err := a.connectWindows(b)
	if err == nil {
		b, err = a.connectEvents(b)
	}
	if err == nil {
		b, err = a.connectBrowser(b)
	}
	if err == nil && a.opts.IPC != nil {
		b, err = a.opts.IPC(b, context, a.IPCAccess)
	}
	if slot, ok := context.DocumentPolicy.(*policySlot); ok {
		slot.owner.Store(a)
		a.mu.Lock()
		a.ipc, a.authority = slot, context.Authority
		a.mu.Unlock()
	}
	if err != nil {
		return nil, err
	}
	// Create configured windows inside RunEventReady (tauri.App.setup), matching
	// upstream tauri 2.12.7 timing, so startup events are dispatched live rather
	// than buffered until after the first page loads and subscribes. Use
	// SetupAssets so any Builder.Setup hook registered by Connect is preserved.
	prevSetupAssets := context.SetupAssets
	context.SetupAssets = func(app *tauri.App) error {
		a.mu.Lock()
		var configured []core.WindowOptions
		if len(a.windows) == 0 {
			configured = a.config.App.Windows
		}
		a.mu.Unlock()
		for _, o := range configured {
			if !o.CreatesOnStartup() {
				continue
			}
			if _, err := a.createWindow(o, nil); err != nil {
				err = fmt.Errorf("create configured window %q: %w", o.Label, err)
				a.mu.Lock()
				a.configuredErr = err
				a.mu.Unlock()
				return err
			}
		}
		if prevSetupAssets != nil {
			if err := prevSetupAssets(app); err != nil {
				return err
			}
		}
		// Not before: GTK gives the loop what waits in the queue before it says that it is ready.
		a.mu.Lock()
		handle, quitting := a.handle, a.quitEarly
		a.mu.Unlock()
		if quitting {
			_ = handle.RequestExit(0)
		}
		return nil
	}
	if setup := a.opts.Setup; setup != nil {
		b, err = b.Setup(func(*tauri.App) error { return setup() })
		if err != nil {
			return nil, err
		}
	}
	return b.Build(context)
}

// Run makes the configured windows if there is no window yet, turns the event loop until the
// application quits, and returns. It works once on the UI thread. A failure of the setup hook is
// its error; a panic of a callback goes through it once everything is let go.
func (a *App) Run() (err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	id, main := a.opts.Thread()
	a.mu.Lock()
	switch {
	case a.phase == ended:
		defer a.mu.Unlock()
		return a.stopped()
	case a.entered:
		a.mu.Unlock()
		return ErrRunning
	case !a.opts.AnyThread && !main, a.opts.AnyThread && a.phase != collecting && id != a.owner:
		a.mu.Unlock()
		return ErrWrongThread
	case a.making > 0:
		a.mu.Unlock()
		return ErrBusy
	}
	if a.opts.AnyThread && a.phase == collecting {
		// Claim the thread while holding the same lock as Call. A window
		// built before Run already fixed the owner and cannot move.
		a.owner = id
	}
	a.entered = true
	a.mu.Unlock()

	// Also if a callback panics, so that nobody waits for a loop that is gone.
	defer func() {
		cause := a.setupFailed()
		if cause != nil {
			_ = recover() // the port panics with the text of this error, as Tauri does
			err = cause
		}
		a.end(cause)
	}()

	if err := a.build(); err != nil {
		return err
	}

	if a.opts.Settings.SmokeTest {
		timer := a.watch()
		defer func() {
			a.mu.Lock()
			a.smokeTimer = nil
			timer.Stop()
			a.mu.Unlock()
		}()
	}
	a.mu.Lock()
	native := a.native
	a.phase, a.turned = running, true
	a.mu.Unlock()
	code, err := native.RunReturn(a.event)

	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case a.watchdog != nil:
		return a.watchdog
	case err != nil:
		return err
	case a.restart:
		return a.restartErr
	case code != 0:
		return ExitError{code}
	}
	return nil
}

// restartProcess starts the new process inside the last event of the loop, after the cleanup, where Tauri does
// it too. There this process ends at once. Here it goes on, and Run reports the result.
func (a *App) restartProcess() error {
	a.mu.Lock()
	first, native := !a.restart, a.native
	a.restart = true
	a.mu.Unlock()
	if !first {
		return nil
	}
	err := ErrRestart
	if a.opts.Restart != nil {
		if err = a.opts.Restart(*native.Handle().Env()); err != nil {
			err = fmt.Errorf("runtime: restart: %w", err)
		}
	}
	a.mu.Lock()
	a.restartErr = err
	a.mu.Unlock()
	return nil
}

func (a *App) setupFailed() error {
	a.mu.Lock()
	native := a.native
	cfgErr := a.configuredErr
	a.mu.Unlock()
	if cfgErr != nil {
		return cfgErr
	}
	if native == nil || native.SetupError() == nil {
		return nil
	}
	return fmt.Errorf("runtime: set up the application: %w", native.SetupError())
}

func (a *App) smokeTimeout() time.Duration {
	if a.opts.SmokeTimeout > 0 {
		return a.opts.SmokeTimeout
	}
	return 10 * time.Second
}

func (a *App) watch() *time.Timer {
	timeout := a.smokeTimeout()
	a.opts.Logger.Info("smoke_test_started", "timeout", timeout.String())
	a.mu.Lock()
	a.smokeWarned = false
	a.smokeDeadline = time.Now().Add(timeout)
	timer := time.AfterFunc(timeout, func() {
		a.mu.Lock()
		if rem := time.Until(a.smokeDeadline); rem > 0 {
			if a.smokeTimer != nil {
				a.smokeTimer.Reset(rem)
			}
			a.mu.Unlock()
			return
		}
		switch {
		case a.exiting || a.phase >= stopping:
			first := !a.smokeWarned
			a.smokeWarned = true
			a.mu.Unlock()
			if first {
				a.opts.Logger.Warn("smoke_test_shutdown_pending", "timeout", timeout.String(), "detail", "Quit() was accepted; shutdown is still running")
			}
			return
		case a.quits > 0:
			first := !a.smokeWarned
			a.smokeWarned = true
			a.smokeDeadline = time.Now().Add(timeout)
			if a.smokeTimer != nil {
				a.smokeTimer.Reset(timeout)
			}
			a.mu.Unlock()
			if first {
				a.opts.Logger.Warn("smoke_test_shutdown_pending", "timeout", timeout.String(), "detail", "Quit() was called; waiting for shutdown")
			}
			return
		}
		a.watchdog = fmt.Errorf("smoke test timed out after %s", timeout)
		a.mu.Unlock()
		a.opts.Logger.Error("smoke_test_timeout", "timeout", timeout.String(), "error", "smoke test timed out before Quit()")
		a.Quit()
	})
	a.smokeTimer = timer
	a.mu.Unlock()
	return timer
}

// AppIdentifier returns the configured application identifier, or "".
func (a *App) AppIdentifier() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.built.Config.Identifier
}

// SetWindowLifecycleHooks replaces the non-nil lifecycle callbacks and keeps the others.
func (a *App) SetWindowLifecycleHooks(hooks core.WindowLifecycleHooks) {
	a.opts.Hooks.SetWindowLifecycleHooks(hooks)
}

// Quit ends the application without asking, from any goroutine and any number of times. Before Run
// it makes Run return as soon as its loop turns. After Run it does nothing. A plugin of the port
// can prevent the exit, as in Tauri; the next Quit then is a new request.
func (a *App) Quit() {
	a.mu.Lock()
	a.quits++
	handle := a.handle
	a.mu.Unlock()
	if handle != nil {
		// Fails only if the loop is already over.
		_ = handle.RequestExit(0)
	}
}

// Exit ends the application with code without asking OnExitRequested, from any goroutine.
// It returns ErrStopped after the application has ended or ErrNoApplication before Run builds it.
func (a *App) Exit(code int) error {
	a.mu.Lock()
	if a.phase >= stopping {
		err := a.stopped()
		a.mu.Unlock()
		return err
	}
	handle := a.handle
	if handle == nil {
		a.mu.Unlock()
		return ErrNoApplication
	}
	a.quits++
	a.mu.Unlock()
	if err := handle.RequestExit(int32(code)); err != nil {
		a.mu.Lock()
		if a.quits > 0 {
			a.quits--
		}
		a.mu.Unlock()
		return err
	}
	return nil
}

// Restart asks the application to exit and to run Options.Restart in the last event, as request_restart of
// Tauri does.
func (a *App) Restart() error {
	a.mu.Lock()
	if a.phase >= stopping {
		err := a.stopped()
		a.mu.Unlock()
		return err
	}
	native := a.native
	a.mu.Unlock()
	if native == nil {
		return ErrNoApplication
	}
	return native.Handle().RequestRestart()
}

// Cleanup releases the port's native resources before an external installer or updater exits
// the process itself. Safe to call after the application has already ended.
func (a *App) Cleanup() {
	_ = a.Call(func() {
		a.mu.Lock()
		native := a.native
		a.mu.Unlock()
		if native != nil {
			native.CleanupBeforeExit()
		}
	})
}

// Parent returns the borrowed top-level native window handle for label (NSWindow, HWND, or
// GtkWindow), or 0 if the window is gone. Intended for dialogs running inside Call.
func (a *App) Parent(label string) uintptr {
	if label == "" {
		return 0
	}
	return a.WindowToplevelHandle(label)
}

// RequestExit asks OnExitRequested and quits if that agrees, as the quit entry of a menu does.
func (a *App) RequestExit() bool {
	if !a.exitAllowed() {
		return false
	}
	a.Quit()
	return true
}

func (a *App) exitAllowed() bool {
	f := a.opts.Hooks.get().OnExitRequested
	return f == nil || a.askBool("on_exit_requested_panic", f)
}

// guard keeps a panic of a hook away from the event loop, as the current backends do.
func (a *App) guard(message string, after func()) {
	if r := recover(); r != nil {
		a.opts.Logger.Error(message, "panic", r)
		after()
	}
}

// SetRunEventObserver installs an observer that receives raw tauri.RunEvent
// values in Tauri's order before desktopadapter translates or synthesizes
// lifecycle callbacks.
func (a *App) SetRunEventObserver(fn func(tauri.RunEvent)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.opts.OnRunEvent = fn
}

// RegisterPortPlugin registers a translated tauri.Plugin on the underlying
// tauri application. Before Build runs it is appended to Options.Connect so
// its Initialize, WindowCreated, and OnEvent hooks run in Tauri's order;
// after Build runs it delegates directly to AppHandle.Plugin.
//
// It goes before the plugin of pkg/plugin of the same name over __TAURI_INTERNALS__, and does not ask that one's options
// nor the scopes of a router's policy, only those of WithIPCPolicy. See Bindings.DecidesItself for its commands that wait.
func (a *App) RegisterPortPlugin(p *tauri.Plugin) error {
	a.mu.Lock()
	switch a.phase {
	case collecting:
		a.opts.Connect = append(a.opts.Connect, func(b *tauri.Builder, _ *tauri.Context, _ Application) (*tauri.Builder, error) {
			return b.Plugin(p)
		})
		a.mu.Unlock()
		return nil
	case built, running:
		native := a.native
		a.mu.Unlock()
		if native == nil {
			return ErrStopped
		}
		return native.Handle().Plugin(p)
	default:
		a.mu.Unlock()
		return ErrStopped
	}
}

// event gets the events of the loop, after the plugins did.
func (a *App) event(app *tauri.AppHandle, e tauri.RunEvent) {
	if _, ok := e.Runtime.(tauriruntime.RunEventExit); ok {
		a.mu.Lock()
		a.exiting = true
		a.mu.Unlock()
	}
	a.mu.Lock()
	observe := a.opts.OnRunEvent
	a.mu.Unlock()
	if observe != nil {
		observe(e)
	}
	if fn := a.opts.RunEvent; fn != nil {
		fn(app, e)
	}
	switch v := e.Runtime.(type) {
	case tauriruntime.RunEventUserEvent:
		if _, ok := v.Event.(wake); ok {
			a.runTask()
		}
	case tauriruntime.RunEventOpened:
		a.opened(v)
	case tauriruntime.RunEventReopen:
		a.reopen(v)
	case tauriruntime.RunEventExitRequested:
		a.mu.Lock()
		quitting, gone := a.quits > 0, a.gone
		if quitting && v.Code != nil && *v.Code != tauri.RestartExitCode {
			a.quits--
		}
		if quitting && a.smokeTimer != nil {
			timeout := a.smokeTimeout()
			a.smokeDeadline = time.Now().Add(timeout)
			a.smokeTimer.Reset(timeout)
		}
		a.mu.Unlock()
		switch {
		case quitting:
		case v.Code == nil:
			// The runtime has no window left. That ends the application, as in Tauri and without
			// asking, unless the only windows that went were closed before Run.
			if !gone {
				a.prevent(e)
			}
		case *v.Code != tauri.RestartExitCode && !a.exitAllowed():
			a.prevent(e)
		}
	case tauriruntime.RunEventExit:
		// Not only at the end of Run: on macOS the system can end the process after this event.
		a.stop()
		a.forgetAll()
	}
}

func (a *App) prevent(e tauri.RunEvent) {
	if err := e.PreventExit(); err != nil {
		a.opts.Logger.Error("prevent_exit", "error", err)
	}
}

// stop refuses new work and answers everybody who waits.
func (a *App) stop() {
	a.mu.Lock()
	if a.phase < stopping {
		a.phase = stopping
	}
	left, err := a.tasks, a.stopped()
	a.tasks = nil
	a.releaseLabels()
	a.mu.Unlock()
	a.drop(left, err)
}

// forgetAll reports the windows that are left, in the order of their creation.
func (a *App) forgetAll() {
	a.mu.Lock()
	windows := slices.Clone(a.windows)
	a.mu.Unlock()
	for _, w := range windows {
		a.forget(w)
	}
}

// end lets go of everything, on the owner thread and before Run returns.
func (a *App) end(cause error) {
	a.mu.Lock()
	if a.phase == ended {
		a.mu.Unlock()
		return
	}
	a.cause = cause
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.phase = ended
		a.mu.Unlock()
	}()
	a.stop()
	a.forgetAll()

	a.mu.Lock()
	native, turned := a.native, a.turned
	a.mu.Unlock()
	switch {
	case native == nil:
	case !turned:
		native.Close()
	default:
		// The loop did this with its last event, if it had one, and then nothing is left to close.
		native.CleanupBeforeExit()
	}
}

//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	goruntime "runtime"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// ErrWindowClosed is returned by operations on a window that is closed.
var ErrWindowClosed = desktopadapter.ErrWindowClosed

// App is one desktop application. A process has one: NewApp returns an error if there is another already.
// Its methods can be called from any goroutine, except Run, which belongs to the main one.
type App struct {
	platform // has most of the methods

	hooks    *desktopadapter.Hooks
	bindings *desktopadapter.Bindings
	menus    *desktopadapter.Menus
	set      settings

	mu          sync.Mutex
	native      bool // platform is there
	served      bool // the schemes are fixed
	policy      *ipc.IPCPolicy
	schemes     map[string]scheme
	order       []string // of the schemes
	name        string   // Config.ProductName
	menuItems   []core.MenuItem
	menuHandler func(id string)
	menuSet     bool   // the application is built and has its menu
	scratch     string // a directory that Run removes at its end
}

var _ core.App = (*App)(nil)

// settings are the options that nothing changes after New.
type settings struct {
	capabilityRouter *ipc.Router

	contextAssets func(*tauri.Context) error

	startup      Startup
	editMetadata func(*desktopadapter.AppMetadata)
	uriSchemes   map[string]tauri.AsyncProtocol
	states       []func(*tauri.Builder) (*tauri.Builder, error)
	setup        func() error
	runEvent     tauri.RunCallback
	menu         func(*tauri.AppHandle) (*tauri.Menu, error)
	menuEvents   []func(*tauri.AppHandle, tauri.MenuEvent)
	trayEvents   []func(*tauri.AppHandle, tauri.TrayIconEvent)
	err          error // of an option
	logger       *slog.Logger
	initScripts  []string
	router       RouterFunc
	direct       ipc.DirectIPCHandler
	mainThread   map[string]bool // canonical names for native commands
	exactMain    map[string]bool // original names for imported plugin commands
	requests     []string        // commands taking a tauri::ipc::Request
	plugins      []*tauri.Plugin // see WithTauriPlugins
	guestOnly    []string
	globalAPIs   []string
	settings     desktopadapter.Settings
	smoke        desktopadapter.Options // SmokeTimeout alone
	origins      []string
	icon         []byte
	activation   *int

	dataDirectory   string // not on macOS
	highRefreshRate bool   // macOS
	userData        string // Windows
	browser         string // Windows
	binaries        *ipc.BinaryRegistry
	localRoots      []string
}

func init() {
	// The main goroutine stays on the main thread of the process, before any code of the application runs. AppKit, GTK
	// and Win32 want one thread, and without this the scheduler could move the goroutine between CreateWindow and Run.
	goruntime.LockOSThread()
	processThread = wryrt.NativeSystem().CurrentThread()
}

// processThread is the main thread of the process, which runs the init functions.
var processThread uint64

// Option configures an App in NewApp.
type Option func(*App)

// desktopOwner links a manager to the application whose window factory,
// IPC policy and event loop it uses. The association belongs to this
// manager's state and cannot be selected by an invoke argument.
type desktopOwner struct{ app *App }

// FromManager resolves a native handle from a command or event callback.
func FromManager(m tauri.Manager) core.App {
	if m != nil {
		if owner, ok := tauri.TryState[desktopOwner](m); ok && owner.Get().app != nil {
			return owner.Get().app
		}
	}
	return nil
}

// New makes the application. Nothing native exists before the first CreateWindow or Run.
func New(serve Serve, opts ...Option) (*App, error) {
	a := &App{
		hooks:   desktopadapter.NewHooks(desktopadapter.Callbacks{}),
		menus:   &desktopadapter.Menus{},
		schemes: map[string]scheme{},
	}
	WithState(desktopOwner{a})(a)
	a.bindings = desktopadapter.NewBindings(desktopadapter.BindingOptions{
		Async:        a.set.async,
		OnMainThread: func() bool { return a.OnOwnerThread() },
	})
	a.set.logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	inner, err := desktopadapter.New(func() (desktopadapter.Options, error) {
		for _, opt := range opts {
			if opt != nil {
				opt(a)
			}
		}
		if a.set.err != nil {
			return desktopadapter.Options{}, a.set.err
		}
		return a.options(serve)
	})
	if err != nil {
		return nil, err
	}
	for _, name := range a.set.guestOnly {
		a.bindings.GuestOnly(name)
	}
	for _, p := range a.set.plugins {
		if err := inner.RegisterPortPlugin(p); err != nil {
			return nil, err
		}
		a.bindings.DecidesItself(p.Name)
	}
	a.platform = platform{App: inner}
	a.mu.Lock()
	a.native = true
	a.mu.Unlock()
	return a, nil
}

var endProcess = os.Exit // a test replaces it

// Run runs the event loop until the application ends. It ends the process, as run of tao does with every code, if the
// application asked for one other than zero (plugin:process|exit). Everything is cleaned up by then, but deferred
// functions of the caller do not run. It returns in all other cases. An application that has to go on after an exit of
// its page can call RunReturn.
func (a *App) Run() error {
	err := a.run()
	var exit desktopadapter.ExitError
	if errors.As(err, &exit) {
		endProcess(int(exit.Code))
	}
	return err
}

// RunReturn returns the native exit status after the same cleanup as Run.
func (a *App) RunReturn() (int32, error) {
	err := a.run()
	var exit desktopadapter.ExitError
	if errors.As(err, &exit) {
		return exit.Code, nil
	}
	return 0, err
}

func (a *App) run() error {
	err := a.platform.Run()
	if a.scratch != "" {
		_ = os.RemoveAll(a.scratch) // what WebView2 still has open stays
	}
	return err
}

// WithAppMetadata installs a hook for each application configuration.
func WithAppMetadata(edit func(*desktopadapter.AppMetadata)) Option {
	return func(a *App) { a.set.editMetadata = edit }
}

func (a *App) options(serve Serve) (desktopadapter.Options, error) {
	sys := wryrt.NativeSystem()
	a.bindings.SetHandlers(a.set.router, a.set.direct, a.set.requests...)

	s := a.set.settings
	s.GOOS = goruntime.GOOS
	s.AppScheme = a.answersApp()
	s.EnvDevURL, s.EnvDev = buildmode.EnvDevURL(), buildmode.EnvDev()

	factory, err := a.factory()
	if err != nil {
		return desktopadapter.Options{}, err
	}
	if a.set.dataDirectory != "" && goruntime.GOOS != "darwin" {
		factory.DataDirectory = a.set.dataDirectory
	}
	// The schemes, the scripts and the policy are read when the application is built, so that what the program sets
	// between NewApp and Run counts.
	var converted desktopadapter.Application
	scripts := a.set.initScripts
	return desktopadapter.Options{
		Settings:         s,
		EditMetadata:     a.set.editMetadata,
		OverrideTrayIcon: a.set.startup.overrideTray,
		TrayIconImage:    a.set.startup.trayIcon,
		Setup:            a.set.setup,
		RunEvent:         a.set.runEvent,
		Logger:           a.set.logger,
		SmokeTimeout:     a.set.smoke.SmokeTimeout,
		Hooks:            a.hooks,
		Restart: func(env tauriutils.Env) error {
			return desktopadapter.Restart(env, converted.TauriCrateVersion)
		},
		AnyThread: a.set.startup.AnyThread && (goruntime.GOOS == "linux" || goruntime.GOOS == "windows"),
		Runtime:   wryrt.Type{System: sys, Devtools: s.DevMode || buildmode.Development()},
		Thread: func() (uint64, bool) {
			id := sys.CurrentThread()
			return id, id == processThread // wherever New was called
		},
		Windows: func(app *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			return factory.Build(app, w) // Connect completes it
		},
		Native:           desktopadapter.SystemNative(),
		LocalOrigins:     a.set.origins,
		Policy:           a.policy,
		Menus:            a.menus,
		Trays:            &desktopadapter.Trays{},
		MenuKeysFromPage: true,
		Built:            a.built,
		Connect: []func(*tauri.Builder, *tauri.Context, desktopadapter.Application) (*tauri.Builder, error){
			func(b *tauri.Builder, c *tauri.Context, app desktopadapter.Application) (*tauri.Builder, error) {
				converted = app
				a.set.startup.applyWindowIcon(c)
				// AppHandle::restart on the event thread cannot wait for the
				// event loop. It can even run before adapter build completes.
				c.RestartAndExit = func(env tauriutils.Env) {
					if err := desktopadapter.Restart(env, app.TauriCrateVersion); err != nil {
						slog.Error("failed to restart app", "error", err)
					}
					endProcess(0)
				}
				configured, err := a.set.startup.apply(b)
				if err != nil {
					return nil, err
				}
				b = configured
				for _, register := range a.set.states {
					var err error
					b, err = register(b)
					if err != nil {
						return nil, fmt.Errorf("manage application state: %w", err)
					}
				}
				if a.set.menu != nil {
					var err error
					b, err = b.Menu(a.set.menu)
					if err != nil {
						return nil, err
					}
				}
				for _, fn := range a.set.menuEvents {
					var err error
					b, err = b.OnMenuEvent(fn)
					if err != nil {
						return nil, err
					}
				}
				for _, fn := range a.set.trayEvents {
					var err error
					b, err = b.OnTrayIconEvent(fn)
					if err != nil {
						return nil, err
					}
				}
				if factory.DataDirectory == "" {
					var err error
					if factory.DataDirectory, err = a.dataDirectory(app); err != nil {
						return nil, err
					}
				}
				served, err := serve(a.content(), app)
				if err != nil {
					return nil, err
				}
				scripts = append(append([]string(nil), served.InitScripts...), scripts...)
				b, err = served.Connect(b, c, app)
				if err != nil {
					return nil, err
				}
				if a.set.contextAssets != nil {
					if err := a.set.contextAssets(c); err != nil {
						return nil, err
					}
				}
				return b, nil
			},
		},
		IPC: func(b *tauri.Builder, c *tauri.Context, _ func(string) (desktopadapter.IPCAccess, error)) (*tauri.Builder, error) {
			a.mu.Lock()
			policy := a.policy
			a.mu.Unlock()
			b, err := desktopadapter.ConnectIPC(desktopadapter.IPCOptions{
				Policy:           policy,
				CapabilityRouter: a.set.capabilityRouter,
				Direct:           a.set.direct,
				Router:           a.set.router,
				LocalOrigins:     a.set.origins,
				InitScripts:      scripts,
				GlobalAPIs:       a.set.globalAPIs,
				Disabled:         func(label string) bool { return a.platform.IPCDisabled(label) },
				Logger:           a.set.logger,
				DocumentContext: func(_, view string) context.Context {
					ctx, err := a.platform.RequestContext(view)
					if err != nil {
						return nil
					}
					return ctx
				},
			})(b, c, converted)
			if err != nil {
				return nil, err
			}
			return a.bindings.Connect(b, c, converted)
		},
	}, nil
}

// built runs on the main thread, before the first window.
func (a *App) built() {
	a.dress()
	a.mu.Lock()
	a.menuSet = true
	items := a.menuItems
	a.mu.Unlock()
	if len(items) == 0 {
		return // Tauri's menu
	}
	if err := a.installMenu(items); err != nil {
		a.Logger().Error("menu_install_failed", "error", err)
	}
}

// Logger returns the logger of WithLogger, or the default one.
func (a *App) Logger() *slog.Logger { return a.set.logger }

// Configure takes the configuration of the application. Call it before the first CreateWindow and before Run: after
// that, a setting that is in use already cannot change, and the error names it.
func (a *App) Configure(cfg core.Config) error {
	if err := a.platform.Configure(cfg); err != nil {
		return err
	}
	a.mu.Lock()
	a.name = strings.TrimSpace(cfg.ProductName)
	a.mu.Unlock()
	return nil
}

// Bind registers handler for command, for the pages of the application. It can be called at any time.
func (a *App) Bind(command string, handler core.InvokeHandler) { a.bindings.Bind(command, handler) }

// BindStruct registers the exported methods of receiver as commands.
func (a *App) BindStruct(receiver any) error { return a.bindings.BindStruct(receiver) }

// SetIPCPolicy replaces the policy of WithIPCPolicy, also for the windows that are open. If the pages cannot get the
// new policy any more, the old one stays and the log says so.
func (a *App) SetIPCPolicy(policy *ipc.IPCPolicy) {
	a.mu.Lock()
	a.policy = policy.Clone()
	native := a.native
	a.mu.Unlock()
	if native {
		a.platform.SetIPCPolicy(policy)
	}
}

// CreateWindow opens a window. The first call belongs to the main goroutine.
func (a *App) CreateWindow(opts core.WindowOptions) (core.Window, error) {
	return a.BuildWindow(opts, nil)
}

// BuildWindow creates a window through the application's usual factory.
func (a *App) BuildWindow(opts core.WindowOptions, builder desktopadapter.WindowBuilder) (core.Window, error) {
	w, err := a.platform.BuildWindow(opts, builder)
	if err != nil {
		return nil, err
	}
	return a.window(w), nil
}

// NewWindow is CreateWindow.
func (a *App) NewWindow(opts core.WindowOptions) (core.Window, error) { return a.CreateWindow(opts) }

// WindowByLabel returns the open window with this label.
func (a *App) WindowByLabel(label string) (*Window, bool) {
	w, ok := a.platform.WindowByLabel(label)
	if !ok {
		return nil, false
	}
	return a.window(w), true
}

// GetWindow is WindowByLabel.
func (a *App) GetWindow(label string) (*Window, bool) { return a.WindowByLabel(label) }

// Windows returns the open windows.
func (a *App) Windows() []*Window {
	var all []*Window
	for _, w := range a.platform.Windows() {
		all = append(all, a.window(w))
	}
	return all
}

// focused is the window with the focus, or the only one.
func (a *App) focused() *Window {
	all := a.Windows()
	for _, w := range all {
		if w.IsFocused() {
			return w
		}
	}
	if len(all) == 1 {
		return all[0]
	}
	return nil
}

// recovered logs the panic of a callback. Use it with defer.
func (a *App) recovered(message string, attrs ...any) {
	if r := recover(); r != nil {
		a.Logger().Error(message, append(attrs, "panic", fmt.Sprintf("%v", r))...)
	}
}

func (s *settings) fail(err error) { s.err = errors.Join(s.err, err) }

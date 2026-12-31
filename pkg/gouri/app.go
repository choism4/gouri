package gouri

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

// Options configures a high-level Gouri desktop application.
type Options struct {
	// Assets is an optional combined fs.FS (for example `//go:embed all:dist gouri*.conf.json all:capabilities`).
	// When set, New automatically discovers:
	//   - gouri.conf.json (+ platform overlays gouri.<os>.conf.json)
	//   - dist/ subdirectory for frontend static assets
	//   - capabilities/ subdirectory for IPC capability files
	Assets fs.FS

	// Config overrides config discovery from Assets when non-nil.
	Config *core.Config

	// ConfigBytes overrides config discovery with raw JSON bytes when non-empty.
	ConfigBytes []byte

	// Dist overrides the dist/ subdirectory inside Assets when non-nil.
	Dist fs.FS

	// Capabilities overrides capabilities/ discovery inside Assets when non-nil.
	Capabilities fs.FS

	// CapabilitiesDir sets the directory name inside Capabilities or Assets (default: "capabilities").
	CapabilitiesDir string

	// Plugins registers only the selected built-in or third-party RouterRegistrar plugins,
	// keeping unused plugins out of the compiled binary. Pass plugin.BuiltinRouterPlugins()
	// to register all 11 built-in desktop plugins.
	Plugins []plugin.RouterRegistrar

	// Logger overrides the default JSON stderr slog.Logger.
	Logger *slog.Logger

	// SmokeTest runs the app in offscreen smoke-test mode (also enabled by GOURI_SMOKE_TEST=1).
	SmokeTest bool

	// SmokeTimeout sets the watchdog timeout for smoke-test or verify runs (default: 10s).
	SmokeTimeout time.Duration

	// Verify enables the built-in `gouri verify` DOM/media/IPC self-verification probe
	// (also enabled automatically when GOURI_VERIFY=1 is set).
	Verify bool

	// RuntimeOptions appends low-level pkg/runtime.AppOption hooks (menus, lifecycle, navigation, etc.).
	RuntimeOptions []gourirt.AppOption
}

// App is a high-level Gouri desktop application backed by runtime.SlimApp.
type App struct {
	cfg       core.Config
	router    *ipc.Router
	binaries  *ipc.BinaryRegistry
	policy    *ipc.IPCPolicy
	logger    *slog.Logger
	opts      Options
	devMode   bool
	smokeMode bool
	verifyOn  bool

	mu      sync.Mutex
	runtime gourirt.SlimApp

	verifyDone atomic.Bool
	verifyPass atomic.Bool
	verifyOnce sync.Once
	verifyErr  string
}

// New constructs a configured Gouri App ready for command registration via
// [Handle], [HandleValue], [HandleNoArgs], and binary stream registration via
// [App.Stream]. Call [App.Run] on the main goroutine to start the event loop.
func New(opts Options) (*App, error) {
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}

	cfg, err := resolveConfig(opts)
	if err != nil {
		return nil, err
	}

	if distFS, err := resolveDist(opts); err != nil {
		return nil, err
	} else if distFS != nil {
		cfg.Assets = distFS
	}

	smokeMode := opts.SmokeTest || isTruthyEnv("GOURI_SMOKE_TEST")
	verifyOn := opts.Verify || isTruthyEnv("GOURI_VERIFY")

	if devURL := strings.TrimSpace(os.Getenv("GOURI_DEV_URL")); devURL != "" && gourirt.IsDevelopment() {
		cfg.Build.DevURL = devURL
	}
	devMode := !smokeMode && !verifyOn && gourirt.IsDevelopment() && strings.TrimSpace(cfg.Build.DevURL) != ""

	policy, err := resolvePolicy(opts, cfg)
	if err != nil {
		return nil, err
	}

	router := ipc.NewRouter()
	router.SetPolicy(policy)

	for _, p := range opts.Plugins {
		if err := plugin.RegisterRouterPlugin(router, p); err != nil {
			return nil, fmt.Errorf("gouri: register plugin %q: %w", p.Name(), err)
		}
	}

	app := &App{
		cfg:       cfg,
		router:    router,
		binaries:  ipc.NewBinaryRegistry(),
		policy:    policy,
		logger:    logger,
		opts:      opts,
		devMode:   devMode,
		smokeMode: smokeMode,
		verifyOn:  verifyOn,
	}

	if verifyOn {
		app.registerVerifyHandler()
	}

	return app, nil
}

// Config returns the resolved core.Config.
func (a *App) Config() core.Config { return a.cfg }

// Router returns the underlying IPC router for advanced configuration.
func (a *App) Router() *ipc.Router { return a.router }

// Binaries returns the high-throughput gouri://binary/<name> registry.
func (a *App) Binaries() *ipc.BinaryRegistry { return a.binaries }

// Bind registers a raw core.InvokeHandler for command.
func (a *App) Bind(command string, handler core.InvokeHandler) {
	a.router.Bind(command, handler)
}

// Stream registers static raw bytes served at gouri://localhost/binary/<name>
// with zero JSON/base64 overhead and full HTTP 206 Range support.
func (a *App) Stream(name string, data []byte, contentType string) {
	a.binaries.RegisterStatic(name, data, contentType)
}

// StreamFunc registers a dynamic raw binary producer served at gouri://localhost/binary/<name>.
func (a *App) StreamFunc(name string, fn ipc.BinaryHandler) {
	a.binaries.Register(name, fn)
}

// Emit broadcasts an event to all open windows once the app is running.
func (a *App) Emit(event string, payload any) error {
	a.mu.Lock()
	rt := a.runtime
	a.mu.Unlock()
	if rt == nil {
		return errors.New("gouri: app is not running")
	}
	return rt.Emit(event, payload)
}

// Quit terminates the running application event loop.
func (a *App) Quit() {
	a.mu.Lock()
	rt := a.runtime
	a.mu.Unlock()
	if rt != nil {
		rt.Quit()
	}
}

// Run builds the native runtime, configures windows, and enters the OS event loop.
// Must be called from the main goroutine.
func (a *App) Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var (
		protoRouter *protocol.Router
		err         error
	)
	if a.devMode {
		protoRouter, err = protocol.NewFromConfig(a.cfg, true, a.binaries)
	} else {
		protoRouter, err = protocol.NewStaticFromConfig(a.cfg, a.binaries)
	}
	if err != nil {
		return fmt.Errorf("gouri: protocol router: %w", err)
	}

	rtOpts := make([]gourirt.AppOption, 0, 8+len(a.opts.RuntimeOptions))
	rtOpts = append(rtOpts,
		gourirt.WithLogger(a.logger),
		gourirt.WithIPCPolicy(a.policy),
		gourirt.WithInitScript(ipc.BridgeScript()),
		gourirt.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			resp := a.router.HandleRaw(ctx, raw)
			return ipc.FormatResolveJS(resp)
		}),
		gourirt.WithProtocolHandler("gouri", func(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (int, map[string]string, []byte) {
			resp := protoRouter.Handle(ctx, method, rawURL, headers, body)
			return resp.StatusCode, resp.Headers, resp.Data
		}),
	)

	if a.verifyOn {
		rtOpts = append(rtOpts, gourirt.WithInitScript(verifyInitScript()))
	}

	if a.smokeMode || a.verifyOn {
		timeout := a.opts.SmokeTimeout
		if raw := strings.TrimSpace(os.Getenv("GOURI_SMOKE_TIMEOUT")); raw != "" {
			if d, pErr := time.ParseDuration(raw); pErr == nil && d > 0 {
				timeout = d
			}
		}
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		rtOpts = append(rtOpts, gourirt.WithSmokeTest(timeout))
	} else if a.devMode {
		rtOpts = append(rtOpts, gourirt.WithDevMode(true))
	}

	rtOpts = append(rtOpts, a.opts.RuntimeOptions...)

	rtApp, err := gourirt.NewSlimApp(rtOpts...)
	if err != nil {
		return fmt.Errorf("gouri: create runtime: %w", err)
	}
	a.mu.Lock()
	a.runtime = rtApp
	a.mu.Unlock()

	if err := rtApp.Configure(a.cfg); err != nil {
		return fmt.Errorf("gouri: configure runtime: %w", err)
	}

	if err := rtApp.Run(); err != nil {
		return err
	}

	if a.verifyOn {
		if !a.verifyDone.Load() {
			return errors.New("gouri verify: exited without receiving verification report")
		}
		if !a.verifyPass.Load() {
			if a.verifyErr != "" {
				return fmt.Errorf("gouri verify failed: %s", a.verifyErr)
			}
			return errors.New("gouri verify failed")
		}
	}
	return nil
}

// Handle registers a strongly-typed command handler on app without reflect.Method.
func Handle[Args any, Resp any](app *App, command string, fn func(context.Context, Args) (Resp, error)) {
	if app != nil {
		ipc.Handle(app.router, command, fn)
	}
}

// HandleValue registers an infallible typed command handler on app.
func HandleValue[Args any, Resp any](app *App, command string, fn func(context.Context, Args) Resp) {
	if app != nil {
		ipc.HandleValue(app.router, command, fn)
	}
}

// HandleVoid registers a typed command handler returning only an error.
func HandleVoid[Args any](app *App, command string, fn func(context.Context, Args) error) {
	if app != nil {
		ipc.HandleVoid(app.router, command, fn)
	}
}

// HandleNoArgs registers a zero-argument command handler returning (Resp, error).
func HandleNoArgs[Resp any](app *App, command string, fn func(context.Context) (Resp, error)) {
	if app != nil {
		ipc.HandleNoArgs(app.router, command, fn)
	}
}

// HandleNoArgsValue registers an infallible zero-argument command handler.
func HandleNoArgsValue[Resp any](app *App, command string, fn func(context.Context) Resp) {
	if app != nil {
		ipc.HandleNoArgsValue(app.router, command, fn)
	}
}

// HandleAction registers a zero-argument command handler returning only an error.
func HandleAction(app *App, command string, fn func(context.Context) error) {
	if app != nil {
		ipc.HandleAction(app.router, command, fn)
	}
}

func resolveConfig(opts Options) (core.Config, error) {
	if opts.Config != nil {
		return *opts.Config, nil
	}
	if len(opts.ConfigBytes) > 0 {
		cfg, err := core.ParseConfig(opts.ConfigBytes)
		if err != nil {
			return core.Config{}, fmt.Errorf("gouri: parse ConfigBytes: %w", err)
		}
		return cfg, nil
	}
	if opts.Assets != nil {
		if _, err := fs.Stat(opts.Assets, "gouri.conf.json"); err == nil {
			cfg, err := core.ParseConfigFS(opts.Assets, runtime.GOOS)
			if err != nil {
				return core.Config{}, fmt.Errorf("gouri: parse gouri.conf.json from Assets: %w", err)
			}
			return cfg, nil
		}
	}
	return core.ParseConfig([]byte(`{"productName":"Gouri App","version":"0.1.0","identifier":"io.github.choism4.gouri.app","app":{"windows":[{"label":"main","title":"Gouri App","width":800,"height":600}]}}`))
}

func resolveDist(opts Options) (fs.FS, error) {
	if opts.Dist != nil {
		return opts.Dist, nil
	}
	if opts.Assets == nil {
		return nil, nil
	}
	if info, err := fs.Stat(opts.Assets, "dist"); err == nil && info.IsDir() {
		sub, err := fs.Sub(opts.Assets, "dist")
		if err != nil {
			return nil, fmt.Errorf("gouri: sub dist/: %w", err)
		}
		return sub, nil
	}
	return opts.Assets, nil
}

func resolvePolicy(opts Options, cfg core.Config) (*ipc.IPCPolicy, error) {
	dir := strings.TrimSpace(opts.CapabilitiesDir)
	if dir == "" {
		dir = "capabilities"
	}
	capFS := opts.Capabilities
	if capFS == nil && opts.Assets != nil {
		if info, err := fs.Stat(opts.Assets, dir); err == nil && info.IsDir() {
			capFS = opts.Assets
		}
	}
	if capFS != nil {
		policy, err := ipc.LoadCapabilities(capFS, dir, cfg.App.Security)
		if err != nil {
			return nil, fmt.Errorf("gouri: load capabilities: %w", err)
		}
		return policy, nil
	}
	return nil, nil
}

func isTruthyEnv(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// MarshalJSONLine encodes v to a single JSON line.
func marshalJSONLine(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

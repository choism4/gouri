// Package plugin implements Gouri's built-in native plugins (dialog, clipboard, fs,
// shell, process, app, path, window) with Tauri-compatible IPC command names and Zero-Cgo macOS implementations.
package plugin

import (
	"fmt"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// Structured deterministic error code prefixes aligned with pkg/ipc.
const (
	ErrCodeInvalidArgs      = ipc.ErrCodeInvalidArgs
	ErrCodeNotFound         = ipc.ErrCodeNotFound
	ErrCodePermissionDenied = "ERR_PERMISSION_DENIED"
	ErrCodeUnsupported      = "ERR_UNSUPPORTED"
	ErrCodeInternal         = ipc.ErrCodeInternal
)

// Plugin represents a Gouri plugin capable of registering IPC command handlers on an App.
type Plugin interface {
	Name() string
	Register(app core.App) error
}

// RouterPlugin is an optional extension of Plugin for direct registration on an *ipc.Router.
type RouterPlugin interface {
	Plugin
	RegisterOnRouter(r *ipc.Router) error
}

// CommandBinder is the minimal registration interface satisfied by both core.App and *ipc.Router.
type CommandBinder interface {
	Bind(command string, handler core.InvokeHandler)
}

type config struct {
	allowedDirs      []string
	baseDirResolver  BaseDirResolver
	dialogBackend    DialogBackend
	clipboardBackend ClipboardBackend
	shellBackend     ShellBackend
	processBackend   ProcessBackend
	appConfig        core.Config
	hasAppConfig     bool
	resourceDir      string
	windowController WindowController
}

// Option configures built-in plugins created via BuiltinPlugins, RegisterAll, or RegisterAllOnRouter.
type Option func(*config)

// WithAllowedDirs restricts filesystem plugin operations to the given root directories.
func WithAllowedDirs(dirs ...string) Option {
	return func(c *config) {
		for _, dir := range dirs {
			if dir != "" {
				c.allowedDirs = append(c.allowedDirs, dir)
			}
		}
	}
}

// WithBaseDirResolver overrides how BaseDirectory values are mapped to filesystem paths.
func WithBaseDirResolver(resolver BaseDirResolver) Option {
	return func(c *config) {
		if resolver != nil {
			c.baseDirResolver = resolver
		}
	}
}

// WithDialogBackend injects a custom DialogBackend (useful for testing without UI modals).
func WithDialogBackend(backend DialogBackend) Option {
	return func(c *config) {
		if backend != nil {
			c.dialogBackend = backend
		}
	}
}

// WithClipboardBackend injects a custom ClipboardBackend (useful for unit testing).
func WithClipboardBackend(backend ClipboardBackend) Option {
	return func(c *config) {
		if backend != nil {
			c.clipboardBackend = backend
		}
	}
}

// WithShellBackend injects a custom ShellBackend (useful for unit testing).
func WithShellBackend(backend ShellBackend) Option {
	return func(c *config) {
		if backend != nil {
			c.shellBackend = backend
		}
	}
}

// WithProcessBackend injects a custom ProcessBackend (useful for safe exit/relaunch testing).
func WithProcessBackend(backend ProcessBackend) Option {
	return func(c *config) {
		if backend != nil {
			c.processBackend = backend
		}
	}
}

// WithAppConfig configures application metadata (name, version, identifier) for app and path plugins.
func WithAppConfig(cfg core.Config) Option {
	return func(c *config) {
		c.appConfig = cfg
		c.hasAppConfig = true
	}
}

// WithResourceDir overrides the base directory used by plugin:path|resolve_resource.
func WithResourceDir(dir string) Option {
	return func(c *config) {
		if dir != "" {
			c.resourceDir = dir
		}
	}
}

// WithWindowController injects a WindowController (e.g., *darwin.App) for plugin:window|* commands.
func WithWindowController(ctrl WindowController) Option {
	return func(c *config) {
		if ctrl != nil {
			c.windowController = ctrl
		}
	}
}

func buildConfig(opts []Option) config {
	var cfg config
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

// BuiltinPlugins constructs all 9 core built-in plugins (dialog, clipboard, fs, shell, process, app, path, window, os).
func BuiltinPlugins(opts ...Option) []Plugin {
	cfg := buildConfig(opts)

	var dialogOpts []DialogOption
	if cfg.dialogBackend != nil {
		dialogOpts = append(dialogOpts, WithDialogPluginBackend(cfg.dialogBackend))
	}

	var clipboardOpts []ClipboardOption
	if cfg.clipboardBackend != nil {
		clipboardOpts = append(clipboardOpts, WithClipboardPluginBackend(cfg.clipboardBackend))
	}

	var fsOpts []FSOption
	if len(cfg.allowedDirs) > 0 {
		fsOpts = append(fsOpts, WithFSAllowedDirs(cfg.allowedDirs...))
	}
	if cfg.baseDirResolver != nil {
		fsOpts = append(fsOpts, WithFSBaseDirResolver(cfg.baseDirResolver))
	}

	var shellOpts []ShellOption
	if cfg.shellBackend != nil {
		shellOpts = append(shellOpts, WithShellPluginBackend(cfg.shellBackend))
	}

	var processOpts []ProcessOption
	if cfg.processBackend != nil {
		processOpts = append(processOpts, WithProcessPluginBackend(cfg.processBackend))
	}

	var appOpts []AppOption
	if cfg.hasAppConfig {
		appOpts = append(appOpts, WithAppPluginConfig(cfg.appConfig))
	}

	var pathOpts []PathOption
	if cfg.resourceDir != "" {
		pathOpts = append(pathOpts, WithPathResourceDir(cfg.resourceDir))
	}
	if cfg.hasAppConfig && cfg.appConfig.Identifier != "" {
		pathOpts = append(pathOpts, WithPathAppIdentifier(cfg.appConfig.Identifier))
	}

	var windowOpts []WindowOption
	if cfg.windowController != nil {
		windowOpts = append(windowOpts, WithWindowPluginController(cfg.windowController))
	}

	return []Plugin{
		NewDialogPlugin(dialogOpts...),
		NewClipboardPlugin(clipboardOpts...),
		NewFSPlugin(fsOpts...),
		NewShellPlugin(shellOpts...),
		NewProcessPlugin(processOpts...),
		NewAppPlugin(appOpts...),
		NewPathPlugin(pathOpts...),
		NewWindowPlugin(windowOpts...),
		NewOSPlugin(),
	}
}

// RegisterAll registers all built-in plugins on app.
func RegisterAll(app core.App, opts ...Option) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	for _, p := range BuiltinPlugins(opts...) {
		if err := p.Register(app); err != nil {
			return fmt.Errorf("register plugin %q: %w", p.Name(), err)
		}
	}
	return nil
}

// RegisterAllOnRouter registers all built-in plugins on an *ipc.Router.
func RegisterAllOnRouter(r *ipc.Router, opts ...Option) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	for _, p := range BuiltinPlugins(opts...) {
		if err := RegisterOnRouter(r, p); err != nil {
			return fmt.Errorf("register plugin %q: %w", p.Name(), err)
		}
	}
	return nil
}

// RegisterOnRouter registers a single Plugin onto an *ipc.Router.
func RegisterOnRouter(r *ipc.Router, p Plugin) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	if p == nil {
		return codedErr(ErrCodeInvalidArgs, "plugin must not be nil")
	}
	if rp, ok := p.(RouterPlugin); ok {
		return rp.RegisterOnRouter(r)
	}
	return p.Register(&routerAppAdapter{router: r})
}

type routerAppAdapter struct {
	router *ipc.Router
}

func (a *routerAppAdapter) Configure(core.Config) error { return nil }
func (a *routerAppAdapter) Bind(command string, handler core.InvokeHandler) {
	a.router.Bind(command, handler)
}
func (a *routerAppAdapter) BindStruct(receiver any) error {
	return a.router.BindStruct(receiver)
}
func (a *routerAppAdapter) Emit(string, any) error {
	return codedErr(ErrCodeUnsupported, "Emit is not supported on standalone ipc.Router")
}
func (a *routerAppAdapter) CreateWindow(core.WindowOptions) (core.Window, error) {
	return nil, codedErr(ErrCodeUnsupported, "CreateWindow is not supported on standalone ipc.Router")
}
func (a *routerAppAdapter) Run() error {
	return codedErr(ErrCodeUnsupported, "Run is not supported on standalone ipc.Router")
}
func (a *routerAppAdapter) Quit() {}

func codedErr(code, msg string) error {
	return fmt.Errorf("%s: %s", code, msg)
}

func codedErrf(code, format string, args ...any) error {
	return fmt.Errorf("%s: %s", code, fmt.Sprintf(format, args...))
}

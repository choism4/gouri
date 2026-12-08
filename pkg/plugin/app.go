package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// AppPluginName is the identifier of the built-in app metadata plugin.
	AppPluginName = "app"
	// CmdAppVersion is the IPC command name for querying the application version.
	CmdAppVersion = "plugin:app|version"
	// CmdAppName is the IPC command name for querying the application product name.
	CmdAppName = "plugin:app|name"
	// CmdAppIdentifier is getIdentifier: the configured bundle identifier.
	CmdAppIdentifier = "plugin:app|identifier"
	// CmdAppShow is show(): unhide the application (macOS).
	CmdAppShow = "plugin:app|app_show"
	// CmdAppHide is hide(): hide the application (macOS).
	CmdAppHide = "plugin:app|app_hide"
	// CmdAppSetDockVisibility is setDockVisibility({visible}) (macOS).
	CmdAppSetDockVisibility = "plugin:app|set_dock_visibility"
	// CmdAppSupportsMultipleWindows is supportsMultipleWindows().
	CmdAppSupportsMultipleWindows = "plugin:app|supports_multiple_windows"
	// CmdAppExit is exit({code}).
	CmdAppExit = "plugin:app|exit"

	defaultAppName = "Gouri"
)

// AppOption configures an AppPlugin instance.
type AppOption func(*AppPlugin)

// WithAppPluginConfig sets the core.Config used for plugin:app|version and plugin:app|name.
func WithAppPluginConfig(cfg core.Config) AppOption {
	return func(p *AppPlugin) {
		p.cfg = cfg
	}
}

// WithAppPluginController sets the runtime used for show, hide and dock
// visibility; it is checked for AppVisibilityController and
// AppDockController.
func WithAppPluginController(ctrl any) AppOption {
	return func(p *AppPlugin) {
		p.controller = ctrl
	}
}

// WithAppPluginProcessBackend sets the backend exit() uses (the same one
// plugin:process|exit uses).
func WithAppPluginProcessBackend(backend ProcessBackend) AppOption {
	return func(p *AppPlugin) {
		if backend != nil {
			p.process = backend
		}
	}
}

// AppVisibilityController shows and hides the whole application
// (@tauri-apps/api/app show and hide).
type AppVisibilityController interface {
	ShowApp() error
	HideApp() error
}

// AppDockController sets whether the application has a Dock icon
// (@tauri-apps/api/app setDockVisibility).
type AppDockController interface {
	SetDockVisibility(visible bool) error
}

// AppPlugin exposes application commands over Gouri IPC.
type AppPlugin struct {
	cfg        core.Config
	controller any
	process    ProcessBackend
}

// NewAppPlugin creates an AppPlugin configured with opts.
func NewAppPlugin(opts ...AppOption) *AppPlugin {
	p := &AppPlugin{process: &defaultProcessBackend{}}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns the plugin identifier ("app").
func (p *AppPlugin) Name() string {
	return AppPluginName
}

// Register binds plugin:app|version and plugin:app|name onto app.
func (p *AppPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds plugin:app|version and plugin:app|name onto r.
func (p *AppPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *AppPlugin) registerOn(b CommandBinder) error {
	b.Bind(CmdAppVersion, p.handleVersion)
	b.Bind(CmdAppName, p.handleName)
	b.Bind(CmdAppIdentifier, p.handleIdentifier)
	b.Bind(CmdAppShow, p.handleShow)
	b.Bind(CmdAppHide, p.handleHide)
	b.Bind(CmdAppSetDockVisibility, p.handleSetDockVisibility)
	b.Bind(CmdAppSupportsMultipleWindows, p.handleSupportsMultipleWindows)
	b.Bind(CmdAppExit, p.handleExit)
	return nil
}

func (p *AppPlugin) handleIdentifier(_ context.Context, _ json.RawMessage) (any, error) {
	if id := strings.TrimSpace(p.cfg.Identifier); id != "" {
		return id, nil
	}
	return nil, codedErr(ErrCodeInternal, "app identifier is not configured")
}

// appErr maps a backend error: platform gaps are ERR_UNSUPPORTED.
func appErr(op string, err error) error {
	if errors.Is(err, errors.ErrUnsupported) {
		return codedErrf(ErrCodeUnsupported, "app %s: %v", op, err)
	}
	return codedErrf(ErrCodeInternal, "app %s: %v", op, err)
}

func (p *AppPlugin) visibility(op string) (AppVisibilityController, error) {
	ctrl, ok := p.controller.(AppVisibilityController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "app runtime does not support "+op)
	}
	return ctrl, nil
}

func (p *AppPlugin) handleShow(_ context.Context, _ json.RawMessage) (any, error) {
	ctrl, err := p.visibility("app_show")
	if err != nil {
		return nil, err
	}
	if err := ctrl.ShowApp(); err != nil {
		return nil, appErr("app_show", err)
	}
	return nil, nil
}

func (p *AppPlugin) handleHide(_ context.Context, _ json.RawMessage) (any, error) {
	ctrl, err := p.visibility("app_hide")
	if err != nil {
		return nil, err
	}
	if err := ctrl.HideApp(); err != nil {
		return nil, appErr("app_hide", err)
	}
	return nil, nil
}

func (p *AppPlugin) handleSetDockVisibility(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Visible *bool `json:"visible"`
	}
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "app set_dock_visibility options: %v", err)
	}
	if args.Visible == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "app set_dock_visibility requires a boolean \"visible\"")
	}
	ctrl, ok := p.controller.(AppDockController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "app runtime does not support set_dock_visibility")
	}
	if err := ctrl.SetDockVisibility(*args.Visible); err != nil {
		return nil, appErr("set_dock_visibility", err)
	}
	return nil, nil
}

// handleSupportsMultipleWindows is true on every desktop platform (Tauri
// returns false only on iOS and Android).
func (p *AppPlugin) handleSupportsMultipleWindows(_ context.Context, _ json.RawMessage) (any, error) {
	return true, nil
}

// handleExit is exit({code}): the process exits with code, as
// plugin:process|exit does.
func (p *AppPlugin) handleExit(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Code int `json:"code"`
	}
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "app exit options: %v", err)
	}
	if err := p.process.Exit(ctx, args.Code); err != nil {
		return nil, appErr("exit", err)
	}
	return nil, nil
}

func (p *AppPlugin) handleVersion(_ context.Context, _ json.RawMessage) (any, error) {
	if v := strings.TrimSpace(p.cfg.Version); v != "" {
		return v, nil
	}
	return core.DefaultVersion, nil
}

func (p *AppPlugin) handleName(_ context.Context, _ json.RawMessage) (any, error) {
	if n := strings.TrimSpace(p.cfg.ProductName); n != "" {
		return n, nil
	}
	return defaultAppName, nil
}

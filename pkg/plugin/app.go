package plugin

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/choism4/gouri/internal/portcommand"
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

// AppPlugin exposes application metadata commands over Gouri IPC.
type AppPlugin struct {
	cfg core.Config
}

// NewAppPlugin creates an AppPlugin configured with opts.
func NewAppPlugin(opts ...AppOption) *AppPlugin {
	p := &AppPlugin{}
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
	b = portcommand.Plugin{To: b}
	b.Bind(CmdAppVersion, p.handleVersion)
	b.Bind(CmdAppName, p.handleName)
	return nil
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

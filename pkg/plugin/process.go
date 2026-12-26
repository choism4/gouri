package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/executable"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// ProcessPluginName is the identifier of the built-in process plugin.
	ProcessPluginName = "process"
	// CmdProcessExit is the IPC command name for exiting the application process.
	CmdProcessExit = "plugin:process|exit"
	// CmdProcessRelaunch is the IPC command name for relaunching the application process.
	CmdProcessRelaunch = "plugin:process|relaunch"
)

// ProcessExitOptions configures plugin:process|exit.
type ProcessExitOptions struct {
	Code int `json:"code,omitempty"`
}

// ProcessBackend abstracts process termination and relaunch for safe testing.
type ProcessBackend interface {
	Exit(ctx context.Context, code int) error
	Relaunch(ctx context.Context) error
}

// ProcessOption configures a ProcessPlugin instance.
type ProcessOption func(*ProcessPlugin)

// WithProcessPluginBackend sets a custom ProcessBackend on a ProcessPlugin.
func WithProcessPluginBackend(backend ProcessBackend) ProcessOption {
	return func(p *ProcessPlugin) {
		if backend != nil {
			p.backend = backend
		}
	}
}

// ProcessPlugin exposes process exit and relaunch commands over Gouri IPC.
type ProcessPlugin struct {
	backend ProcessBackend
}

// NewProcessPlugin creates a ProcessPlugin using the OS process backend by default.
func NewProcessPlugin(opts ...ProcessOption) *ProcessPlugin {
	p := &ProcessPlugin{
		backend: &defaultProcessBackend{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns the plugin identifier ("process").
func (p *ProcessPlugin) Name() string {
	return ProcessPluginName
}

// Register binds the exit, relaunch and restart commands onto app.
func (p *ProcessPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds the exit, relaunch and restart commands onto r.
func (p *ProcessPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *ProcessPlugin) registerOn(b CommandBinder) error {
	b = portcommand.Plugin{To: b}
	if p.backend == nil {
		return codedErr(ErrCodeInternal, "process backend is nil")
	}
	b.Bind(CmdProcessExit, p.handleExit)
	b.Bind(CmdProcessRelaunch, p.handleRelaunch)
	b.Bind("plugin:process|restart", p.handleRelaunch)
	return nil
}

func (p *ProcessPlugin) handleExit(ctx context.Context, payload json.RawMessage) (any, error) {
	var opts ProcessExitOptions
	if err := unmarshalOptionalJSON(payload, &opts); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "process exit options: %v", err)
	}
	if err := p.backend.Exit(ctx, opts.Code); err != nil {
		return nil, err
	}
	return nil, nil
}

func (p *ProcessPlugin) handleRelaunch(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "process relaunch options: %v", err)
		}
	}
	if err := p.backend.Relaunch(ctx); err != nil {
		return nil, err
	}
	return nil, nil
}

type defaultProcessBackend struct{}

func (b *defaultProcessBackend) Exit(_ context.Context, code int) error {
	if svc := desktopowner.ProcessService(); svc != nil {
		return svc.Exit(code)
	}
	os.Exit(code)
	return nil
}

func (b *defaultProcessBackend) Relaunch(_ context.Context) error {
	if svc := desktopowner.ProcessService(); svc != nil {
		return svc.Restart()
	}
	exe, err := executable.Path()
	if err != nil {
		return codedErrf(ErrCodeInternal, "resolve executable: %v", err)
	}
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return codedErrf(ErrCodeInternal, "relaunch %q: %v", exe, err)
	}
	os.Exit(0)
	return nil
}

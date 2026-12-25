package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/tauripluginshell"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// ShellPluginName is the identifier of the built-in shell plugin.
	ShellPluginName = "shell"
	// CmdShellOpen is the IPC command name for opening a URL or filesystem path.
	CmdShellOpen = "plugin:shell|open"
)

// ShellOpenOptions configures plugin:shell|open.
type ShellOpenOptions struct {
	Path     string `json:"path"`
	OpenWith string `json:"openWith,omitempty"`
}

// ShellBackend abstracts OS-level URL/file opening for testing and platform isolation.
type ShellBackend interface {
	Open(ctx context.Context, path, openWith string) error
}

// ShellOption configures a ShellPlugin instance.
type ShellOption func(*ShellPlugin)

// WithShellPluginBackend sets a custom ShellBackend on a ShellPlugin.
func WithShellPluginBackend(backend ShellBackend) ShellOption {
	return func(p *ShellPlugin) {
		if backend != nil {
			p.backend = backend
		}
	}
}

// WithShellPluginAllowFileScheme controls whether plugin:shell|open accepts file:// URLs.
// Default is false for strict scheme safety.
func WithShellPluginAllowFileScheme(allow bool) ShellOption {
	return func(p *ShellPlugin) {
		p.allowFileScheme = allow
	}
}

// ShellPlugin exposes safe OS open commands over Gouri IPC.
type ShellPlugin struct {
	backend         ShellBackend
	allowFileScheme bool
}

// NewShellPlugin creates a ShellPlugin using the platform native backend by default.
func NewShellPlugin(opts ...ShellOption) *ShellPlugin {
	p := &ShellPlugin{
		backend: newDefaultShellBackend(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns the plugin identifier ("shell").
func (p *ShellPlugin) Name() string {
	return ShellPluginName
}

// Register binds plugin:shell|open onto app.
func (p *ShellPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds plugin:shell|open onto r.
func (p *ShellPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *ShellPlugin) registerOn(b CommandBinder) error {
	b = portcommand.Plugin{To: b}
	if p.backend == nil {
		return codedErr(ErrCodeInternal, "shell backend is nil")
	}
	b.Bind(CmdShellOpen, p.handleOpen)
	return nil
}

// Same default as tauri-plugin-shell's open_scope.
var shellOpenURL = regexp.MustCompile(`^((mailto:\w+)|(tel:\w+)|(https?://\w+)).+`)

func (p *ShellPlugin) handleOpen(ctx context.Context, payload json.RawMessage) (any, error) {
	opts, err := decodeShellOpenPayload(payload)
	if err != nil {
		return nil, err
	}
	if err := validateShellOpenArgs(opts.Path, opts.OpenWith, p.allowFileScheme); err != nil {
		return nil, err
	}
	if _, scoped := ipc.CommandScopeFromContext(ctx); scoped {
		if !shellOpenURL.MatchString(opts.Path) {
			u, err := url.Parse(opts.Path)
			if !p.allowFileScheme || err != nil || u.Scheme != "file" {
				return nil, codedErr(ErrCodePermissionDenied, "shell open target outside the allowed scope")
			}
		}
		if opts.OpenWith != "" {
			program, err := tauripluginshell.ParseProgram(opts.OpenWith)
			if err != nil {
				return nil, codedErr(ErrCodePermissionDenied, err.Error())
			}
			opts.OpenWith = string(program)
			if program == tauripluginshell.ProgramChrome {
				opts.OpenWith = "google-chrome"
				if runtime.GOOS == "darwin" {
					opts.OpenWith = "Google Chrome"
				}
			}
		}
	}
	if err := p.backend.Open(ctx, opts.Path, opts.OpenWith); err != nil {
		return nil, err
	}
	return nil, nil
}

func decodeShellOpenPayload(payload json.RawMessage) (ShellOpenOptions, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ShellOpenOptions{}, codedErr(ErrCodeInvalidArgs, "shell open requires \"path\"")
	}
	if trimmed[0] == '"' {
		var pathStr string
		if err := json.Unmarshal(trimmed, &pathStr); err != nil {
			return ShellOpenOptions{}, codedErrf(ErrCodeInvalidArgs, "shell open path string: %v", err)
		}
		return ShellOpenOptions{Path: pathStr}, nil
	}
	var opts struct {
		ShellOpenOptions
		With *string `json:"with"`
	}
	if err := json.Unmarshal(trimmed, &opts); err != nil {
		return ShellOpenOptions{}, codedErrf(ErrCodeInvalidArgs, "shell open payload: %v", err)
	}
	if opts.With != nil {
		opts.OpenWith = *opts.With
	}
	return opts.ShellOpenOptions, nil
}

func validateShellOpenArgs(path, openWith string, allowFileScheme ...bool) error {
	allowFile := len(allowFileScheme) > 0 && allowFileScheme[0]
	if strings.TrimSpace(path) == "" {
		return codedErr(ErrCodeInvalidArgs, "shell open requires non-empty \"path\"")
	}
	if containsControlOrNul(path) {
		return codedErr(ErrCodeInvalidArgs, "shell open path contains forbidden control characters")
	}
	if strings.HasPrefix(strings.TrimSpace(path), "-") {
		return codedErr(ErrCodeInvalidArgs, "shell open path must not start with '-'")
	}

	if openWith != "" {
		if containsControlOrNul(openWith) {
			return codedErr(ErrCodeInvalidArgs, "shell open openWith contains forbidden control characters")
		}
		if strings.HasPrefix(strings.TrimSpace(openWith), "-") {
			return codedErr(ErrCodeInvalidArgs, "shell open openWith must not start with '-'")
		}
	}

	if u, err := url.Parse(path); err == nil && u.Scheme != "" && len(u.Scheme) > 1 {
		switch strings.ToLower(u.Scheme) {
		case "http", "https":
			if strings.TrimSpace(u.Host) == "" {
				return codedErrf(ErrCodeInvalidArgs, "shell open URL %q requires host", path)
			}
		case "mailto", "tel":
			if strings.TrimSpace(u.Opaque) == "" && strings.TrimSpace(u.Path) == "" {
				return codedErrf(ErrCodeInvalidArgs, "shell open URL %q requires target", path)
			}
		case "file":
			if !allowFile {
				return codedErrf(ErrCodeInvalidArgs, "shell open rejected %q: file:// scheme is disabled by default", path)
			}
		default:
			return codedErrf(ErrCodeInvalidArgs, "shell open rejected unsupported URL scheme %q", u.Scheme)
		}
	}

	return nil
}

func containsControlOrNul(s string) bool {
	return strings.ContainsAny(s, "\x00\r\n")
}

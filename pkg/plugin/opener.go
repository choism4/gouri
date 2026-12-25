package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// OpenerPluginName is the identifier of the built-in opener plugin.
	OpenerPluginName = "opener"
	// CmdOpenerOpenURL opens an external URL (http/https/mailto by default).
	CmdOpenerOpenURL = "plugin:opener|open_url"
	// CmdOpenerOpenPath opens a local file or directory path with the default or specified application.
	CmdOpenerOpenPath = "plugin:opener|open_path"
	// CmdOpenerRevealItemInDir reveals a file or folder in the platform file manager.
	CmdOpenerRevealItemInDir = "plugin:opener|reveal_item_in_dir"
)

// OpenerBackend abstracts OS-level URL/path opening and file-manager reveal.
type OpenerBackend interface {
	OpenURL(ctx context.Context, targetURL, openWith string) error
	OpenPath(ctx context.Context, path, openWith string) error
	RevealItemInDir(ctx context.Context, path string) error
}

// OpenerOption configures an OpenerPlugin instance.
type OpenerOption func(*OpenerPlugin)

// WithOpenerPluginBackend injects a custom OpenerBackend (primarily for testing).
func WithOpenerPluginBackend(backend OpenerBackend) OpenerOption {
	return func(p *OpenerPlugin) {
		if backend != nil {
			p.backend = backend
		}
	}
}

// WithOpenerPluginAllowedSchemes permits additional URL schemes (e.g. custom app schemes)
// for plugin:opener|open_url beyond the default safe set ("http", "https", "mailto").
func WithOpenerPluginAllowedSchemes(schemes ...string) OpenerOption {
	return func(p *OpenerPlugin) {
		for _, s := range schemes {
			norm := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ":"))
			if norm != "" {
				p.allowedSchemes[norm] = true
			}
		}
	}
}

// WithOpenerPluginBaseDirResolver sets how "$APPDATA"-style variables in
// capability path scopes are resolved (defaults to Tauri semantics without an
// app identifier).
func WithOpenerPluginBaseDirResolver(resolver BaseDirResolver) OpenerOption {
	return func(p *OpenerPlugin) {
		p.baseDirResolver = resolver
	}
}

// WithOpenerPluginAllowFileScheme controls whether file:// URLs are accepted by
// plugin:opener|open_url. Default is false for strict scheme safety.
func WithOpenerPluginAllowFileScheme(allow bool) OpenerOption {
	return func(p *OpenerPlugin) {
		p.allowFileScheme = allow
	}
}

// WithOpenerPluginAllowedDirs optionally restricts plugin:opener|open_path and
// plugin:opener|reveal_item_in_dir to targets within the specified directories.
func WithOpenerPluginAllowedDirs(dirs ...string) OpenerOption {
	return func(p *OpenerPlugin) {
		for _, d := range dirs {
			if clean := cleanAbsDir(d); clean != "" {
				p.allowedDirs = append(p.allowedDirs, clean)
			}
		}
	}
}

// OpenerPlugin exposes Tauri v2 @tauri-apps/plugin-opener compatible commands over IPC.
type OpenerPlugin struct {
	backend         OpenerBackend
	allowedSchemes  map[string]bool
	allowFileScheme bool
	baseDirResolver BaseDirResolver
	allowedDirs     []string
}

// NewOpenerPlugin constructs an OpenerPlugin with strict default scheme validation.
func NewOpenerPlugin(opts ...OpenerOption) *OpenerPlugin {
	p := &OpenerPlugin{
		backend: newDefaultOpenerBackend(),
		allowedSchemes: map[string]bool{
			"http":   true,
			"https":  true,
			"mailto": true,
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns the plugin identifier ("opener").
func (p *OpenerPlugin) Name() string {
	return OpenerPluginName
}

// Register binds plugin:opener|* commands onto app.
func (p *OpenerPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds plugin:opener|* commands onto r.
func (p *OpenerPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *OpenerPlugin) registerOn(b CommandBinder) error {
	b = portcommand.Plugin{To: b}
	if p.backend == nil {
		return codedErr(ErrCodeInternal, "opener backend is nil")
	}
	b.Bind(CmdOpenerOpenURL, p.handleOpenURL)
	b.Bind(CmdOpenerOpenPath, p.handleOpenPath)
	b.Bind(CmdOpenerRevealItemInDir, p.handleRevealItemInDir)
	return nil
}

type openerURLArgs struct {
	URL      string `json:"url"`
	With     string `json:"with"`
	OpenWith string `json:"openWith"`
}

type openerPathArgs struct {
	Path     string `json:"path"`
	With     string `json:"with"`
	OpenWith string `json:"openWith"`
}

type openerRevealArgs struct {
	Path  string   `json:"path"`
	Paths []string `json:"paths"`
}

func (p *OpenerPlugin) handleOpenURL(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "opener open_url requires \"url\"")
	}
	var args openerURLArgs
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &args.URL); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "opener open_url url: %v", err)
		}
	} else if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "opener open_url payload: %v", err)
	}
	openWith := firstNonEmptyOpener(args.OpenWith, args.With)
	if err := p.validateURL(args.URL, openWith); err != nil {
		return nil, err
	}
	if err := enforceOpenerURLScope(ctx, args.URL, openWith); err != nil {
		return nil, err
	}
	if err := p.backend.OpenURL(ctx, args.URL, openWith); err != nil {
		return nil, err
	}
	return nil, nil
}

func (p *OpenerPlugin) handleOpenPath(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "opener open_path requires \"path\"")
	}
	var args openerPathArgs
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &args.Path); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "opener open_path path: %v", err)
		}
	} else if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "opener open_path payload: %v", err)
	}
	openWith := firstNonEmptyOpener(args.OpenWith, args.With)
	cleanPath, err := p.validatePath(ctx, args.Path, openWith)
	if err != nil {
		return nil, err
	}
	if err := enforceOpenerPathScope(ctx, p.baseDirResolver, strings.TrimSpace(args.Path), cleanPath, openWith); err != nil {
		return nil, err
	}
	if err := p.backend.OpenPath(ctx, cleanPath, openWith); err != nil {
		return nil, err
	}
	return nil, nil
}

func (p *OpenerPlugin) handleRevealItemInDir(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "opener reveal_item_in_dir requires \"path\"")
	}
	var targets []string
	switch trimmed[0] {
	case '"':
		var single string
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "opener reveal_item_in_dir path: %v", err)
		}
		targets = []string{single}
	case '[':
		if err := json.Unmarshal(trimmed, &targets); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "opener reveal_item_in_dir paths: %v", err)
		}
	default:
		var args openerRevealArgs
		if err := json.Unmarshal(trimmed, &args); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "opener reveal_item_in_dir payload: %v", err)
		}
		if len(args.Paths) > 0 {
			targets = args.Paths
		} else if args.Path != "" {
			targets = []string{args.Path}
		}
	}
	if len(targets) == 0 {
		return nil, codedErr(ErrCodeInvalidArgs, "opener reveal_item_in_dir requires at least one path")
	}
	cleaned := make([]string, 0, len(targets))
	for _, raw := range targets {
		c, err := p.validatePath(ctx, raw, "")
		if err != nil {
			return nil, err
		}
		cleaned = append(cleaned, c)
	}
	for _, target := range cleaned {
		if err := p.backend.RevealItemInDir(ctx, target); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (p *OpenerPlugin) validateURL(rawURL, openWith string) error {
	if err := validateCommonOpenerTokens(rawURL, openWith, "open_url"); err != nil {
		return err
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme == "" {
		return codedErrf(ErrCodeInvalidArgs, "opener open_url requires a valid URL with scheme, got %q", rawURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "file" {
		if !p.allowFileScheme {
			return codedErrf(ErrCodeInvalidArgs, "opener open_url rejected %q: file:// scheme is disabled by default", rawURL)
		}
		return nil
	}
	if !p.allowedSchemes[scheme] {
		return codedErrf(ErrCodeInvalidArgs, "opener open_url rejected unsupported scheme %q", u.Scheme)
	}
	switch scheme {
	case "http", "https":
		if strings.TrimSpace(u.Host) == "" {
			return codedErrf(ErrCodeInvalidArgs, "opener open_url %q requires host", rawURL)
		}
	case "mailto":
		if strings.TrimSpace(u.Opaque) == "" && strings.TrimSpace(u.Path) == "" {
			return codedErrf(ErrCodeInvalidArgs, "opener open_url %q requires recipient", rawURL)
		}
	}
	return nil
}

func (p *OpenerPlugin) validatePath(ctx context.Context, rawPath, openWith string) (string, error) {
	if err := validateCommonOpenerTokens(rawPath, openWith, "path"); err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(rawPath)
	if u, err := url.Parse(trimmed); err == nil && u.Scheme != "" && len(u.Scheme) > 1 {
		return "", codedErrf(ErrCodeInvalidArgs, "opener path commands expect filesystem paths, not URL scheme %q (use openUrl)", u.Scheme)
	}
	clean := filepath.Clean(trimmed)
	_, scoped := ipc.CommandScopeFromContext(ctx)
	if len(p.allowedDirs) > 0 || scoped {
		if !validFSPath(trimmed) {
			return "", codedErr(ErrCodeInvalidArgs, "invalid path")
		}
		abs, err := filepath.Abs(clean)
		if err != nil {
			return "", codedErrf(ErrCodeInvalidArgs, "opener resolve path %q: %v", rawPath, err)
		}
		clean, err = resolvePathWithSymlinks(abs)
		if err != nil {
			return "", codedErrf(ErrCodeInvalidArgs, "resolve path %q: %v", rawPath, err)
		}
		allowed := len(p.allowedDirs) == 0
		for _, root := range p.allowedDirs {
			if isPathWithinRoot(clean, root) {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", codedErrf(ErrCodePermissionDenied, "opener path %q is outside configured allowed directories", rawPath)
		}
	}
	return clean, nil
}

func validateCommonOpenerTokens(target, openWith, op string) error {
	if strings.TrimSpace(target) == "" {
		return codedErrf(ErrCodeInvalidArgs, "opener %s requires non-empty target", op)
	}
	if containsControlOrNul(target) {
		return codedErrf(ErrCodeInvalidArgs, "opener %s target contains forbidden control characters", op)
	}
	if strings.HasPrefix(strings.TrimSpace(target), "-") {
		return codedErrf(ErrCodeInvalidArgs, "opener %s target must not start with '-'", op)
	}
	if openWith != "" {
		if containsControlOrNul(openWith) {
			return codedErrf(ErrCodeInvalidArgs, "opener %s openWith contains forbidden control characters", op)
		}
		if strings.HasPrefix(strings.TrimSpace(openWith), "-") {
			return codedErrf(ErrCodeInvalidArgs, "opener %s openWith must not start with '-'", op)
		}
	}
	return nil
}

func cleanAbsDir(dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return ""
	}
	if resolved, evalErr := resolvePathWithSymlinks(abs); evalErr == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(abs)
}

func firstNonEmptyOpener(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

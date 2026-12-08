package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// PathPluginName is the identifier of the built-in path plugin.
	PathPluginName = "path"
	// CmdPathHomeDir is the IPC command name for resolving the user's home directory.
	CmdPathHomeDir = "plugin:path|home_dir"
	// CmdPathTempDir is the IPC command name for resolving the OS temporary directory.
	CmdPathTempDir = "plugin:path|temp_dir"
	// CmdPathVideoDir is the IPC command name for resolving the user's video/movies directory.
	CmdPathVideoDir = "plugin:path|video_dir"
	// CmdPathAppDataDir is the IPC command name for resolving the application data directory.
	CmdPathAppDataDir = "plugin:path|app_data_dir"
	// CmdPathAppConfigDir is the IPC command name for resolving the application config directory.
	CmdPathAppConfigDir = "plugin:path|app_config_dir"
	// CmdPathAppCacheDir is the IPC command name for resolving the application cache directory.
	CmdPathAppCacheDir = "plugin:path|app_cache_dir"
	// CmdPathAppLocalDataDir is the IPC command name for resolving the application local data directory.
	CmdPathAppLocalDataDir = "plugin:path|app_local_data_dir"
	// CmdPathDesktopDir is the IPC command name for resolving the user's Desktop directory.
	CmdPathDesktopDir = "plugin:path|desktop_dir"
	// CmdPathDocumentDir is the IPC command name for resolving the user's Documents directory.
	CmdPathDocumentDir = "plugin:path|document_dir"
	// CmdPathDownloadDir is the IPC command name for resolving the user's Downloads directory.
	CmdPathDownloadDir = "plugin:path|download_dir"
	// CmdPathRuntimeDir is the IPC command name for resolving the XDG/OS runtime directory.
	CmdPathRuntimeDir = "plugin:path|runtime_dir"
	// CmdPathResolveResource is the IPC command name for resolving a bundled resource path.
	CmdPathResolveResource = "plugin:path|resolve_resource"
)

// PathOption configures a PathPlugin instance.
type PathOption func(*PathPlugin)

// WithPathResourceDir overrides the base directory used by plugin:path|resolve_resource.
func WithPathResourceDir(dir string) PathOption {
	return func(p *PathPlugin) {
		if strings.TrimSpace(dir) != "" {
			p.resourceDir = filepath.Clean(dir)
		}
	}
}

// WithPathAppIdentifier scopes app_data_dir, app_config_dir, and app_cache_dir under identifier.
func WithPathAppIdentifier(identifier string) PathOption {
	return func(p *PathPlugin) {
		p.appIdentifier = strings.TrimSpace(identifier)
	}
}

// WithPathExecutableResolver overrides os.Executable for testing resource path resolution.
func WithPathExecutableResolver(fn func() (string, error)) PathOption {
	return func(p *PathPlugin) {
		if fn != nil {
			p.executableFn = fn
		}
	}
}

// PathPlugin exposes standard OS and application directory resolution over Gouri IPC.
type PathPlugin struct {
	resourceDir   string
	appIdentifier string
	executableFn  func() (string, error)
}

// NewPathPlugin creates a PathPlugin configured with opts.
func NewPathPlugin(opts ...PathOption) *PathPlugin {
	p := &PathPlugin{
		executableFn: os.Executable,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns the plugin identifier ("path").
func (p *PathPlugin) Name() string {
	return PathPluginName
}

// Register binds all plugin:path|* commands onto app.
func (p *PathPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:path|* commands onto r.
func (p *PathPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *PathPlugin) registerOn(b CommandBinder) error {
	b.Bind(CmdPathHomeDir, p.handleHomeDir)
	b.Bind(CmdPathTempDir, p.handleTempDir)
	b.Bind(CmdPathVideoDir, p.handleVideoDir)
	b.Bind(CmdPathAppDataDir, p.handleAppDataDir)
	b.Bind(CmdPathAppConfigDir, p.handleAppConfigDir)
	b.Bind(CmdPathAppCacheDir, p.handleAppCacheDir)
	b.Bind(CmdPathAppLocalDataDir, p.handleAppLocalDataDir)
	b.Bind(CmdPathDesktopDir, p.handleDesktopDir)
	b.Bind(CmdPathDocumentDir, p.handleDocumentDir)
	b.Bind(CmdPathDownloadDir, p.handleDownloadDir)
	b.Bind(CmdPathRuntimeDir, p.handleRuntimeDir)
	b.Bind(CmdPathResolveResource, p.handleResolveResource)
	return nil
}

func (p *PathPlugin) handleHomeDir(_ context.Context, _ json.RawMessage) (any, error) {
	dir, err := os.UserHomeDir()
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "home_dir: %v", err)
	}
	return dir, nil
}

func (p *PathPlugin) handleTempDir(_ context.Context, _ json.RawMessage) (any, error) {
	return os.TempDir(), nil
}

func (p *PathPlugin) handleRuntimeDir(_ context.Context, _ json.RawMessage) (any, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); xdg != "" {
		return xdg, nil
	}
	return os.TempDir(), nil
}

func (p *PathPlugin) handleVideoDir(_ context.Context, _ json.RawMessage) (any, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "video_dir: %v", err)
	}
	sub := "Videos"
	if runtime.GOOS == "darwin" {
		sub = "Movies"
	}
	return filepath.Join(home, sub), nil
}

func (p *PathPlugin) handleAppDataDir(_ context.Context, _ json.RawMessage) (any, error) {
	return p.resolveAppDir(os.UserConfigDir, "app_data_dir")
}

func (p *PathPlugin) handleAppConfigDir(_ context.Context, _ json.RawMessage) (any, error) {
	return p.resolveAppDir(os.UserConfigDir, "app_config_dir")
}

func (p *PathPlugin) handleAppCacheDir(_ context.Context, _ json.RawMessage) (any, error) {
	return p.resolveAppDir(os.UserCacheDir, "app_cache_dir")
}

func (p *PathPlugin) handleAppLocalDataDir(_ context.Context, _ json.RawMessage) (any, error) {
	return p.resolveAppDir(os.UserConfigDir, "app_local_data_dir")
}

func (p *PathPlugin) handleDesktopDir(_ context.Context, _ json.RawMessage) (any, error) {
	return joinHomeSubdir("Desktop")
}

func (p *PathPlugin) handleDocumentDir(_ context.Context, _ json.RawMessage) (any, error) {
	return joinHomeSubdir("Documents")
}

func (p *PathPlugin) handleDownloadDir(_ context.Context, _ json.RawMessage) (any, error) {
	return joinHomeSubdir("Downloads")
}

func (p *PathPlugin) resolveAppDir(baseFn func() (string, error), name string) (string, error) {
	base, err := baseFn()
	if err != nil {
		return "", codedErrf(ErrCodeInternal, "%s: %v", name, err)
	}
	if p.appIdentifier != "" {
		return filepath.Join(base, p.appIdentifier), nil
	}
	return base, nil
}

type resolveResourceArgs struct {
	Path     string `json:"path"`
	Resource string `json:"resource,omitempty"`
}

func (p *PathPlugin) handleResolveResource(_ context.Context, payload json.RawMessage) (any, error) {
	rawPath, err := decodeResolveResourcePath(payload)
	if err != nil {
		return nil, err
	}
	if strings.ContainsRune(rawPath, '\x00') {
		return nil, codedErr(ErrCodeInvalidArgs, "resolve_resource path contains NUL byte")
	}

	resDir, err := p.resolveResourceBaseDir()
	if err != nil {
		return nil, err
	}

	trimmed := strings.TrimLeft(strings.TrimSpace(rawPath), "/\\")
	if trimmed == "" || trimmed == "." {
		return resDir, nil
	}

	cleanRel := filepath.Clean(filepath.FromSlash(trimmed))
	if cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return nil, codedErrf(ErrCodePermissionDenied, "resource path %q escapes resource directory", rawPath)
	}

	joined := filepath.Join(resDir, cleanRel)
	if !isPathWithinRoot(joined, resDir) {
		return nil, codedErrf(ErrCodePermissionDenied, "resource path %q escapes resource directory", rawPath)
	}
	return joined, nil
}

func (p *PathPlugin) resolveResourceBaseDir() (string, error) {
	if p.resourceDir != "" {
		return p.resourceDir, nil
	}
	exeFn := p.executableFn
	if exeFn == nil {
		exeFn = os.Executable
	}
	exe, err := exeFn()
	if err != nil {
		return "", codedErrf(ErrCodeInternal, "resolve executable for resource dir: %v", err)
	}
	binDir := filepath.Dir(exe)
	switch filepath.Base(binDir) {
	case "MacOS":
		return filepath.Join(filepath.Dir(binDir), "Resources"), nil
	case "Contents":
		return filepath.Join(binDir, "Resources"), nil
	default:
		return filepath.Join(binDir, "Contents", "Resources"), nil
	}
}

func decodeResolveResourcePath(payload json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return "", codedErrf(ErrCodeInvalidArgs, "resolve_resource path string: %v", err)
		}
		return s, nil
	}
	var args resolveResourceArgs
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return "", codedErrf(ErrCodeInvalidArgs, "resolve_resource payload: %v", err)
	}
	if args.Path != "" {
		return args.Path, nil
	}
	return args.Resource, nil
}

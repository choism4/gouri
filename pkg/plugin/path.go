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
	// CmdPathResolveDirectory resolves a Tauri BaseDirectory (plus an optional
	// relative path) like upstream plugin:path|resolve_directory.
	CmdPathResolveDirectory = "plugin:path|resolve_directory"
	// CmdPathResolve resolves a sequence of paths against the working directory (upstream resolve()).
	CmdPathResolve = "plugin:path|resolve"
	// CmdPathNormalize normalizes a path removing "." and ".." segments (upstream normalize()).
	CmdPathNormalize = "plugin:path|normalize"
	// CmdPathJoin joins path segments and normalizes the result (upstream join()).
	CmdPathJoin = "plugin:path|join"
	// CmdPathDirname returns the parent directory of a path (upstream dirname()).
	CmdPathDirname = "plugin:path|dirname"
	// CmdPathExtname returns the file extension without leading "." (upstream extname()).
	CmdPathExtname = "plugin:path|extname"
	// CmdPathBasename returns the final path element with optional suffix stripped (upstream basename()).
	CmdPathBasename = "plugin:path|basename"
	// CmdPathIsAbsolute reports whether a path is absolute (upstream isAbsolute()).
	CmdPathIsAbsolute = "plugin:path|is_absolute"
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

// WithPathBaseDirResolver makes plugin:path|resolve_directory use resolver,
// the same BaseDirectory resolver the fs plugin applies to baseDir options.
func WithPathBaseDirResolver(resolver BaseDirResolver) PathOption {
	return func(p *PathPlugin) {
		p.baseDirResolver = resolver
	}
}

// WithPathProductName sets the product name used for the installed Linux layout: a .deb or
// AppImage puts resources in <exe dir>/../lib/<productName>, as tauri-bundler does.
func WithPathProductName(name string) PathOption {
	return func(p *PathPlugin) {
		p.productName = strings.TrimSpace(name)
	}
}

// WithPathGOOS overrides the platform used for the default resource directory layout
// (runtime.GOOS by default): Contents/Resources inside a macOS .app, the executable's
// directory elsewhere.
func WithPathGOOS(goos string) PathOption {
	return func(p *PathPlugin) {
		if strings.TrimSpace(goos) != "" {
			p.goos = strings.TrimSpace(goos)
		}
	}
}

// PathPlugin exposes standard OS and application directory resolution over Gouri IPC.
type PathPlugin struct {
	resourceDir   string
	appIdentifier string
	productName   string
	executableFn  func() (string, error)
	// baseDirResolver, when set, resolves plugin:path|resolve_directory.
	baseDirResolver BaseDirResolver
	goos            string
}

// NewPathPlugin creates a PathPlugin configured with opts.
func NewPathPlugin(opts ...PathOption) *PathPlugin {
	p := &PathPlugin{
		executableFn: os.Executable,
		goos:         runtime.GOOS,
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
	b.Bind(CmdPathResolveDirectory, p.handleResolveDirectory)
	b.Bind(CmdPathResolve, handlePathResolve)
	b.Bind(CmdPathNormalize, handlePathNormalize)
	b.Bind(CmdPathJoin, handlePathJoin)
	b.Bind(CmdPathDirname, handlePathDirname)
	b.Bind(CmdPathExtname, handlePathExtname)
	b.Bind(CmdPathBasename, handlePathBasename)
	b.Bind(CmdPathIsAbsolute, handlePathIsAbsolute)
	return nil
}

type resolveDirectoryArgs struct {
	Directory BaseDirectory `json:"directory"`
	Path      *string       `json:"path"`
}

// handleResolveDirectory implements upstream plugin:path|resolve_directory:
// the BaseDirectory is resolved with the same resolver the fs plugin uses for
// baseDir options (Tauri's PathResolver layout, app directories under the
// app identifier), then path, when given, is joined onto it.
func (p *PathPlugin) handleResolveDirectory(_ context.Context, payload json.RawMessage) (any, error) {
	var args resolveDirectoryArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "resolve_directory payload: %v", err)
	}
	if args.Directory < BaseDirAudio || args.Directory > BaseDirTemplate {
		return nil, codedErrf(ErrCodeInvalidArgs, "resolve_directory: unknown base directory %d", args.Directory)
	}
	base, err := p.resolveBaseDirectory(args.Directory)
	if err != nil {
		return nil, err
	}
	if args.Path == nil || *args.Path == "" {
		return base, nil
	}
	if strings.ContainsRune(*args.Path, '\x00') {
		return nil, codedErr(ErrCodeInvalidArgs, "resolve_directory path contains NUL byte")
	}
	// Rust's PathBuf::join replaces the base when the joined path is absolute.
	if filepath.IsAbs(*args.Path) {
		return filepath.Clean(*args.Path), nil
	}
	return filepath.Join(base, *args.Path), nil
}

func (p *PathPlugin) resolveBaseDirectory(dir BaseDirectory) (string, error) {
	if p.baseDirResolver != nil {
		return p.baseDirResolver(dir)
	}
	resDir := ""
	if dir == BaseDirResource {
		d, err := p.resolveResourceBaseDir()
		if err != nil {
			return "", err
		}
		resDir = d
	}
	return resolveTauriBaseDir(hostBaseDirEnv(), p.appIdentifier, resDir, dir)
}

type pathResolveArgs struct {
	Paths []string `json:"paths"`
}

// handlePathResolve implements upstream plugin:path|resolve: starting at the
// current directory each path is pushed in turn (an absolute path replaces
// the result so far) and the result is normalized.
func handlePathResolve(_ context.Context, payload json.RawMessage) (any, error) {
	var args pathResolveArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "resolve payload: %v", err)
	}
	cur, err := os.Getwd()
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "resolve: current directory: %v", err)
	}
	for _, seg := range args.Paths {
		if filepath.IsAbs(seg) {
			cur = seg
		} else {
			cur = filepath.Join(cur, seg)
		}
	}
	return filepath.Clean(cur), nil
}

type pathIsAbsoluteArgs struct {
	Path string `json:"path"`
}

func handlePathIsAbsolute(_ context.Context, payload json.RawMessage) (any, error) {
	var args pathIsAbsoluteArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "is_absolute payload: %v", err)
	}
	return filepath.IsAbs(args.Path), nil
}

type pathSingleArg struct {
	Path string `json:"path"`
}

type pathBasenameArgs struct {
	Path string  `json:"path"`
	Ext  *string `json:"ext"`
}

// normalizePathNoAbs translates upstream tauri src/path/plugin.rs normalize_path_no_absolute.
func normalizePathNoAbs(raw string) string {
	isAbs := filepath.IsAbs(raw)
	vol := filepath.VolumeName(raw)
	rest := raw[len(vol):]
	rest = strings.ReplaceAll(rest, "\\", "/")
	parts := strings.Split(rest, "/")
	var stack []string
	for _, part := range parts {
		switch part {
		case "", ".":
		case "..":
			if len(stack) > 0 && stack[len(stack)-1] != ".." {
				stack = stack[:len(stack)-1]
			} else if !isAbs {
				stack = append(stack, "..")
			}
		default:
			stack = append(stack, part)
		}
	}
	sep := string(filepath.Separator)
	out := strings.Join(stack, sep)
	if isAbs {
		if vol != "" {
			return vol + sep + out
		}
		return sep + out
	}
	if vol != "" {
		return vol + out
	}
	return out
}

func handlePathNormalize(_ context.Context, payload json.RawMessage) (any, error) {
	var args pathSingleArg
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "normalize payload: %v", err)
	}
	p := normalizePathNoAbs(args.Path)
	switch {
	case p == "" && args.Path == "..":
		return "..", nil
	case p == "" && (args.Path == "" || args.Path == "."):
		return ".", nil
	default:
		sep := string(filepath.Separator)
		if (strings.HasSuffix(args.Path, "/") || strings.HasSuffix(args.Path, "\\")) &&
			!strings.HasSuffix(p, "/") && !strings.HasSuffix(p, "\\") {
			p += sep
		}
		return p, nil
	}
}

func handlePathJoin(_ context.Context, payload json.RawMessage) (any, error) {
	var args pathResolveArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "join payload: %v", err)
	}
	sep := string(filepath.Separator)
	var b strings.Builder
	for _, seg := range args.Paths {
		if seg == "" {
			continue
		}
		b.WriteString(seg)
		if !strings.HasSuffix(seg, "/") && !strings.HasSuffix(seg, "\\") {
			b.WriteString(sep)
		}
	}
	p := normalizePathNoAbs(b.String())
	if p == "" {
		return ".", nil
	}
	return p, nil
}

func handlePathDirname(_ context.Context, payload json.RawMessage) (any, error) {
	var args pathSingleArg
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "dirname payload: %v", err)
	}
	trimmed := strings.TrimRight(args.Path, "/\\")
	if args.Path == "" || trimmed == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "no parent directory")
	}
	dir := filepath.Dir(trimmed)
	if dir == trimmed {
		return nil, codedErr(ErrCodeInvalidArgs, "no parent directory")
	}
	return dir, nil
}

func pathFileName(raw string) (string, bool) {
	trimmed := strings.TrimRight(raw, "/\\")
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return "", false
	}
	base := filepath.Base(trimmed)
	if base == "" || base == "." || base == ".." || base == "/" || base == "\\" {
		return "", false
	}
	return base, true
}

func handlePathExtname(_ context.Context, payload json.RawMessage) (any, error) {
	var args pathSingleArg
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "extname payload: %v", err)
	}
	name, ok := pathFileName(args.Path)
	if !ok {
		return nil, codedErr(ErrCodeInvalidArgs, "no extension")
	}
	ext := filepath.Ext(name)
	if ext == "" || ext == name {
		return nil, codedErr(ErrCodeInvalidArgs, "no extension")
	}
	return strings.TrimPrefix(ext, "."), nil
}

func handlePathBasename(_ context.Context, payload json.RawMessage) (any, error) {
	var args pathBasenameArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "basename payload: %v", err)
	}
	name, ok := pathFileName(args.Path)
	if !ok {
		return nil, codedErr(ErrCodeInvalidArgs, "no basename")
	}
	if args.Ext != nil && *args.Ext != "" {
		name = strings.TrimSuffix(name, *args.Ext)
	}
	return name, nil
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
	// The same rule as resolve_directory(Resource) (Tauri's resource_dir): Contents/Resources
	// in a macOS .app, <prefix>/lib/<productName> in an installed Linux package, otherwise
	// the executable's directory, where `gouri build` copies bundle.resources.
	env := hostBaseDirEnv()
	env.goos = p.goos
	env.productName = p.productName
	if p.executableFn != nil {
		env.executable = p.executableFn
	}
	return defaultResourceDir(env)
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

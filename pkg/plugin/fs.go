package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// FSPluginName is the identifier of the built-in filesystem plugin.
	FSPluginName = "fs"
	// CmdFSReadTextFile is the IPC command name for reading a UTF-8 text file.
	CmdFSReadTextFile = "plugin:fs|readTextFile"
	// CmdFSWriteTextFile is the IPC command name for writing a UTF-8 text file.
	CmdFSWriteTextFile = "plugin:fs|writeTextFile"
	// CmdFSExists is the IPC command name for checking whether a path exists.
	CmdFSExists = "plugin:fs|exists"
	// CmdFSMkdir is the IPC command name for creating a directory.
	CmdFSMkdir = "plugin:fs|mkdir"
	// CmdFSRemove is the IPC command name for removing a file or directory.
	CmdFSRemove = "plugin:fs|remove"
	// CmdFSReadDir is the IPC command name for listing directory entries.
	CmdFSReadDir = "plugin:fs|readDir"
	// CmdFSCopyFile is the IPC command name for copying a file.
	CmdFSCopyFile = "plugin:fs|copyFile"
	// CmdFSReadFile is the IPC command name for reading raw binary bytes from a file.
	CmdFSReadFile = "plugin:fs|readFile"
	// CmdFSWriteFile is the IPC command name for writing raw binary bytes to a file.
	CmdFSWriteFile = "plugin:fs|writeFile"
	// CmdFSRename is the IPC command name for renaming/moving a file or directory.
	CmdFSRename = "plugin:fs|rename"
	// CmdFSStat is the IPC command name for reading file metadata following symlinks.
	CmdFSStat = "plugin:fs|stat"
	// CmdFSLstat is the IPC command name for reading file metadata without following symlinks.
	CmdFSLstat = "plugin:fs|lstat"
	// CmdFSOpen opens a file handle and returns its resource ID.
	CmdFSOpen = "plugin:fs|open"
	// CmdFSRead reads bytes from an open file handle.
	CmdFSRead = "plugin:fs|read"
	// CmdFSWrite writes bytes to an open file handle.
	CmdFSWrite = "plugin:fs|write"
	// CmdFSSeek repositions the cursor of an open file handle.
	CmdFSSeek = "plugin:fs|seek"
	// CmdFSFstat returns metadata for an open file handle.
	CmdFSFstat = "plugin:fs|fstat"
	// CmdFSClose closes an open file handle.
	CmdFSClose = "plugin:fs|close"
	// CmdFSWatch starts a debounced filesystem watcher on one or more paths.
	CmdFSWatch = "plugin:fs|watch"
	// CmdFSWatchImmediate starts an immediate (non-debounced) filesystem watcher.
	CmdFSWatchImmediate = "plugin:fs|watch_immediate"
	// CmdFSUnwatch stops an active filesystem watcher by ID.
	CmdFSUnwatch = "plugin:fs|unwatch"
	// EventFSWatch is the fallback event name emitted when no ipc.Channel sender is bound.
	EventFSWatch = "fs://watch-event"

	defaultFileMode = os.FileMode(0o644)
	defaultDirMode  = os.FileMode(0o755)
)

// BaseDirectory identifies well-known base directories matching @gouri-apps/tauri-compat.
type BaseDirectory int

const (
	BaseDirAudio        BaseDirectory = 1
	BaseDirCache        BaseDirectory = 2
	BaseDirConfig       BaseDirectory = 3
	BaseDirData         BaseDirectory = 4
	BaseDirLocalData    BaseDirectory = 5
	BaseDirDocument     BaseDirectory = 6
	BaseDirDownload     BaseDirectory = 7
	BaseDirPicture      BaseDirectory = 8
	BaseDirPublic       BaseDirectory = 9
	BaseDirVideo        BaseDirectory = 10
	BaseDirResource     BaseDirectory = 11
	BaseDirTemp         BaseDirectory = 12
	BaseDirAppConfig    BaseDirectory = 13
	BaseDirAppData      BaseDirectory = 14
	BaseDirAppLocalData BaseDirectory = 15
	BaseDirAppCache     BaseDirectory = 16
	BaseDirAppLog       BaseDirectory = 17
	BaseDirDesktop      BaseDirectory = 18
	BaseDirExecutable   BaseDirectory = 19
	BaseDirFont         BaseDirectory = 20
	BaseDirHome         BaseDirectory = 21
	BaseDirRuntime      BaseDirectory = 22
	BaseDirTemplate     BaseDirectory = 23
)

// BaseDirResolver resolves a BaseDirectory enum value to an absolute directory path.
type BaseDirResolver func(dir BaseDirectory) (string, error)

// FSOption configures an FSPlugin instance.
type FSOption func(*FSPlugin)

// WithFSAllowedDirs restricts filesystem plugin commands to the provided root directories.
func WithFSAllowedDirs(dirs ...string) FSOption {
	return func(p *FSPlugin) {
		for _, dir := range dirs {
			if dir != "" {
				p.rawAllowedDirs = append(p.rawAllowedDirs, dir)
			}
		}
	}
}

// WithFSBaseDirResolver overrides how BaseDirectory values are resolved on an FSPlugin.
func WithFSBaseDirResolver(resolver BaseDirResolver) FSOption {
	return func(p *FSPlugin) {
		if resolver != nil {
			p.baseDirResolver = resolver
		}
	}
}

// FSPlugin provides pure-Go filesystem read, write, watch, and existence commands with optional path sandboxing.
type FSPlugin struct {
	rawAllowedDirs    []string
	baseDirResolver   BaseDirResolver
	app               core.App
	eventEmitter      func(event string, payload any) error
	channelSender     ipc.ChannelSender
	watchPollInterval time.Duration

	watchMu     sync.Mutex
	nextWatchID atomic.Uint64
	watchers    map[uint64]*fsWatcherHandle

	fileMu      sync.Mutex
	nextFileRID atomic.Uint64
	openFiles   map[uint64]*os.File
}

// NewFSPlugin creates an FSPlugin configured with opts.
func NewFSPlugin(opts ...FSOption) *FSPlugin {
	p := &FSPlugin{
		baseDirResolver:   defaultBaseDirResolver,
		watchPollInterval: defaultWatchPollInterval,
		watchers:          make(map[uint64]*fsWatcherHandle),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns the plugin identifier ("fs").
func (p *FSPlugin) Name() string {
	return FSPluginName
}

// Register binds all plugin:fs|* commands (including watch/unwatch) onto app.
func (p *FSPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	p.watchMu.Lock()
	p.app = app
	if p.eventEmitter == nil {
		p.eventEmitter = app.Emit
	}
	p.watchMu.Unlock()
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:fs|* commands onto r.
func (p *FSPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *FSPlugin) registerOn(b CommandBinder) error {
	b.Bind(CmdFSReadTextFile, p.handleReadTextFile)
	b.Bind("plugin:fs|read_text_file", p.handleReadTextFile)
	b.Bind(CmdFSWriteTextFile, p.handleWriteTextFile)
	b.Bind("plugin:fs|write_text_file", p.handleWriteTextFile)
	b.Bind(CmdFSReadFile, p.handleReadFile)
	b.Bind("plugin:fs|read_file", p.handleReadFile)
	b.Bind(CmdFSWriteFile, p.handleWriteFile)
	b.Bind("plugin:fs|write_file", p.handleWriteFile)
	b.Bind(CmdFSRename, p.handleRename)
	b.Bind(CmdFSStat, p.handleStat)
	b.Bind(CmdFSLstat, p.handleLstat)
	b.Bind(CmdFSOpen, p.handleOpen)
	b.Bind(CmdFSRead, p.handleReadHandle)
	b.Bind(CmdFSWrite, p.handleWriteHandle)
	b.Bind(CmdFSSeek, p.handleSeekHandle)
	b.Bind(CmdFSFstat, p.handleFstatHandle)
	b.Bind(CmdFSClose, p.handleCloseHandle)
	b.Bind(CmdFSExists, p.handleExists)
	b.Bind(CmdFSMkdir, p.handleMkdir)
	b.Bind(CmdFSRemove, p.handleRemove)
	b.Bind(CmdFSReadDir, p.handleReadDir)
	b.Bind("plugin:fs|read_dir", p.handleReadDir)
	b.Bind(CmdFSCopyFile, p.handleCopyFile)
	b.Bind("plugin:fs|copy_file", p.handleCopyFile)
	b.Bind(CmdFSWatch, p.handleWatch)
	b.Bind(CmdFSWatchImmediate, p.handleWatchImmediate)
	b.Bind("plugin:fs|watchImmediate", p.handleWatchImmediate)
	b.Bind(CmdFSUnwatch, p.handleUnwatch)
	return nil
}

type fsPathArgs struct {
	Path    string         `json:"path"`
	BaseDir *BaseDirectory `json:"baseDir,omitempty"`
}

type writeTextFileArgs struct {
	Path      string         `json:"path"`
	Contents  *string        `json:"contents"`
	BaseDir   *BaseDirectory `json:"baseDir,omitempty"`
	Append    bool           `json:"append,omitempty"`
	Create    *bool          `json:"create,omitempty"`
	CreateNew bool           `json:"createNew,omitempty"`
	Mode      *uint32        `json:"mode,omitempty"`
}

type mkdirArgs struct {
	Path      string         `json:"path"`
	BaseDir   *BaseDirectory `json:"baseDir,omitempty"`
	Recursive bool           `json:"recursive,omitempty"`
	Mode      *uint32        `json:"mode,omitempty"`
}

type removeArgs struct {
	Path      string         `json:"path"`
	BaseDir   *BaseDirectory `json:"baseDir,omitempty"`
	Recursive bool           `json:"recursive,omitempty"`
}

type copyFileArgs struct {
	FromPath        string         `json:"fromPath"`
	ToPath          string         `json:"toPath"`
	FromPathBaseDir *BaseDirectory `json:"fromPathBaseDir,omitempty"`
	ToPathBaseDir   *BaseDirectory `json:"toPathBaseDir,omitempty"`
}

// FSDirEntry represents a single directory entry returned by plugin:fs|readDir.
type FSDirEntry struct {
	Name        string `json:"name"`
	IsDirectory bool   `json:"isDirectory"`
	IsFile      bool   `json:"isFile"`
	IsSymlink   bool   `json:"isSymlink"`
}

func (p *FSPlugin) handleReadTextFile(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodePathArgs(payload, "readTextFile")
	if err != nil {
		return nil, err
	}

	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, mapFSError("readTextFile", args.Path, err)
	}
	return string(data), nil
}

func (p *FSPlugin) handleWriteTextFile(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "fs writeTextFile requires path and contents")
	}

	var args writeTextFileArgs
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs writeTextFile payload: %v", err)
	}
	if strings.TrimSpace(args.Path) == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "fs writeTextFile requires non-empty \"path\"")
	}
	if args.Contents == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "fs writeTextFile requires \"contents\"")
	}

	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}

	perm := defaultFileMode
	if args.Mode != nil {
		perm = os.FileMode(*args.Mode) & fs.ModePerm
	}

	if err := writeTextFile(resolved, *args.Contents, perm, args); err != nil {
		return nil, mapFSError("writeTextFile", args.Path, err)
	}
	return nil, nil
}

func (p *FSPlugin) handleExists(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodePathArgs(payload, "exists")
	if err != nil {
		return nil, err
	}

	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}

	_, err = os.Stat(resolved)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return nil, mapFSError("exists", args.Path, err)
}

func (p *FSPlugin) handleMkdir(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "fs mkdir requires \"path\"")
	}
	var args mkdirArgs
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &args.Path); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "fs mkdir path string: %v", err)
		}
	} else if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs mkdir payload: %v", err)
	}
	if strings.TrimSpace(args.Path) == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "fs mkdir requires non-empty \"path\"")
	}

	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}

	perm := defaultDirMode
	if args.Mode != nil {
		perm = os.FileMode(*args.Mode) & fs.ModePerm
	}
	if args.Recursive {
		err = os.MkdirAll(resolved, perm)
	} else {
		err = os.Mkdir(resolved, perm)
	}
	if err != nil {
		return nil, mapFSError("mkdir", args.Path, err)
	}
	return nil, nil
}

func (p *FSPlugin) handleRemove(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "fs remove requires \"path\"")
	}
	var args removeArgs
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &args.Path); err != nil {
			return nil, codedErrf(ErrCodeInvalidArgs, "fs remove path string: %v", err)
		}
	} else if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs remove payload: %v", err)
	}
	if strings.TrimSpace(args.Path) == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "fs remove requires non-empty \"path\"")
	}

	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}
	for _, root := range p.rawAllowedDirs {
		absRoot, absErr := filepath.Abs(root)
		if absErr != nil {
			continue
		}
		resolvedRoot, resErr := resolvePathWithSymlinks(absRoot)
		if resErr != nil {
			continue
		}
		if resolved == resolvedRoot {
			return nil, codedErrf(ErrCodePermissionDenied, "cannot remove allowed root directory %q", args.Path)
		}
	}

	if args.Recursive {
		err = os.RemoveAll(resolved)
	} else {
		err = os.Remove(resolved)
	}
	if err != nil {
		return nil, mapFSError("remove", args.Path, err)
	}
	return nil, nil
}

func (p *FSPlugin) handleReadDir(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodePathArgs(payload, "readDir")
	if err != nil {
		return nil, err
	}
	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}

	dirEntries, err := os.ReadDir(resolved)
	if err != nil {
		return nil, mapFSError("readDir", args.Path, err)
	}
	out := make([]FSDirEntry, 0, len(dirEntries))
	for _, entry := range dirEntries {
		isSymlink := entry.Type()&os.ModeSymlink != 0
		isDir := entry.IsDir()
		isFile := entry.Type().IsRegular()
		if isSymlink {
			if info, statErr := os.Stat(filepath.Join(resolved, entry.Name())); statErr == nil {
				isDir = info.IsDir()
				isFile = info.Mode().IsRegular()
			}
		}
		out = append(out, FSDirEntry{
			Name:        entry.Name(),
			IsDirectory: isDir,
			IsFile:      isFile,
			IsSymlink:   isSymlink,
		})
	}
	return out, nil
}

func (p *FSPlugin) handleCopyFile(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "fs copyFile requires fromPath and toPath")
	}

	var args copyFileArgs
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs copyFile payload: %v", err)
	}
	if strings.TrimSpace(args.FromPath) == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "fs copyFile requires non-empty \"fromPath\"")
	}
	if strings.TrimSpace(args.ToPath) == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "fs copyFile requires non-empty \"toPath\"")
	}

	src, err := p.resolveAndValidatePath(ctx, args.FromPath, args.FromPathBaseDir)
	if err != nil {
		return nil, err
	}
	dst, err := p.resolveAndValidatePath(ctx, args.ToPath, args.ToPathBaseDir)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(src)
	if err != nil {
		return nil, mapFSError("copyFile", args.FromPath, err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, mapFSError("copyFile", args.FromPath, err)
	}
	perm := info.Mode().Perm()
	if perm == 0 {
		perm = defaultFileMode
	}
	if err := os.MkdirAll(filepath.Dir(dst), defaultDirMode); err != nil {
		return nil, mapFSError("copyFile", args.ToPath, err)
	}
	if err := os.WriteFile(dst, data, perm); err != nil {
		return nil, mapFSError("copyFile", args.ToPath, err)
	}
	return nil, nil
}

func decodePathArgs(payload json.RawMessage, op string) (fsPathArgs, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fsPathArgs{}, codedErrf(ErrCodeInvalidArgs, "fs %s requires \"path\"", op)
	}

	if trimmed[0] == '"' {
		var pathStr string
		if err := json.Unmarshal(trimmed, &pathStr); err != nil {
			return fsPathArgs{}, codedErrf(ErrCodeInvalidArgs, "fs %s path string: %v", op, err)
		}
		if strings.TrimSpace(pathStr) == "" {
			return fsPathArgs{}, codedErrf(ErrCodeInvalidArgs, "fs %s requires non-empty path", op)
		}
		return fsPathArgs{Path: pathStr}, nil
	}

	var args fsPathArgs
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return fsPathArgs{}, codedErrf(ErrCodeInvalidArgs, "fs %s payload: %v", op, err)
	}
	if strings.TrimSpace(args.Path) == "" {
		return fsPathArgs{}, codedErrf(ErrCodeInvalidArgs, "fs %s requires non-empty \"path\"", op)
	}
	return args, nil
}

func (p *FSPlugin) resolveAndValidatePath(ctx context.Context, rawPath string, baseDir *BaseDirectory) (string, error) {
	target := rawPath
	if baseDir != nil && *baseDir != 0 {
		resolver := p.baseDirResolver
		if resolver == nil {
			resolver = defaultBaseDirResolver
		}
		base, err := resolver(*baseDir)
		if err != nil {
			return "", codedErrf(ErrCodeInvalidArgs, "resolve baseDir %d: %v", *baseDir, err)
		}
		target = filepath.Join(base, rawPath)
	}

	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", codedErrf(ErrCodeInvalidArgs, "invalid path %q: %v", rawPath, err)
	}

	resolvedTarget, err := resolvePathWithSymlinks(absTarget)
	if err != nil {
		return "", codedErrf(ErrCodeInvalidArgs, "resolve path %q: %v", rawPath, err)
	}

	// Capability scopes (Tauri ACL) are enforced whenever the IPC router
	// resolved the call against a capability policy.
	if err := p.enforceACLScope(ctx, rawPath, filepath.Clean(absTarget), resolvedTarget); err != nil {
		return "", err
	}

	if len(p.rawAllowedDirs) > 0 {
		allowed := false
		for _, root := range p.rawAllowedDirs {
			absRoot, err := filepath.Abs(root)
			if err != nil {
				continue
			}
			resolvedRoot, err := resolvePathWithSymlinks(absRoot)
			if err != nil {
				continue
			}
			if isPathWithinRoot(resolvedTarget, resolvedRoot) {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", codedErrf(ErrCodePermissionDenied, "path %q is outside allowed directories", rawPath)
		}
	}

	return resolvedTarget, nil
}

// resolvePathWithSymlinks resolves symlinks on the deepest existing ancestor of absPath
// so paths whose target file does not yet exist still resolve parent symlinks (e.g. macOS /var -> /private/var).
func resolvePathWithSymlinks(absPath string) (string, error) {
	clean := filepath.Clean(absPath)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return resolved, nil
	}

	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return filepath.Clean(resolved), nil
		}
	}
	return clean, nil
}

func isPathWithinRoot(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "" {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func writeTextFile(path, contents string, perm os.FileMode, opts writeTextFileArgs) error {
	createAllowed := opts.Create == nil || *opts.Create
	if opts.Append || opts.CreateNew || !createAllowed {
		flags := os.O_WRONLY
		switch {
		case opts.Append:
			flags |= os.O_APPEND
			if createAllowed {
				flags |= os.O_CREATE
			}
		case opts.CreateNew:
			flags |= os.O_CREATE | os.O_EXCL
		default:
			flags |= os.O_TRUNC
		}

		f, err := os.OpenFile(path, flags, perm)
		if err != nil {
			return err
		}
		_, writeErr := f.WriteString(contents)
		closeErr := f.Close()
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}

	return writeFileAtomic(path, []byte(contents), perm)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".gouri-fs-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func mapFSError(op, rawPath string, err error) error {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return codedErrf(ErrCodeNotFound, "fs %s %q: %v", op, rawPath, err)
	case errors.Is(err, os.ErrPermission):
		return codedErrf(ErrCodePermissionDenied, "fs %s %q: %v", op, rawPath, err)
	default:
		return codedErrf(ErrCodeInternal, "fs %s %q: %v", op, rawPath, err)
	}
}

func defaultBaseDirResolver(dir BaseDirectory) (string, error) {
	switch dir {
	case BaseDirTemp:
		return os.TempDir(), nil
	case BaseDirHome:
		return os.UserHomeDir()
	case BaseDirConfig, BaseDirAppConfig:
		return os.UserConfigDir()
	case BaseDirCache, BaseDirAppCache:
		return os.UserCacheDir()
	case BaseDirExecutable:
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		return filepath.Dir(exe), nil
	case BaseDirDocument:
		return joinHomeSubdir("Documents")
	case BaseDirDownload:
		return joinHomeSubdir("Downloads")
	case BaseDirDesktop:
		return joinHomeSubdir("Desktop")
	case BaseDirPicture:
		return joinHomeSubdir("Pictures")
	case BaseDirVideo:
		return joinHomeSubdir("Movies")
	case BaseDirAudio:
		return joinHomeSubdir("Music")
	case BaseDirPublic:
		return joinHomeSubdir("Public")
	case BaseDirData, BaseDirLocalData, BaseDirAppData, BaseDirAppLocalData:
		return os.UserConfigDir()
	case BaseDirAppLog:
		cache, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(cache, "logs"), nil
	default:
		return "", codedErrf(ErrCodeInvalidArgs, "unsupported baseDir %d", dir)
	}
}

func joinHomeSubdir(sub string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, sub), nil
}

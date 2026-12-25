// Package single_instance implements cross-platform single-instance application
// locking and second-instance argument forwarding over Unix domain sockets (macOS/Linux)
// or named pipes (Windows) with Zero Cgo.
//
// The plugin does not touch any window. An application that wants its window in
// front when it is started again does that in the callback. As in Tauri, showing a
// window does not bring it forward when it is already visible, and focusing it does
// nothing while it is hidden or minimized, so do all three:
//
//	single_instance.WithOnSecondInstance(func(args []string, cwd string) {
//		_ = app.ShowWindow("main")
//		_ = app.UnminimizeWindow("main")
//		_ = app.FocusWindow("main")
//	})
package single_instance

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/pkg/core"
)

const (
	// PluginName is the identifier of the single-instance plugin.
	PluginName = "single-instance"
	// EventSecondInstance is the event emitted onto core.App when a secondary
	// instance forwards its arguments to the primary instance.
	EventSecondInstance = "single-instance"

	// maxUnixSocketPathLen stays conservatively below macOS's 104-byte sockaddr_un.sun_path limit.
	maxUnixSocketPathLen = 96
	defaultDialTimeout   = 2 * time.Second
)

// SecondInstancePayload is sent from a secondary process to the primary instance.
type SecondInstancePayload struct {
	Args []string `json:"args"`
	Cwd  string   `json:"cwd"`
}

// Handler is invoked on the primary instance when a second instance launches.
type Handler func(args []string, cwd string)

type config struct {
	dir              string
	args             []string
	hasArgs          bool
	cwd              string
	onSecondInstance Handler
	dialTimeout      time.Duration
}

// Option configures single-instance acquisition.
type Option func(*config)

// WithDir overrides the directory used to store the lockfile (and Unix socket when path length permits).
func WithDir(dir string) Option {
	return func(c *config) {
		c.dir = strings.TrimSpace(dir)
	}
}

// WithArgs sets the argument list forwarded to the primary instance if this process is secondary.
// Defaults to os.Args.
func WithArgs(args []string) Option {
	return func(c *config) {
		c.args = append([]string(nil), args...)
		c.hasArgs = true
	}
}

// WithCwd sets the working directory forwarded to the primary instance if this process is secondary.
// Defaults to os.Getwd().
func WithCwd(cwd string) Option {
	return func(c *config) {
		c.cwd = cwd
	}
}

// WithOnSecondInstance sets the callback executed on the primary instance whenever
// a secondary instance forwards its command-line arguments and working directory.
func WithOnSecondInstance(fn Handler) Option {
	return func(c *config) {
		c.onSecondInstance = fn
	}
}

// WithDialTimeout overrides how long a secondary instance waits for the primary
// instance's IPC endpoint to accept its forwarded arguments.
func WithDialTimeout(d time.Duration) Option {
	return func(c *config) {
		if d > 0 {
			c.dialTimeout = d
		}
	}
}

func buildConfig(opts []Option) config {
	cfg := config{
		dialTimeout: defaultDialTimeout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if !cfg.hasArgs {
		cfg.args = append([]string(nil), os.Args...)
	}
	if cfg.cwd == "" {
		if wd, err := os.Getwd(); err == nil {
			cfg.cwd = wd
		}
	}
	if cfg.dir == "" {
		cfg.dir = os.TempDir()
	}
	return cfg
}

func shortHash(parts ...string) string {
	h := sha256.New()
	for i, p := range parts {
		if i > 0 {
			_, _ = h.Write([]byte{0})
		}
		_, _ = h.Write([]byte(p))
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:8])
}

// LockPathFor returns the deterministic lockfile path for identifier in dir.
func LockPathFor(dir, identifier string) string {
	base := strings.TrimSpace(dir)
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "gsi-"+shortHash(strings.TrimSpace(identifier))+".lock")
}

// SocketPathFor returns the deterministic IPC endpoint path for identifier.
// On Unix/macOS, it uses a hashed short filename and automatically falls back to
// /tmp when dir+filename would approach macOS's 104-byte sockaddr_un.sun_path limit.
// On Windows, it returns a deterministic named pipe path (\\.\pipe\gsi-<hash>).
func SocketPathFor(dir, identifier string) string {
	cleanID := strings.TrimSpace(identifier)
	base := strings.TrimSpace(dir)
	if base == "" {
		base = os.TempDir()
	}
	if runtime.GOOS == "windows" {
		if strings.TrimSpace(dir) != "" {
			return `\\.\pipe\gsi-` + shortHash(filepath.Clean(base), cleanID)
		}
		return `\\.\pipe\gsi-` + shortHash(cleanID)
	}
	name := "gsi-" + shortHash(cleanID) + ".sock"
	cand := filepath.Join(base, name)
	if len(cand) <= maxUnixSocketPathLen {
		return cand
	}
	// Fall back to /tmp with a combined hash so distinct long directories never collide.
	return filepath.Join("/tmp", "gsi-"+shortHash(filepath.Clean(base), cleanID)+".sock")
}

// Acquire attempts to claim the single-instance lock for identifier.
//
// If this process is the primary instance, Acquire returns (guard, true, nil) and
// starts listening for secondary instances in the background until guard.Close() is called.
// In a build with the tag gouri_port the runtime also closes it when the application ends, after the
// last event and before a restart starts the new process, as Tauri does.
//
// If another instance already holds the lock, Acquire forwards this process's arguments
// and working directory to the primary instance and returns (nil, false, nil).
func Acquire(identifier string, opts ...Option) (guard *Guard, primary bool, err error) {
	id := strings.TrimSpace(identifier)
	if id == "" {
		return nil, false, errors.New("single_instance: identifier must not be empty")
	}
	cfg := buildConfig(opts)
	if err := os.MkdirAll(cfg.dir, 0o755); err != nil {
		return nil, false, fmt.Errorf("single_instance: create dir %q: %w", cfg.dir, err)
	}
	guard, primary, err = acquirePlatform(id, cfg)
	if guard != nil {
		desktopowner.OnCleanup(guard)
	}
	return guard, primary, err
}

func invokeHandlerSafe(fn Handler, payload SecondInstancePayload) {
	if fn == nil {
		return
	}
	defer func() {
		_ = recover()
	}()
	argsCopy := append([]string(nil), payload.Args...)
	fn(argsCopy, payload.Cwd)
}

// Plugin integrates single-instance locking with a core.App lifecycle, emitting
// EventSecondInstance ("single-instance") to open windows in addition to invoking
// any configured Go callback.
type Plugin struct {
	identifier string
	opts       []Option

	mu    sync.Mutex
	app   core.App
	guard *Guard
}

// NewPlugin creates a single-instance plugin for identifier.
func NewPlugin(identifier string, opts ...Option) *Plugin {
	return &Plugin{
		identifier: strings.TrimSpace(identifier),
		opts:       append([]Option(nil), opts...),
	}
}

// Name returns "single-instance".
func (p *Plugin) Name() string {
	return PluginName
}

// Register attaches app so forwarded second-instance invocations also emit
// EventSecondInstance to open windows.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return errors.New("single_instance: app must not be nil")
	}
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
	return nil
}

// RegisterAndAcquire registers app and immediately attempts to acquire the primary
// single-instance lock in one call (avoiding the separate Register + Acquire boilerplate
// and nil-app event drops when called before Run).
func (p *Plugin) RegisterAndAcquire(app core.App) (bool, error) {
	if err := p.Register(app); err != nil {
		return false, err
	}
	return p.Acquire()
}

// Acquire claims the single-instance lock (or forwards arguments to the primary).
func (p *Plugin) Acquire() (bool, error) {
	p.mu.Lock()
	if p.guard != nil {
		p.mu.Unlock()
		return true, nil
	}
	baseCfg := buildConfig(p.opts)
	userCb := baseCfg.onSecondInstance
	app := p.app
	p.mu.Unlock()

	combinedOpts := append([]Option(nil), p.opts...)
	combinedOpts = append(combinedOpts, WithOnSecondInstance(func(args []string, cwd string) {
		if userCb != nil {
			invokeHandlerSafe(userCb, SecondInstancePayload{Args: args, Cwd: cwd})
		}
		if app != nil {
			_ = app.Emit(EventSecondInstance, SecondInstancePayload{
				Args: append([]string(nil), args...),
				Cwd:  cwd,
			})
		}
	}))

	guard, primary, err := Acquire(p.identifier, combinedOpts...)
	if err != nil || !primary {
		return primary, err
	}

	p.mu.Lock()
	p.guard = guard
	p.mu.Unlock()
	return true, nil
}

// Close releases the held single-instance lock and IPC listener if active.
func (p *Plugin) Close() error {
	p.mu.Lock()
	g := p.guard
	p.guard = nil
	p.mu.Unlock()
	if g == nil {
		return nil
	}
	return g.Close()
}

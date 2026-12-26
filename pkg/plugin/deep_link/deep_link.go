// Package deep_link implements Gouri's custom URL scheme / deep-link plugin,
// bridging OS open-URL callbacks, single-instance forwarded arguments, and startup
// argv to Go callbacks and Tauri v2 plugin:deep-link|* IPC commands.
package deep_link

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"github.com/choism4/gouri/internal/executable"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/plugin/internal/xdgdesktop"
)

const (
	// PluginName is the identifier of the deep-link plugin.
	PluginName = "deep-link"

	// EventNewURL is emitted onto core.App whenever deep-link URLs are delivered.
	EventNewURL = "deep-link://new-url"

	// Standard Tauri v2 deep-link IPC commands.
	CmdGetCurrent   = "plugin:deep-link|get_current"
	CmdRegister     = "plugin:deep-link|register"
	CmdIsRegistered = "plugin:deep-link|is_registered"
	CmdUnregister   = "plugin:deep-link|unregister"
)

// Handler is invoked whenever deep-link URLs arrive via OS open-URL or second-instance forwarding.
type Handler func(urls []string)

// RegistrationConfig holds OS metadata required to register a custom URL scheme handler.
type RegistrationConfig struct {
	Identifier     string
	AppName        string
	ExecutablePath string
	// ApplicationsDir optionally overrides the Linux desktop entry directory (useful for tests).
	ApplicationsDir string
}

// Backend abstracts OS-level URL scheme handler registration and lookup.
type Backend interface {
	Register(scheme string, cfg RegistrationConfig) error
	IsRegistered(scheme string, cfg RegistrationConfig) (bool, error)
}

// Unregisterer is implemented by backends that can remove a registration
// (Windows and Linux, as upstream). Without it unregister reports
// "unsupported platform", as upstream does on macOS.
type Unregisterer interface {
	Unregister(scheme string, cfg RegistrationConfig) error
}

// Option configures a deep_link Plugin.
type Option func(*Plugin)

// WithIdentifier sets the application identifier / macOS bundle identifier for scheme registration.
func WithIdentifier(id string) Option {
	return func(p *Plugin) {
		p.cfg.Identifier = strings.TrimSpace(id)
	}
}

// WithAppName sets the display name used when registering scheme handlers.
func WithAppName(name string) Option {
	return func(p *Plugin) {
		p.cfg.AppName = strings.TrimSpace(name)
	}
}

// WithExecutablePath overrides the executable path registered for deep-link handling.
func WithExecutablePath(exe string) Option {
	return func(p *Plugin) {
		p.cfg.ExecutablePath = strings.TrimSpace(exe)
	}
}

// WithApplicationsDir overrides the Linux XDG applications directory (for testing).
func WithApplicationsDir(dir string) Option {
	return func(p *Plugin) {
		p.cfg.ApplicationsDir = strings.TrimSpace(dir)
	}
}

// WithSchemes configures the list of allowed/known schemes used when scanning CLI args for deep links.
func WithSchemes(schemes ...string) Option {
	return func(p *Plugin) {
		for _, s := range schemes {
			if norm, err := NormalizeScheme(s); err == nil {
				p.knownSchemes[norm] = struct{}{}
			}
		}
	}
}

// WithStartupArgs extracts deep-link URLs from startup command-line arguments (e.g., os.Args[1:]).
func WithStartupArgs(args []string) Option {
	return func(p *Plugin) {
		p.startupArgs = append([]string(nil), args...)
	}
}

// WithBackend injects a custom Backend implementation (useful for tests).
func WithBackend(backend Backend) Option {
	return func(p *Plugin) {
		if backend != nil {
			p.backend = backend
		}
	}
}

// Plugin manages deep-link URL delivery, runtime scheme registration, and plugin:deep-link|* IPC commands.
type Plugin struct {
	mu           sync.RWMutex
	app          core.App
	cfg          RegistrationConfig
	backend      Backend
	knownSchemes map[string]struct{}
	startupArgs  []string
	current      []string
	handlers     []Handler
}

// New creates a new deep_link Plugin configured with opts.
func New(opts ...Option) *Plugin {
	p := &Plugin{
		backend:      defaultBackend(),
		knownSchemes: make(map[string]struct{}),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	if len(p.startupArgs) > 0 {
		if urls := p.ExtractURLsFromArgs(p.startupArgs); len(urls) > 0 {
			p.current = urls
		}
	}
	return p
}

// Name returns "deep-link".
func (p *Plugin) Name() string {
	return PluginName
}

// Register attaches app and binds all plugin:deep-link|* commands onto app.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:deep-link|* commands onto r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	return p.registerOn(r)
}

// SetApp attaches a core.App used to emit EventNewURL ("deep-link://new-url").
func (p *Plugin) SetApp(app core.App) {
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
}

func (p *Plugin) registerOn(b plugin.CommandBinder) error {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdGetCurrent, p.handleGetCurrent)
	b.Bind(CmdRegister, p.handleRegister)
	b.Bind(CmdIsRegistered, p.handleIsRegistered)
	b.Bind(CmdUnregister, p.handleUnregister)
	return nil
}

// HandleOpenURLs delivers incoming OS deep-link URLs (e.g. from darwin.WithOnOpenURLs).
// It updates GetCurrent(), invokes all registered Go OnOpenURL callbacks, and emits
// deep-link://new-url to open webviews.
func (p *Plugin) HandleOpenURLs(urls []string) {
	cleaned := cleanURLs(urls)
	if len(cleaned) == 0 {
		return
	}

	p.mu.Lock()
	p.current = append([]string(nil), cleaned...)
	handlers := append([]Handler(nil), p.handlers...)
	app := p.app
	p.mu.Unlock()

	for _, h := range handlers {
		func(fn Handler) {
			defer func() { _ = recover() }()
			fn(append([]string(nil), cleaned...))
		}(h)
	}
	if app != nil {
		_ = app.Emit(EventNewURL, append([]string(nil), cleaned...))
	}
}

// HandleArgs extracts deep-link URLs from command-line arguments (such as forwarded
// single-instance arguments) and dispatches them via HandleOpenURLs.
func (p *Plugin) HandleArgs(args []string) []string {
	urls := p.ExtractURLsFromArgs(args)
	if len(urls) > 0 {
		p.HandleOpenURLs(urls)
	}
	return urls
}

// ExtractURLsFromArgs filters args to valid deep-link URLs matching known schemes
// (or any non-http/https/file custom URL scheme if no explicit schemes were configured).
func (p *Plugin) ExtractURLsFromArgs(args []string) []string {
	p.mu.RLock()
	hasFilter := len(p.knownSchemes) > 0
	filter := make(map[string]struct{}, len(p.knownSchemes))
	for k := range p.knownSchemes {
		filter[k] = struct{}{}
	}
	p.mu.RUnlock()

	var out []string
	for _, raw := range args {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "-") {
			continue
		}
		if !strings.Contains(trimmed, "://") {
			continue
		}
		u, err := url.Parse(trimmed)
		if err != nil || u.Scheme == "" {
			continue
		}
		scheme := strings.ToLower(u.Scheme)
		if hasFilter {
			if _, ok := filter[scheme]; !ok {
				continue
			}
		} else {
			if scheme == "http" || scheme == "https" || scheme == "file" {
				continue
			}
		}
		out = append(out, trimmed)
	}
	return out
}

// GetCurrent returns the most recently received (or startup) deep-link URLs, or nil if none.
func (p *Plugin) GetCurrent() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(p.current) == 0 {
		return nil
	}
	return append([]string(nil), p.current...)
}

// OnOpenURL registers a Go callback invoked whenever deep-link URLs arrive.
func (p *Plugin) OnOpenURL(cb Handler) {
	if cb == nil {
		return
	}
	p.mu.Lock()
	p.handlers = append(p.handlers, cb)
	p.mu.Unlock()
}

// RegisterScheme registers the application as the OS handler for scheme (e.g. "myapp").
func (p *Plugin) RegisterScheme(scheme string) error {
	norm, err := NormalizeScheme(scheme)
	if err != nil {
		return err
	}
	cfg, err := p.resolvedConfig()
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.knownSchemes[norm] = struct{}{}
	b := p.backend
	p.mu.Unlock()
	if b == nil {
		return fmt.Errorf("%s: deep-link backend not configured", plugin.ErrCodeUnsupported)
	}
	return b.Register(norm, cfg)
}

// IsRegistered reports whether the application is registered as the OS handler for scheme.
func (p *Plugin) IsRegistered(scheme string) (bool, error) {
	norm, err := NormalizeScheme(scheme)
	if err != nil {
		return false, err
	}
	cfg, err := p.resolvedConfig()
	if err != nil {
		return false, err
	}
	p.mu.RLock()
	b := p.backend
	p.mu.RUnlock()
	if b == nil {
		return false, fmt.Errorf("%s: deep-link backend not configured", plugin.ErrCodeUnsupported)
	}
	return b.IsRegistered(norm, cfg)
}

// UnregisterScheme removes the application's registration as the OS handler
// for scheme: on Windows the Software\Classes\<scheme> tree under HKCU and,
// when present, HKLM; on Linux the handler .desktop file and its
// mimeapps.list associations.
func (p *Plugin) UnregisterScheme(scheme string) error {
	norm, err := NormalizeScheme(scheme)
	if err != nil {
		return err
	}
	cfg, err := p.resolvedConfig()
	if err != nil {
		return err
	}
	p.mu.RLock()
	b := p.backend
	p.mu.RUnlock()
	u, ok := b.(Unregisterer)
	if !ok {
		return fmt.Errorf("%s: unsupported platform", plugin.ErrCodeUnsupported)
	}
	return u.Unregister(norm, cfg)
}

func (p *Plugin) resolvedConfig() (RegistrationConfig, error) {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()
	if cfg.ExecutablePath == "" {
		exe, err := executable.Path()
		if err != nil {
			return RegistrationConfig{}, fmt.Errorf("%s: resolve executable: %v", plugin.ErrCodeInternal, err)
		}
		cfg.ExecutablePath = xdgdesktop.LaunchPath(exe)
	}
	if cfg.AppName == "" && cfg.ExecutablePath != "" {
		base := filepath.Base(cfg.ExecutablePath)
		cfg.AppName = strings.TrimSuffix(base, filepath.Ext(base))
	}
	if cfg.Identifier == "" {
		cfg.Identifier = cfg.AppName
	}
	return cfg, nil
}

func (p *Plugin) handleGetCurrent(_ context.Context, _ json.RawMessage) (any, error) {
	cur := p.GetCurrent()
	if len(cur) == 0 {
		return nil, nil
	}
	return cur, nil
}

func (p *Plugin) handleRegister(_ context.Context, payload json.RawMessage) (any, error) {
	scheme, err := decodeSchemeArg(payload)
	if err != nil {
		return nil, err
	}
	return nil, p.RegisterScheme(scheme)
}

func (p *Plugin) handleUnregister(_ context.Context, payload json.RawMessage) (any, error) {
	scheme, err := decodeSchemeArg(payload)
	if err != nil {
		return nil, err
	}
	return nil, p.UnregisterScheme(scheme)
}

func (p *Plugin) handleIsRegistered(_ context.Context, payload json.RawMessage) (any, error) {
	scheme, err := decodeSchemeArg(payload)
	if err != nil {
		return nil, err
	}
	return p.IsRegistered(scheme)
}

// NormalizeScheme validates and normalizes an RFC 3986 URL scheme (e.g. "MyApp://" -> "myapp").
func NormalizeScheme(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, "://")
	s = strings.TrimSuffix(s, ":")
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "", fmt.Errorf("%s: URL scheme must not be empty", plugin.ErrCodeInvalidArgs)
	}
	for i, r := range s {
		if i == 0 {
			if !(r >= 'a' && r <= 'z') {
				return "", fmt.Errorf("%s: invalid URL scheme %q (must start with ASCII letter)", plugin.ErrCodeInvalidArgs, raw)
			}
			continue
		}
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '+' || r == '-' || r == '.') {
			return "", fmt.Errorf("%s: invalid character %q in URL scheme %q", plugin.ErrCodeInvalidArgs, r, raw)
		}
	}
	return s, nil
}

// RenderLinuxDesktopHandler formats an XDG .desktop handler entry for scheme.
func RenderLinuxDesktopHandler(scheme string, cfg RegistrationConfig) string {
	name := strings.TrimSpace(cfg.AppName)
	if name == "" {
		name = cfg.Identifier
	}
	execCmd := xdgdesktop.QuoteExecArg(cfg.ExecutablePath)
	var b strings.Builder
	b.WriteString("[Desktop Entry]\n")
	b.WriteString("Type=Application\n")
	b.WriteString("Name=" + name + "\n")
	b.WriteString("Exec=" + execCmd + " %u\n")
	b.WriteString("StartupNotify=false\n")
	b.WriteString("NoDisplay=true\n")
	b.WriteString("MimeType=x-scheme-handler/" + scheme + ";\n")
	return b.String()
}

func decodeSchemeArg(payload json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", fmt.Errorf("%s: missing scheme/protocol argument", plugin.ErrCodeInvalidArgs)
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return "", fmt.Errorf("%s: scheme string: %v", plugin.ErrCodeInvalidArgs, err)
		}
		return s, nil
	}
	var args struct {
		Protocol string `json:"protocol"`
		Scheme   string `json:"scheme"`
	}
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return "", fmt.Errorf("%s: scheme args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if args.Protocol != "" {
		return args.Protocol, nil
	}
	return args.Scheme, nil
}

func cleanURLs(urls []string) []string {
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// removeMimeappsAssociation is upstream's remove_mimeapps_association: it
// drops desktopFile from mimeType in the [Default Applications] and [Added
// Associations] groups of a mimeapps.list, line by line so the user's
// comments and formatting survive. It reports whether anything changed.
func removeMimeappsAssociation(mimeapps, mimeType, desktopFile string) (string, bool) {
	group := ""
	changed := false
	var out strings.Builder
	for _, line := range strings.SplitAfter(mimeapps, "\n") {
		if line == "" {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			group = trimmed[1 : len(trimmed)-1]
		} else if group == "Default Applications" || group == "Added Associations" {
			if key, value, ok := strings.Cut(trimmed, "="); ok && strings.TrimRightFunc(key, unicode.IsSpace) == mimeType {
				if remaining, found := removeFromList(strings.TrimLeftFunc(value, unicode.IsSpace), desktopFile); found {
					changed = true
					if remaining != "" {
						out.WriteString(key + "=" + remaining)
						if strings.HasSuffix(line, "\n") {
							out.WriteString("\n")
						}
					}
					continue
				}
			}
		}
		out.WriteString(line)
	}
	return out.String(), changed
}

// removeFromList returns the ;-separated list without item and whether it
// contained it.
func removeFromList(list, item string) (string, bool) {
	found := false
	var keep []string
	for _, e := range strings.Split(list, ";") {
		if e == item {
			found = true
			continue
		}
		if e != "" {
			keep = append(keep, e)
		}
	}
	if !found {
		return "", false
	}
	if len(keep) == 0 {
		return "", true
	}
	return strings.Join(keep, ";") + ";", true
}

// Package autostart implements Gouri's login-item / autostart plugin with real
// Pure Go OS implementations (macOS LaunchAgents plist, Windows HKCU Run registry,
// Linux XDG autostart .desktop) and Tauri v2 plugin:autostart|* IPC commands.
package autostart

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

const (
	// PluginName is the identifier of the autostart plugin.
	PluginName = "autostart"

	// Standard Tauri v2 autostart IPC commands.
	CmdEnable    = "plugin:autostart|enable"
	CmdDisable   = "plugin:autostart|disable"
	CmdIsEnabled = "plugin:autostart|is_enabled"
)

// Config describes the application entry registered to start on user login.
type Config struct {
	// Identifier uniquely names the LaunchAgent / registry value / desktop file (e.g. "com.example.app").
	Identifier string
	// AppName is the human-readable display name (used in XDG .desktop Name= and Windows fallback).
	AppName string
	// ExecutablePath is the absolute path to the executable (defaults to os.Executable()).
	ExecutablePath string
	// Args are optional CLI arguments passed on autostart (e.g. ["--minimized"]).
	Args []string
	// Dir optionally overrides the directory where plist / .desktop files are stored (primarily for testing).
	Dir string
}

// Backend abstracts OS-specific autostart registration.
type Backend interface {
	Enable(cfg Config) error
	Disable(cfg Config) error
	IsEnabled(cfg Config) (bool, error)
}

// Option configures an autostart Plugin.
type Option func(*Plugin)

// WithIdentifier sets the application identifier used for the login item.
func WithIdentifier(id string) Option {
	return func(p *Plugin) {
		p.cfg.Identifier = strings.TrimSpace(id)
	}
}

// WithAppName sets the display name for the login item.
func WithAppName(name string) Option {
	return func(p *Plugin) {
		p.cfg.AppName = strings.TrimSpace(name)
	}
}

// WithExecutablePath overrides the executable path registered for autostart.
func WithExecutablePath(exe string) Option {
	return func(p *Plugin) {
		p.cfg.ExecutablePath = strings.TrimSpace(exe)
	}
}

// WithArgs configures CLI arguments passed to the application on autostart.
func WithArgs(args ...string) Option {
	return func(p *Plugin) {
		p.cfg.Args = append([]string(nil), args...)
	}
}

// WithDir overrides the target directory for LaunchAgent plist / XDG desktop files.
func WithDir(dir string) Option {
	return func(p *Plugin) {
		p.cfg.Dir = strings.TrimSpace(dir)
	}
}

// WithBackend injects a custom Backend implementation.
func WithBackend(backend Backend) Option {
	return func(p *Plugin) {
		if backend != nil {
			p.backend = backend
		}
	}
}

// Plugin manages OS autostart registration and binds plugin:autostart|* IPC commands.
type Plugin struct {
	mu      sync.RWMutex
	cfg     Config
	backend Backend
}

// New creates a new autostart Plugin configured with opts.
func New(opts ...Option) *Plugin {
	p := &Plugin{
		backend: defaultBackend(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns "autostart".
func (p *Plugin) Name() string {
	return PluginName
}

// Register binds all plugin:autostart|* commands onto app.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:autostart|* commands onto r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	return p.registerOn(r)
}

func (p *Plugin) registerOn(b plugin.CommandBinder) error {
	b.Bind(CmdEnable, p.handleEnable)
	b.Bind(CmdDisable, p.handleDisable)
	b.Bind(CmdIsEnabled, p.handleIsEnabled)
	return nil
}

func (p *Plugin) resolvedConfig() (Config, error) {
	p.mu.RLock()
	cfg := p.cfg
	cfg.Args = append([]string(nil), p.cfg.Args...)
	p.mu.RUnlock()

	if cfg.ExecutablePath == "" {
		exe, err := os.Executable()
		if err != nil {
			return Config{}, fmt.Errorf("%s: resolve executable: %v", plugin.ErrCodeInternal, err)
		}
		cfg.ExecutablePath = exe
	}
	if cfg.AppName == "" {
		base := filepath.Base(cfg.ExecutablePath)
		cfg.AppName = strings.TrimSuffix(base, filepath.Ext(base))
	}
	if cfg.Identifier == "" {
		cfg.Identifier = sanitizeIdentifier(cfg.AppName)
	}
	if cfg.Identifier == "" {
		return Config{}, fmt.Errorf("%s: autostart requires non-empty identifier", plugin.ErrCodeInvalidArgs)
	}
	return cfg, nil
}

// Enable registers the application to launch automatically at user login.
func (p *Plugin) Enable() error {
	cfg, err := p.resolvedConfig()
	if err != nil {
		return err
	}
	p.mu.RLock()
	b := p.backend
	p.mu.RUnlock()
	if b == nil {
		return fmt.Errorf("%s: autostart backend not configured", plugin.ErrCodeUnsupported)
	}
	return b.Enable(cfg)
}

// Disable removes the application from user login autostart.
func (p *Plugin) Disable() error {
	cfg, err := p.resolvedConfig()
	if err != nil {
		return err
	}
	p.mu.RLock()
	b := p.backend
	p.mu.RUnlock()
	if b == nil {
		return fmt.Errorf("%s: autostart backend not configured", plugin.ErrCodeUnsupported)
	}
	return b.Disable(cfg)
}

// IsEnabled reports whether autostart is currently enabled for the application.
func (p *Plugin) IsEnabled() (bool, error) {
	cfg, err := p.resolvedConfig()
	if err != nil {
		return false, err
	}
	p.mu.RLock()
	b := p.backend
	p.mu.RUnlock()
	if b == nil {
		return false, fmt.Errorf("%s: autostart backend not configured", plugin.ErrCodeUnsupported)
	}
	return b.IsEnabled(cfg)
}

func (p *Plugin) handleEnable(_ context.Context, _ json.RawMessage) (any, error) {
	return nil, p.Enable()
}

func (p *Plugin) handleDisable(_ context.Context, _ json.RawMessage) (any, error) {
	return nil, p.Disable()
}

func (p *Plugin) handleIsEnabled(_ context.Context, _ json.RawMessage) (any, error) {
	return p.IsEnabled()
}

// RenderLaunchAgentPlist formats a valid macOS LaunchAgent XML plist for cfg.
func RenderLaunchAgentPlist(cfg Config) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n")
	b.WriteString("<dict>\n")
	b.WriteString("\t<key>Label</key>\n")
	b.WriteString("\t<string>" + xmlEscape(cfg.Identifier) + "</string>\n")
	b.WriteString("\t<key>ProgramArguments</key>\n")
	b.WriteString("\t<array>\n")
	b.WriteString("\t\t<string>" + xmlEscape(cfg.ExecutablePath) + "</string>\n")
	for _, arg := range cfg.Args {
		b.WriteString("\t\t<string>" + xmlEscape(arg) + "</string>\n")
	}
	b.WriteString("\t</array>\n")
	b.WriteString("\t<key>RunAtLoad</key>\n")
	b.WriteString("\t<true/>\n")
	b.WriteString("\t<key>KeepAlive</key>\n")
	b.WriteString("\t<false/>\n")
	b.WriteString("</dict>\n")
	b.WriteString("</plist>\n")
	return b.String()
}

// RenderXDGDesktopEntry formats a standard XDG Autostart .desktop file for cfg.
func RenderXDGDesktopEntry(cfg Config) string {
	name := strings.TrimSpace(cfg.AppName)
	if name == "" {
		name = cfg.Identifier
	}
	execParts := make([]string, 0, 1+len(cfg.Args))
	execParts = append(execParts, quoteDesktopArg(cfg.ExecutablePath))
	for _, arg := range cfg.Args {
		execParts = append(execParts, quoteDesktopArg(arg))
	}
	var b strings.Builder
	b.WriteString("[Desktop Entry]\n")
	b.WriteString("Type=Application\n")
	b.WriteString("Version=1.0\n")
	b.WriteString("Name=" + sanitizeDesktopValue(name) + "\n")
	b.WriteString("Exec=" + strings.Join(execParts, " ") + "\n")
	b.WriteString("Terminal=false\n")
	b.WriteString("X-GNOME-Autostart-enabled=true\n")
	return b.String()
}

// FormatWindowsRunCommand formats a properly quoted Windows registry Run command string.
func FormatWindowsRunCommand(cfg Config) string {
	parts := make([]string, 0, 1+len(cfg.Args))
	parts = append(parts, quoteWindowsArg(cfg.ExecutablePath))
	for _, arg := range cfg.Args {
		parts = append(parts, quoteWindowsArg(arg))
	}
	return strings.Join(parts, " ")
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func sanitizeDesktopValue(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func quoteDesktopArg(arg string) string {
	if arg == "" {
		return `""`
	}
	needsQuote := strings.ContainsAny(arg, " \t\n\r\"'\\$`<>|&;()")
	if !needsQuote {
		return arg
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range arg {
		switch r {
		case '"', '\\', '$', '`':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func quoteWindowsArg(arg string) string {
	if arg == "" {
		return `""`
	}
	if !strings.ContainsAny(arg, " \t\"") {
		return arg
	}
	escaped := strings.ReplaceAll(arg, `"`, `\"`)
	return `"` + escaped + `"`
}

func sanitizeIdentifier(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-.")
}

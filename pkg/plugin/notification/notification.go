// Package notification implements Gouri's first-class desktop notification plugin
// with Tauri-compatible IPC commands and Zero-Cgo macOS dispatch.
package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

const (
	// PluginName is the identifier of the notification plugin.
	PluginName = "notification"
	// CmdNotify dispatches a desktop notification.
	CmdNotify = "plugin:notification|notify"
	// CmdIsPermissionGranted reports whether notification permission is granted.
	CmdIsPermissionGranted = "plugin:notification|is_permission_granted"
	// CmdRequestPermission requests notification permission and returns a PermissionState.
	CmdRequestPermission = "plugin:notification|request_permission"
)

// PermissionState represents the OS notification authorization state.
type PermissionState string

const (
	PermissionGranted PermissionState = "granted"
	PermissionDenied  PermissionState = "denied"
	PermissionDefault PermissionState = "default"
	// PermissionPrompt means the user has not decided yet, so asking would show a
	// prompt (Tauri's PermissionState::Prompt; the JS layer reports it as "default").
	PermissionPrompt PermissionState = "prompt"
)

// NotificationOptions describes a notification payload.
type NotificationOptions struct {
	ID       int    `json:"id,omitempty"`
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
	Sound    string `json:"sound,omitempty"`
	Icon     string `json:"icon,omitempty"`
}

// Backend abstracts OS-specific notification delivery and permission checks.
type Backend interface {
	Notify(ctx context.Context, opts NotificationOptions) error
	IsPermissionGranted(ctx context.Context) (bool, error)
	RequestPermission(ctx context.Context) (PermissionState, error)
}

// Option configures a notification Plugin.
type Option func(*Plugin)

// WithBackend injects a custom Backend implementation (useful for tests or custom dispatchers).
func WithBackend(backend Backend) Option {
	return func(p *Plugin) {
		if backend != nil {
			p.backend = backend
		}
	}
}

// WithIdentifier configures the application identifier used as the Windows
// Toast AppUserModelID (AUMID) when dispatching notifications.
func WithIdentifier(identifier string) Option {
	return func(p *Plugin) {
		p.identifier = strings.TrimSpace(identifier)
	}
}

type appIdentifierProvider interface {
	AppIdentifier() string
}

type identifierAwareBackend interface {
	SetIdentifier(identifier string)
}

// Plugin exposes plugin:notification|* commands over Gouri IPC.
type Plugin struct {
	backend    Backend
	identifier string
}

// New creates a new notification Plugin configured with opts.
func New(opts ...Option) *Plugin {
	p := &Plugin{
		backend: defaultBackend(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	if p.identifier != "" {
		if b, ok := p.backend.(identifierAwareBackend); ok {
			b.SetIdentifier(p.identifier)
		}
	}
	return p
}

// Name returns "notification".
func (p *Plugin) Name() string {
	return PluginName
}

// Register binds all plugin:notification|* commands onto app.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	if p.identifier == "" {
		if prov, ok := app.(appIdentifierProvider); ok {
			if id := strings.TrimSpace(prov.AppIdentifier()); id != "" {
				p.identifier = id
				if b, ok := p.backend.(identifierAwareBackend); ok {
					b.SetIdentifier(id)
				}
			}
		}
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:notification|* commands onto r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	return p.registerOn(r)
}

func (p *Plugin) registerOn(b plugin.CommandBinder) error {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdNotify, p.handleNotify)
	b.Bind(CmdIsPermissionGranted, p.handleIsPermissionGranted)
	b.Bind(CmdRequestPermission, p.handleRequestPermission)
	return nil
}

// Notify dispatches a notification directly from Go code.
func (p *Plugin) Notify(ctx context.Context, opts NotificationOptions) error {
	if strings.TrimSpace(opts.Title) == "" {
		return fmt.Errorf("%s: notification requires non-empty \"title\"", plugin.ErrCodeInvalidArgs)
	}
	if p.backend == nil {
		return fmt.Errorf("%s: notification backend is not configured", plugin.ErrCodeUnsupported)
	}
	return p.backend.Notify(ctx, opts)
}

// IsPermissionGranted reports whether notification permission is granted.
func (p *Plugin) IsPermissionGranted(ctx context.Context) (bool, error) {
	if p.backend == nil {
		return false, fmt.Errorf("%s: notification backend is not configured", plugin.ErrCodeUnsupported)
	}
	return p.backend.IsPermissionGranted(ctx)
}

// RequestPermission requests notification permission from the OS.
func (p *Plugin) RequestPermission(ctx context.Context) (PermissionState, error) {
	if p.backend == nil {
		return PermissionDenied, fmt.Errorf("%s: notification backend is not configured", plugin.ErrCodeUnsupported)
	}
	return p.backend.RequestPermission(ctx)
}

func (p *Plugin) handleNotify(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, fmt.Errorf("%s: notification requires options payload", plugin.ErrCodeInvalidArgs)
	}

	var envelope struct {
		Options *NotificationOptions `json:"options"`
		NotificationOptions
	}
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return nil, fmt.Errorf("%s: notification options: %v", plugin.ErrCodeInvalidArgs, err)
	}
	opts := envelope.NotificationOptions
	if envelope.Options != nil {
		opts = *envelope.Options
	}
	if err := p.Notify(ctx, opts); err != nil {
		return nil, err
	}
	return nil, nil
}

func (p *Plugin) handleIsPermissionGranted(ctx context.Context, _ json.RawMessage) (any, error) {
	return p.IsPermissionGranted(ctx)
}

func (p *Plugin) handleRequestPermission(ctx context.Context, _ json.RawMessage) (any, error) {
	state, err := p.RequestPermission(ctx)
	if err != nil {
		return nil, err
	}
	return string(state), nil
}

// BuildAppleScript formats a safe AppleScript `display notification` command string
// with all control characters and quotes escaped.
func BuildAppleScript(opts NotificationOptions) string {
	var b strings.Builder
	b.WriteString("display notification ")
	b.WriteString(quoteAppleScript(opts.Body))
	b.WriteString(" with title ")
	b.WriteString(quoteAppleScript(opts.Title))
	if strings.TrimSpace(opts.Subtitle) != "" {
		b.WriteString(" subtitle ")
		b.WriteString(quoteAppleScript(opts.Subtitle))
	}
	if strings.TrimSpace(opts.Sound) != "" {
		b.WriteString(" sound name ")
		b.WriteString(quoteAppleScript(opts.Sound))
	}
	return b.String()
}

func quoteAppleScript(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

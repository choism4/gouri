package plugin

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// CmdEventEmit broadcasts an event to all open windows via IPC.
	CmdEventEmit = "plugin:event|emit"
	// CmdEventEmitTo delivers an event to a specific window label (or broadcasts if empty/"*").
	CmdEventEmitTo = "plugin:event|emit_to"
)

// EventEmitter delivers global and targeted window events on behalf of plugin:event|*.
type EventEmitter interface {
	Emit(event string, payload any) error
	EmitTo(label string, event string, payload any) error
}

// EventOption configures an EventPlugin.
type EventOption func(*EventPlugin)

// WithEventPluginEmitter injects a custom EventEmitter for EventPlugin.
func WithEventPluginEmitter(emitter EventEmitter) EventOption {
	return func(p *EventPlugin) {
		if emitter != nil {
			p.emitter = emitter
		}
	}
}

// withEventController wires any controller (or app) implementing Emit/EmitTo into EventPlugin.
func withEventController(ctrl any) EventOption {
	return func(p *EventPlugin) {
		if ctrl != nil {
			p.ctrl = ctrl
		}
	}
}

// EventPlugin implements plugin:event|emit and plugin:event|emit_to so JS event.emit()
// and event.emitTo() broadcast across all application windows via the Go runtime.
type EventPlugin struct {
	emitter EventEmitter
	ctrl    any
}

// NewEventPlugin constructs an EventPlugin with optional emitter configuration.
func NewEventPlugin(opts ...EventOption) *EventPlugin {
	p := &EventPlugin{}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns the plugin identifier.
func (p *EventPlugin) Name() string {
	return "event"
}

// Register binds plugin:event|* commands onto app and falls back to app as the emitter.
func (p *EventPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	if p.emitter == nil && p.ctrl == nil {
		p.ctrl = app
	}
	p.bind(app)
	return nil
}

// RegisterOnRouter binds plugin:event|* commands onto an *ipc.Router.
func (p *EventPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	p.bind(r)
	return nil
}

func (p *EventPlugin) bind(b CommandBinder) {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdEventEmit, p.handleEmit)
	b.Bind(CmdEventEmitTo, p.handleEmitTo)
}

type eventEmitArgs struct {
	Event   string `json:"event"`
	Payload any    `json:"payload"`
}

type eventEmitToArgs struct {
	Target  any    `json:"target"`
	Label   string `json:"label"`
	Event   string `json:"event"`
	Payload any    `json:"payload"`
}

func (p *EventPlugin) handleEmit(_ context.Context, payload json.RawMessage) (any, error) {
	var args eventEmitArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "event emit options: %v", err)
	}
	event := strings.TrimSpace(args.Event)
	if event == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "event emit requires non-empty \"event\"")
	}
	if err := p.emit(event, args.Payload); err != nil {
		return nil, mapEventError("emit", "", err)
	}
	return nil, nil
}

func (p *EventPlugin) handleEmitTo(_ context.Context, payload json.RawMessage) (any, error) {
	var args eventEmitToArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "event emit_to options: %v", err)
	}
	event := strings.TrimSpace(args.Event)
	if event == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "event emit_to requires non-empty \"event\"")
	}
	target := resolveEventTarget(args.Target, args.Label)
	if err := p.emitTo(target, event, args.Payload); err != nil {
		return nil, mapEventError("emit_to", target, err)
	}
	return nil, nil
}

func (p *EventPlugin) emit(event string, payload any) error {
	if p.emitter != nil {
		return p.emitter.Emit(event, payload)
	}
	if e, ok := p.ctrl.(EventEmitter); ok {
		return e.Emit(event, payload)
	}
	if e, ok := p.ctrl.(interface{ Emit(string, any) error }); ok {
		return e.Emit(event, payload)
	}
	if e, ok := p.ctrl.(WindowEventController); ok {
		return e.EmitTo("", event, payload)
	}
	return codedErr(ErrCodeUnsupported, "event emitter is not configured")
}

func (p *EventPlugin) emitTo(target, event string, payload any) error {
	if p.emitter != nil {
		return p.emitter.EmitTo(target, event, payload)
	}
	if e, ok := p.ctrl.(EventEmitter); ok {
		return e.EmitTo(target, event, payload)
	}
	if e, ok := p.ctrl.(WindowEventController); ok {
		return e.EmitTo(target, event, payload)
	}
	if (target == "" || target == "*") && p.ctrl != nil {
		if e, ok := p.ctrl.(interface{ Emit(string, any) error }); ok {
			return e.Emit(event, payload)
		}
	}
	return codedErr(ErrCodeUnsupported, "event emitter does not support emit_to")
}

func resolveEventTarget(rawTarget any, fallbackLabel string) string {
	switch v := rawTarget.(type) {
	case string:
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	case map[string]any:
		if lbl, ok := v["label"].(string); ok {
			if trimmed := strings.TrimSpace(lbl); trimmed != "" {
				return trimmed
			}
		}
	}
	return strings.TrimSpace(fallbackLabel)
}

func mapEventError(op, target string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if strings.HasPrefix(msg, "ERR_") {
		return err
	}
	if target != "" && strings.Contains(strings.ToLower(msg), "not found") {
		return codedErrf(ErrCodeNotFound, "event %s %q: %v", op, target, err)
	}
	return codedErrf(ErrCodeInternal, "event %s: %v", op, err)
}

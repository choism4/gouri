package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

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

// eventTargetEmitter delivers to one kind of target, as the runtimes do.
type eventTargetEmitter interface {
	EmitToTarget(target ipc.EventTarget, event string, payload any) error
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

// EventPlugin implements plugin:event|listen, unlisten, emit and emit_to so JS event.emit()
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
	b.Bind(CmdEventEmit, p.handleEmit)
	b.Bind(CmdEventEmitTo, p.handleEmitTo)
	b.Bind(ipc.CmdEventListen, ipc.HandleEventListen)
	b.Bind(ipc.CmdEventUnlisten, ipc.HandleEventUnlisten)
}

type eventEmitArgs struct {
	Event   string `json:"event"`
	Payload any    `json:"payload"`
}

type eventEmitToArgs struct {
	Target  json.RawMessage `json:"target"`
	Label   *string         `json:"label"`
	Event   string          `json:"event"`
	Payload any             `json:"payload"`
}

func (p *EventPlugin) handleEmit(_ context.Context, payload json.RawMessage) (any, error) {
	var args eventEmitArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "event emit options: %v", err)
	}
	event, err := eventName(args.Event)
	if err != nil {
		return nil, err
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
	event, err := eventName(args.Event)
	if err != nil {
		return nil, err
	}
	target, err := resolveEventTarget(args)
	if err != nil {
		return nil, err
	}
	if err := p.emitTo(target, event, args.Payload); err != nil {
		return nil, mapEventError("emit_to", target.Label, err)
	}
	return nil, nil
}

// eventName refuses the names upstream refuses, and the empty one.
func eventName(event string) (string, error) {
	if event == "" {
		return "", codedErr(ErrCodeInvalidArgs, "event requires non-empty \"event\"")
	}
	if !ipc.IsEventNameValid(event) {
		return "", codedErr(ErrCodeInvalidArgs, "Event name must include only alphanumeric characters, `-`, `/`, `:` and `_`.")
	}
	return event, nil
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

func (p *EventPlugin) emitTo(target ipc.EventTarget, event string, payload any) error {
	if p.emitter != nil {
		if e, ok := p.emitter.(eventTargetEmitter); ok {
			return e.EmitToTarget(target, event, payload)
		}
		return p.emitter.EmitTo(target.Label, event, payload)
	}
	if e, ok := p.ctrl.(eventTargetEmitter); ok {
		return e.EmitToTarget(target, event, payload)
	}
	if e, ok := p.ctrl.(WindowEventController); ok {
		return e.EmitTo(target.Label, event, payload)
	}
	if target.Label == "" && p.ctrl != nil {
		if e, ok := p.ctrl.(interface{ Emit(string, any) error }); ok {
			return e.Emit(event, payload)
		}
	}
	return codedErr(ErrCodeUnsupported, "event emitter does not support emit_to")
}

// resolveEventTarget reads the EventTarget upstream sends, {kind, label}. Two forms
// of earlier Gouri versions are known as well: target is the plain label, or there
// is no target but a label; there "" and "*" mean everyone. All else is an error.
func resolveEventTarget(args eventEmitToArgs) (ipc.EventTarget, error) {
	invalid := func(msg any) (ipc.EventTarget, error) {
		return ipc.EventTarget{}, codedErrf(ErrCodeInvalidArgs, "invalid args `target` for command `emit_to`: %v", msg)
	}
	var label string
	switch raw := bytes.TrimSpace(args.Target); {
	case len(raw) == 0 && args.Label == nil:
		return invalid("command emit_to missing required key target")
	case len(raw) == 0:
		label = *args.Label
	case raw[0] == '"':
		if err := json.Unmarshal(raw, &label); err != nil {
			return invalid(err)
		}
	case raw[0] == '{':
		var t ipc.EventTarget
		if err := json.Unmarshal(raw, &t); err != nil {
			return invalid(err)
		}
		return t, nil
	default:
		return invalid("expected an event target, got " + string(raw))
	}
	if label == "" || label == "*" {
		return ipc.EventTarget{Kind: ipc.EventTargetAny}, nil
	}
	return ipc.EventTarget{Kind: ipc.EventTargetAnyLabel, Label: label}, nil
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

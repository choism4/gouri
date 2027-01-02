package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
)

// Structured deterministic error code prefixes for AI-agent and frontend diagnostics.
const (
	ErrCodeInvalidJSON    = "ERR_INVALID_JSON"
	ErrCodeUnknownCommand = "ERR_UNKNOWN_COMMAND"
	ErrCodeInvalidArgs    = "ERR_INVALID_ARGS"
	ErrCodeHandlerPanic   = "ERR_HANDLER_PANIC"
	ErrCodeInvalidTarget  = "ERR_INVALID_TARGET"
	ErrCodeNotFound       = "ERR_NOT_FOUND"
	ErrCodeInternal       = "ERR_INTERNAL"
)

// FallbackHandler handles IPC commands that have no explicitly registered handler on a Router.
// This enables dynamic dispatchers and Rung 2 native bridges to handle app-specific commands
// while keeping registered Go plugin handlers higher priority.
type FallbackHandler func(ctx context.Context, cmd string, args json.RawMessage) (any, error)

// CapabilityChecker validates whether an IPC command may execute in the caller's context.
// Returning a non-nil error rejects the call with ErrCodePermissionDenied before any handler runs.
type CapabilityChecker func(ctx context.Context, cmd string) error

// handlerTypes records compile-time argument and result types for commands
// registered via ipc.Handle*. Plain Bind leaves known false.
type handlerTypes struct {
	known     bool
	hasArgs   bool
	argsType  reflect.Type
	hasResult bool
	respType  reflect.Type
}

type routerCommandEntry struct {
	name string
	meta handlerTypes
}

// Router routes JSON-RPC style IPC commands to registered Go handlers.
type Router struct {
	mu         sync.RWMutex
	handlers   map[string]core.InvokeHandler
	types      map[string]handlerTypes
	fallback   FallbackHandler
	policy     *IPCPolicy
	capChecker CapabilityChecker
}

// NewRouter creates an initialized thread-safe IPC Router.
func NewRouter() *Router {
	return &Router{
		handlers: make(map[string]core.InvokeHandler),
		types:    make(map[string]handlerTypes),
	}
}

// Bind registers a command handler on the router. Empty command names or nil handlers are ignored.
// Binding over a command previously registered with Handle* clears its recorded type metadata.
func (r *Router) Bind(command string, handler core.InvokeHandler) {
	if r == nil || command == "" || handler == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.policy.registerPlugin(command) {
		return
	}
	if r.handlers == nil {
		r.handlers = make(map[string]core.InvokeHandler)
	}
	r.handlers[command] = handler
	delete(r.types, command)
}

func (r *Router) bindTyped(command string, handler core.InvokeHandler, meta handlerTypes) {
	if r == nil || command == "" || handler == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.policy.registerPlugin(command) {
		return
	}
	if r.handlers == nil {
		r.handlers = make(map[string]core.InvokeHandler)
	}
	if r.types == nil {
		r.types = make(map[string]handlerTypes)
	}
	r.handlers[command] = handler
	r.types[command] = meta
}

// Alias binds command to the handler that target has now, and reports whether
// there is one. A call of command is checked under that name only.
func (r *Router) Alias(command, target string) bool {
	if r == nil || command == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.policy.registerPlugin(command) {
		return false
	}
	handler := r.handlers[target]
	if handler == nil {
		return false
	}
	r.handlers[command] = handler
	if meta, ok := r.types[target]; ok {
		if r.types == nil {
			r.types = make(map[string]handlerTypes)
		}
		r.types[command] = meta
	} else {
		delete(r.types, command)
	}
	return true
}

// Unbind removes a registered command handler from the router.
func (r *Router) Unbind(command string) {
	if r == nil || command == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.handlers, command)
	delete(r.types, command)
}

func (r *Router) snapshotCommands() []routerCommandEntry {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	entries := make([]routerCommandEntry, 0, len(r.handlers))
	for cmd := range r.handlers {
		if strings.HasPrefix(cmd, "plugin:") || strings.HasPrefix(cmd, "__gouri") {
			continue
		}
		entries = append(entries, routerCommandEntry{
			name: cmd,
			meta: r.types[cmd],
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].name < entries[j].name
	})
	return entries
}

// SetFallback registers an optional fallback handler invoked when no exact command handler is bound.
// Passing nil clears the fallback handler.
func (r *Router) SetFallback(handler FallbackHandler) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fallback = handler
}

// SetPolicy configures the per-window and per-origin IPCPolicy enforced by Handle and HandleRaw.
// Passing nil clears it. A router without a policy uses the policy of the
// runtime that delivers the call; if there is none either, core and plugin
// commands are refused. AllowAll switches the checks off.
func (r *Router) SetPolicy(policy *IPCPolicy) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.policy = policy.Clone()
}

// Policy returns a copy of the active IPCPolicy configured on the router, or nil.
func (r *Router) Policy() *IPCPolicy {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.policy.Clone()
}

// SetCapabilityChecker registers a custom per-request capability validation callback.
// Passing nil clears the checker.
func (r *Router) SetCapabilityChecker(fn CapabilityChecker) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.capChecker = fn
}

// Has reports whether a command is currently registered on the router.
func (r *Router) Has(command string) bool {
	if r == nil || command == "" {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.handlers[command]
	return ok
}

// Commands returns all registered command names in deterministic sorted order.
func (r *Router) Commands() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	cmds := make([]string, 0, len(r.handlers))
	for cmd := range r.handlers {
		cmds = append(cmds, cmd)
	}
	sort.Strings(cmds)
	return cmds
}

// HandleWithOrigin dispatches req with natively-verified windowLabel and origin metadata.
func (r *Router) HandleWithOrigin(ctx context.Context, windowLabel, origin string, req core.InvokeRequest) core.InvokeResponse {
	ctx = WithNativeWindowLabel(ctx, normalizeWindowLabel(windowLabel))
	ctx = WithOrigin(ctx, origin)
	return r.Handle(ctx, req)
}

// Handle dispatches a parsed InvokeRequest to its registered handler with panic recovery.
func (r *Router) Handle(ctx context.Context, req core.InvokeRequest) core.InvokeResponse {
	resp, unhandled := r.handle(ctx, req)
	portcommand.Answered(ctx, req.Cmd, req.Args, resp.Error, unhandled)
	return resp
}

// handle says as well whether the command may run and there is no handler for it.
func (r *Router) handle(ctx context.Context, req core.InvokeRequest) (resp core.InvokeResponse, unhandled bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return codedErrorResponse(req.ID, ErrCodeInternal, "router is nil"), false
	}
	if req.Cmd == "" {
		return codedErrorResponse(req.ID, ErrCodeUnknownCommand, "command name must not be empty"), false
	}

	r.mu.RLock()
	handler, ok := r.handlers[req.Cmd]
	fallback := r.fallback
	policy := r.policy
	capChecker := r.capChecker
	r.mu.RUnlock()

	c := callerFromContext(ctx)
	call := runtimeCallFrom(ctx)
	if call.probe != nil {
		// The runtime asks for the decision about a command; nothing runs.
		_, _, err := authorizeAll(ctx, c, policy, call.probe.cmd)
		call.probe.reached, call.probe.err = true, err
		return core.NewInvokeResponse(req.ID, nil), false
	}
	// Remote content never reaches a handler unless a capability lists its
	// origin explicitly; this applies with or without a policy.
	policies, scope, err := authorizeAll(ctx, c, policy, req.Cmd)
	if err != nil {
		if len(policies) == 0 {
			slog.Default().Warn("ipc_permission_denied", "window", c.window, "cmd", req.Cmd, "error", err.Error())
		}
		return codedErrorResponse(req.ID, ErrCodePermissionDenied, err.Error()), false
	}
	if scope != nil {
		ctx = WithCommandScope(ctx, scope)
	}
	if len(policies) > 0 {
		ctx = context.WithValue(ctx, outerPoliciesKey{}, policies)
	}
	if capChecker != nil {
		if err := capChecker(ctx, req.Cmd); err != nil {
			return codedErrorResponse(req.ID, ErrCodePermissionDenied, err.Error()), false
		}
	}

	if !ok || handler == nil {
		if fallback == nil {
			return codedErrorResponse(req.ID, ErrCodeUnknownCommand, fmt.Sprintf("unknown command %q", req.Cmd)), true
		}
		handler = func(c context.Context, args json.RawMessage) (any, error) {
			return fallback(c, req.Cmd, args)
		}
	}

	defer func() {
		if rec := recover(); rec != nil {
			resp = codedErrorResponse(req.ID, ErrCodeHandlerPanic, fmt.Sprintf("command %q panicked: %v", req.Cmd, rec))
		}
	}()

	data, err := handler(ctx, req.Args)
	if err != nil {
		return portcommand.ErrorResponse(req.ID, err), false
	}
	return core.NewInvokeResponse(req.ID, NormalizeNilSlices(data)), false
}

// HandleRaw parses a raw JSON InvokeRequest payload and dispatches it through Handle.
func (r *Router) HandleRaw(ctx context.Context, raw []byte) core.InvokeResponse {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return codedErrorResponse("", ErrCodeInvalidJSON, "empty request payload")
	}

	var envelope struct {
		ID          string            `json:"id"`
		Cmd         string            `json:"cmd"`
		Args        json.RawMessage   `json:"args,omitempty"`
		WindowLabel string            `json:"windowLabel"`
		Headers     map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return codedErrorResponse(envelope.ID, ErrCodeInvalidJSON, err.Error())
	}
	if !HasNativeWindowLabel(ctx) && !hasWindowLabel(ctx) {
		ctx = WithWindowLabel(ctx, envelope.WindowLabel)
	}
	if len(envelope.Headers) > 0 {
		ctx = WithHeaders(ctx, envelope.Headers)
	}
	ctx = withPageCall(ctx)
	return r.Handle(ctx, core.InvokeRequest{
		ID:   envelope.ID,
		Cmd:  envelope.Cmd,
		Args: envelope.Args,
	})
}

// FormatResolveJS formats an InvokeResponse into a safe JavaScript call to
// window.__GOURI_INTERNALS__.resolve(...), escaping U+2028/U+2029 line terminators.
func FormatResolveJS(resp core.InvokeResponse) (string, error) {
	return FormatResolveJSWithStore(resp, nil)
}

// FormatEmitJS formats an event name and payload into a safe CustomEvent dispatch snippet.
func FormatEmitJS(event string, payload any) (string, error) {
	if strings.TrimSpace(event) == "" {
		return "", fmt.Errorf("%s: event name must not be empty", ErrCodeInvalidArgs)
	}
	eventNameJSON, err := marshalSafeJSJSON("gouri://" + event)
	if err != nil {
		return "", fmt.Errorf("%s: marshal event name: %w", ErrCodeInternal, err)
	}
	if payload != nil {
		payload = NormalizeNilSlices(payload)
	}
	payloadJSON, err := marshalSafeJSJSON(payload)
	if err != nil {
		return "", fmt.Errorf("%s: marshal event payload: %w", ErrCodeInternal, err)
	}
	var sb strings.Builder
	sb.Grow(len("window.dispatchEvent(new CustomEvent(, { detail:  }));") + len(eventNameJSON) + len(payloadJSON))
	sb.WriteString("window.dispatchEvent(new CustomEvent(")
	sb.WriteString(eventNameJSON)
	sb.WriteString(", { detail: ")
	sb.WriteString(payloadJSON)
	sb.WriteString(" }));")
	return sb.String(), nil
}

func codedErrorResponse(id, code, msg string) core.InvokeResponse {
	return core.InvokeResponse{
		ID:    id,
		OK:    false,
		Error: fmt.Sprintf("%s: %s", code, msg),
	}
}

func marshalSafeJSJSON(v any) (string, error) {
	return marshalSafeJSJSONWith(v, json.Marshal)
}

func marshalSafeJSJSONWith(v any, marshal func(any) ([]byte, error)) (string, error) {
	if raw, ok := unwrapRawMessage(v); ok {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			return "null", nil
		}
		if !json.Valid(trimmed) {
			_, err := json.Marshal(raw)
			return "", err
		}
		var sb strings.Builder
		sb.Grow(len(trimmed))
		writeJSSafeBytes(&sb, trimmed)
		return sb.String(), nil
	}
	b, err := marshal(v)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.Grow(len(b))
	writeJSSafeBytes(&sb, b)
	return sb.String(), nil
}

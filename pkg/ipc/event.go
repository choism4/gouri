package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/pkg/core"
)

// Commands with which a page starts and stops listening to events. The Router
// answers them itself, after its policy allowed them, when nothing else is
// bound to these names.
const (
	CmdEventListen   = "plugin:event|listen"
	CmdEventUnlisten = "plugin:event|unlisten"
)

type (
	// EventTarget is tauri's EventTarget: who an event is for, or whose events
	// a listener wants. {Kind: EventTargetAny} listens to everything.
	EventTarget = event.Target
	// EventTargetKind is the variant of an EventTarget.
	EventTargetKind = event.Kind
	// EventListeners keeps which page listens to which event. The zero value
	// is ready to use.
	EventListeners = event.Listeners
	// EventFilter decides which listeners get an event; nil means all.
	EventFilter = event.Filter
)

const (
	EventTargetAny           = event.KindAny
	EventTargetAnyLabel      = event.KindAnyLabel
	EventTargetApp           = event.KindApp
	EventTargetWindow        = event.KindWindow
	EventTargetWebview       = event.KindWebview
	EventTargetWebviewWindow = event.KindWebviewWindow
)

// CallerWebview is the web view a command came from.
type CallerWebview struct {
	Label  string
	Eval   func(js string) error
	Events *EventListeners
	// Resources is the table of this web view.
	Resources *ResourceTable
}

type callerWebviewContextKey struct{}

// WithCallerWebview stores the web view a command came from. Runtimes set it
// next to the native window label.
func WithCallerWebview(ctx context.Context, w CallerWebview) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, callerWebviewContextKey{}, w)
}

// CallerWebviewFromContext returns the web view a command came from.
func CallerWebviewFromContext(ctx context.Context) (CallerWebview, bool) {
	if ctx == nil {
		return CallerWebview{}, false
	}
	w, ok := ctx.Value(callerWebviewContextKey{}).(CallerWebview)
	return w, ok && w.Eval != nil
}

func eventCaller(ctx context.Context) (CallerWebview, error) {
	w, ok := CallerWebviewFromContext(ctx)
	if !ok || w.Events == nil {
		return w, fmt.Errorf("%s: the runtime gave no web view to deliver events to", ErrCodeInvalidTarget)
	}
	return w, nil
}

// HandleEventListen is plugin:event|listen {event, target, handler}: it
// registers a callback of the calling page and returns the event id.
func HandleEventListen(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct {
		Event   *event.Name  `json:"event"`
		Target  *EventTarget `json:"target"`
		Handler *uint32      `json:"handler"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, invalidEventArgs("listen", err.Error())
	}
	switch {
	case a.Event == nil:
		return nil, invalidEventArgs("listen", "missing required key event")
	case a.Event.String() == "":
		// Upstream registers it. No event can have that name here, see emit.
		return nil, invalidEventArgs("listen", "the event name is empty")
	case a.Target == nil:
		return nil, invalidEventArgs("listen", "missing required key target")
	case a.Handler == nil:
		return nil, invalidEventArgs("listen", "missing required key handler")
	}
	w, err := eventCaller(ctx)
	if err != nil {
		return nil, err
	}
	return w.Events.Listen(event.Webview{Label: w.Label, Eval: w.Eval}, *a.Event, *a.Target, uint64(*a.Handler))
}

// HandleEventUnlisten is plugin:event|unlisten {event, eventId}.
func HandleEventUnlisten(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct {
		Event   *event.Name `json:"event"`
		EventID *event.ID   `json:"eventId"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, invalidEventArgs("unlisten", err.Error())
	}
	if a.Event == nil {
		return nil, invalidEventArgs("unlisten", "missing required key event")
	}
	if a.EventID == nil {
		return nil, invalidEventArgs("unlisten", "missing required key eventId")
	}
	w, err := eventCaller(ctx)
	if err != nil {
		return nil, err
	}
	w.Events.Unlisten(*a.Event, *a.EventID)
	return nil, nil
}

func invalidEventArgs(cmd, msg string) error {
	return fmt.Errorf("%s: invalid args for command `%s`: %s", ErrCodeInvalidArgs, cmd, msg)
}

// BuiltinEventHandler returns the handler of a command the Router and the runtimes
// answer when an application bound nothing to it, or nil. Authorize the command first.
func BuiltinEventHandler(cmd string) core.InvokeHandler {
	switch cmd {
	case CmdEventListen:
		return HandleEventListen
	case CmdEventUnlisten:
		return HandleEventUnlisten
	}
	return nil
}

// EventFilterForTarget returns the listeners App::emit_to reaches.
func EventFilterForTarget(t EventTarget) EventFilter { return event.ToTarget(t) }

// EventFilterForNative returns the listeners that get an event the system sent
// about the window label.
func EventFilterForNative(name, label string) EventFilter {
	if strings.HasPrefix(name, "tauri://drag-") {
		return event.ToTarget(EventTarget{Kind: EventTargetAnyLabel, Label: label})
	}
	return event.ToWindow(label)
}

// HasListenerForNative is Window::has_js_listener: whether a page listens to the
// event name of the window label itself. Listeners to everything do not count.
func HasListenerForNative(l *EventListeners, name, label string) bool {
	n, err := event.NewName(name)
	return err == nil && l.HasJSListener(n, EventFilterForNative(name, label))
}

// EmitToListeners sends an event to the pages that registered a matching
// listener with plugin:event|listen, and to no others. A name upstream does not
// allow has no listeners, because listen refuses it.
func EmitToListeners(l *EventListeners, webviews []CallerWebview, name string, payload any, filter EventFilter) error {
	n, err := event.NewName(name)
	if err != nil {
		return nil
	}
	if payload != nil {
		payload = NormalizeNilSlices(payload)
	}
	js, err := marshalSafeJSJSON(payload)
	if err != nil {
		return fmt.Errorf("%s: marshal event payload: %w", ErrCodeInternal, err)
	}
	targets := make([]event.Webview, len(webviews))
	for i, w := range webviews {
		targets[i] = event.Webview{Label: w.Label, Eval: w.Eval}
	}
	return l.EmitJS(targets, event.EmitArgs{Event: n, Payload: js}, filter)
}

// IsEventNameValid reports whether upstream accepts the event name.
func IsEventNameValid(name string) bool {
	_, err := event.NewName(name)
	return err == nil
}

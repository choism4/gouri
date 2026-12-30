//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"reflect"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/event"
)

// Event is delivered to a native listener. Payload returns serialized JSON,
// including the surrounding quotes for a string. ID identifies the listener.
type Event = event.Event

// EventID can be passed to Unlisten on any handle of the same application.
type EventID = event.EventId

// Events uses the same registry as @tauri-apps/api/event. Listen and Once
// receive broadcasts and events sent to this handle's target. ListenAny
// and OnceAny also receive messages addressed to other targets.
//
// Emit and EmitTo serialize their payload. EmitStr and EmitStrTo expect
// already serialized JSON, for example an incoming Event's Payload().
// EmitFilter and EmitStrFilter apply a predicate to individual listener
// targets. An Any listener always receives the event, even with a filter
// that returns false. A nil filter broadcasts to every target. The filter
// runs during dispatch and must not modify the listener registry.
type Events interface {
	EventSource
	EmitTo(EventTarget, string, any) error
	EmitFilter(name string, payload any, filter func(EventTarget) bool) error
	EmitStrFilter(name, payload string, filter func(EventTarget) bool) error
	EmitStr(name, payload string) error
	EmitStrTo(target EventTarget, name, payload string) error
	Listen(string, func(Event)) (EventID, error)
	ListenAny(string, func(Event)) (EventID, error)
	Once(string, func(Event)) (EventID, error)
	OnceAny(string, func(Event)) (EventID, error)
	Unlisten(EventID)
}

// EventsFor returns the native Tauri event API for the running desktop
// application or a handle such as a WebviewWindow from GetWebviewWindow.
// Use it during or after setup. Keep the handle's original target so that
// a Window and a WebviewWindow with the same label remain distinct.
func EventsFor(source any) (Events, error) {
	if source == nil || (reflect.ValueOf(source).Kind() == reflect.Pointer && reflect.ValueOf(source).IsNil()) {
		return nil, errors.New("events: missing desktop handle")
	}
	if app, ok := source.(interface{ TauriHandle() any }); ok {
		h, _ := app.TauriHandle().(*tauri.AppHandle)
		if h == nil {
			return nil, errors.New("events: application is not running")
		}
		return h, nil
	}
	if h, ok := source.(Events); ok {
		return h, nil
	}
	return nil, errors.New("events: expected a desktop application or event handle")
}

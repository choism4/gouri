//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"fmt"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/event"
)

// EventTarget is the same tagged target accepted by Tauri's event plugin
// and by migrated commands with a tauricmd.EventTarget parameter.
type EventTarget = event.EventTarget

const (
	TargetAny           = event.TargetAny
	TargetAnyLabel      = event.TargetAnyLabel
	TargetApp           = event.TargetApp
	TargetWindow        = event.TargetWindow
	TargetWebview       = event.TargetWebview
	TargetWebviewWindow = event.TargetWebviewWindow
)

// EventSource can be the running application, a menu or tray app handle,
// or a window passed to an OnMenuEvent callback.
type EventSource interface {
	Emit(name string, payload any) error
}

// EmitTo delivers through Tauri's listener registry. A string selects a
// label, including the literal labels "" and "*". Use EventTarget with
// Kind TargetAny to broadcast. Sending to no listeners is successful.
func EmitTo[T string | EventTarget](source EventSource, to T, name string, payload any) error {
	var target EventTarget
	switch t := any(to).(type) {
	case string:
		target = event.TargetOfLabeled(t)
	case EventTarget:
		target = t
		switch target.Kind {
		case TargetAny, TargetApp:
			target.Label = ""
		case TargetAnyLabel, TargetWindow, TargetWebview, TargetWebviewWindow:
		default:
			return fmt.Errorf("emit_to: unknown target kind %q", target.Kind)
		}
	}
	if app, ok := source.(interface{ TauriHandle() any }); ok {
		h, _ := app.TauriHandle().(*tauri.AppHandle)
		if h == nil {
			return errors.New("emit_to: application is not running")
		}
		return h.EmitTo(target, name, payload)
	}
	if e, ok := source.(interface {
		EmitTo(EventTarget, string, any) error
	}); ok {
		return e.EmitTo(target, name, payload)
	}
	return errors.New("emit_to: expected a desktop application or event handler")
}

// EmitFilter delivers through Tauri's listener registry to every listener
// whose EventTarget satisfies filter. Passing a nil filter broadcasts to all
// listeners, like Emit. Sending to no listeners is successful.
func EmitFilter(source EventSource, name string, payload any, filter func(EventTarget) bool) error {
	if app, ok := source.(interface{ TauriHandle() any }); ok {
		h, _ := app.TauriHandle().(*tauri.AppHandle)
		if h == nil {
			return errors.New("emit_filter: application is not running")
		}
		return h.EmitFilter(name, payload, filter)
	}
	if e, ok := source.(interface {
		EmitFilter(string, any, func(EventTarget) bool) error
	}); ok {
		return e.EmitFilter(name, payload, filter)
	}
	return errors.New("emit_filter: expected a desktop application or event handler")
}

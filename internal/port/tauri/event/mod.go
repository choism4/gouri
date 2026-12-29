// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/event/mod.rs.
//
// Upstream quirks preserved verbatim:
// - EmitJSScript interpolates emitArgs.Payload directly as raw JS (no U+2028/U+2029 escaping).
// - EventInitializationScript uses `|| []` fallback and mutates `eventData.id = id` in place.
// - UnlistenJSScript calls unregisterCallback(listener.handlerId) without deleting the entry.
// - EventTarget uses serde's internally tagged enum rules
//   (exact field casing, duplicate consumed field rejection, extra fields ignored on unit variants,
//   and sequence forms ["Any"] / ["Window","x"]).

package event

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// EventId mirrors tauri::EventId (u32).
type EventId = uint32

// CallbackFn mirrors tauri::ipc::CallbackFn(u32).
type CallbackFn uint32

// EventTargetKind identifies the tagged variant of EventTarget (#[serde(tag = "kind")]).
type EventTargetKind string

const (
	TargetAny           EventTargetKind = "Any"
	TargetAnyLabel      EventTargetKind = "AnyLabel"
	TargetApp           EventTargetKind = "App"
	TargetWindow        EventTargetKind = "Window"
	TargetWebview       EventTargetKind = "Webview"
	TargetWebviewWindow EventTargetKind = "WebviewWindow"
)

// EventTarget mirrors tauri::EventTarget.
type EventTarget struct {
	Kind  EventTargetKind
	Label string
}

func TargetOfAny() EventTarget { return EventTarget{Kind: TargetAny} }
func TargetOfApp() EventTarget { return EventTarget{Kind: TargetApp} }
func TargetOfLabeled(label string) EventTarget {
	return EventTarget{Kind: TargetAnyLabel, Label: label}
}
func TargetOfWindow(label string) EventTarget  { return EventTarget{Kind: TargetWindow, Label: label} }
func TargetOfWebview(label string) EventTarget { return EventTarget{Kind: TargetWebview, Label: label} }
func TargetOfWebviewWindow(label string) EventTarget {
	return EventTarget{Kind: TargetWebviewWindow, Label: label}
}

// ParseEventTarget mirrors FromStr / From<&str> for EventTarget (always AnyLabel).
func ParseEventTarget(s string) EventTarget {
	return TargetOfLabeled(s)
}

// MarshalJSON matches #[serde(tag = "kind")] using the shared serde_json-compatible
// serializer (no HTML escaping of <, >, &, literal U+2028/U+2029).
func (t EventTarget) MarshalJSON() ([]byte, error) {
	switch t.Kind {
	case TargetAny, TargetApp:
		s, err := serdejson.Marshal(struct {
			Kind EventTargetKind `json:"kind"`
		}{Kind: t.Kind})
		return []byte(s), err
	case TargetAnyLabel, TargetWindow, TargetWebview, TargetWebviewWindow:
		s, err := serdejson.Marshal(struct {
			Kind  EventTargetKind `json:"kind"`
			Label string          `json:"label"`
		}{Kind: t.Kind, Label: t.Label})
		return []byte(s), err
	default:
		return nil, fmt.Errorf("unknown EventTarget kind %q", t.Kind)
	}
}

// UnmarshalJSON mirrors #[serde(tag = "kind")]. For positional variants
// the label is decoded before serde checks for unconsumed elements.
func (t *EventTarget) UnmarshalJSON(data []byte) error {
	tree, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return t.UnmarshalTauriValue(ipc.JSONValue{Value: tree})
}

// UnmarshalTauriValue also accepts an already parsed application command.
func (t *EventTarget) UnmarshalTauriValue(input ipc.JSONValue) error {
	tree := input.Value
	var err error
	if n, ok := tree.(serdejson.Number); ok {
		tree, err = n.VisitAny("internally tagged enum EventTarget")
		if err != nil {
			return err
		}
	}
	var tag any
	var fields *serdejson.Object
	var tail []any
	switch v := tree.(type) {
	case *serdejson.Object:
		var ok bool
		tag, fields, ok, err = serdejson.TakeTag(v, "kind")
		if err != nil {
			return err
		}
		value, err := serdejson.BufferContent(fields)
		if err != nil {
			return err
		}
		fields = value.(*serdejson.Object)
		if !ok {
			return fmt.Errorf("missing field `kind`")
		}
	case []any:
		if len(v) == 0 {
			return fmt.Errorf("missing field `kind`")
		}
		value, err := serdejson.BufferContent(v[1:])
		if err != nil {
			return err
		}
		tag, tail = v[0], value.([]any)
	default:
		return ipc.InvalidType(tree, "internally tagged enum EventTarget")
	}
	kind, ok := tag.(string)
	if !ok {
		return ipc.InvalidType(tag, "variant identifier")
	}
	target := EventTarget{Kind: EventTargetKind(kind)}
	switch target.Kind {
	case TargetAny, TargetApp:
		if len(tail) > 0 {
			return fmt.Errorf("invalid length %d, expected 0 elements in sequence", len(tail))
		}
	case TargetAnyLabel, TargetWindow, TargetWebview, TargetWebviewWindow:
		var label any
		if fields != nil {
			m, err := serdejson.Struct(fields, serdejson.Field{Name: "label"})
			if err != nil {
				return err
			}
			label = m["label"]
		} else if len(tail) == 0 {
			return fmt.Errorf("invalid length 0, expected struct variant EventTarget::%s with 1 element", kind)
		} else {
			label = tail[0]
		}
		if err := ipc.DecodeValue(label, &target.Label); err != nil {
			return err
		}
		if len(tail) > 1 {
			return fmt.Errorf("invalid length %d, expected 1 element in sequence", len(tail))
		}
	default:
		return fmt.Errorf("unknown variant `%s`, expected one of `Any`, `AnyLabel`, `App`, `Window`, `Webview`, `WebviewWindow`", kind)
	}
	*t = target
	return nil
}

// EmitArgs mirrors tauri::event::EmitArgs.
type EmitArgs struct {
	Event   EventName
	Payload string
}

// NewEmitArgs mirrors EmitArgs::new using the shared serde_json-compatible
// serializer (no HTML escaping of <, >, &, literal U+2028/U+2029, []byte as
// number array like Vec<u8>, floats formatted as 1.0 / -0.0 / exponents).
func NewEmitArgs(event EventName, payload any) (EmitArgs, error) {
	s, err := serdejson.Marshal(payload)
	if err != nil {
		return EmitArgs{}, err
	}
	return EmitArgs{Event: event, Payload: s}, nil
}

// NewEmitArgsStr mirrors EmitArgs::new_str.
func NewEmitArgsStr(event EventName, payload string) EmitArgs {
	return EmitArgs{Event: event, Payload: payload}
}

// Event mirrors tauri::Event.
type Event struct {
	id   EventId
	data string
}

func newEvent(id EventId, data string) Event {
	return Event{id: id, data: data}
}

// ID mirrors Event::id.
func (e Event) ID() EventId { return e.id }

// Payload mirrors Event::payload.
func (e Event) Payload() string { return e.data }

// ListenJSScript translates src/event/mod.rs::listen_js_script verbatim.
func ListenJSScript(
	listenersObjectName string,
	serializedTarget string,
	event EventName,
	eventID EventId,
	handler CallbackFn,
) string {
	return fmt.Sprintf(
		`(function () {
      if (window['%s'] === void 0) {
        Object.defineProperty(window, '%s', { value: Object.create(null) });
      }
      if (window['%s']['%s'] === void 0) {
        Object.defineProperty(window['%s'], '%s', { value: Object.create(null) });
      }
      const eventListeners = window['%s']['%s']
      const listener = {
        target: %s,
        handlerId: %d
      };
      Object.defineProperty(eventListeners, '%d', { value: listener, configurable: true });
    })()
  `,
		listenersObjectName,
		listenersObjectName,
		listenersObjectName, event,
		listenersObjectName, event,
		listenersObjectName, event,
		serializedTarget,
		uint32(handler),
		eventID,
	)
}

// EmitJSScript translates src/event/mod.rs::emit_js_script verbatim.
func EmitJSScript(eventEmitFunctionName string, emitArgs EmitArgs, serializedIDs string) string {
	return fmt.Sprintf(
		"(function () { const fn = window['%s']; fn && fn({event: '%s', payload: %s}, %s) })()",
		eventEmitFunctionName,
		emitArgs.Event,
		emitArgs.Payload,
		serializedIDs,
	)
}

// UnlistenJSScript translates src/event/mod.rs::unlisten_js_script verbatim.
func UnlistenJSScript(listenersObjectName, eventArg, eventIDArg string) string {
	return fmt.Sprintf(
		`(function () {
        const listeners = (window['%s'] || {})[%s]
        if (listeners) {
          const listener = listeners[%s]
          if (listener) {
            window.__TAURI_INTERNALS__.unregisterCallback(listener.handlerId)
          }
        }
      })()
    `,
		listenersObjectName,
		eventArg,
		eventIDArg,
	)
}

// EventInitializationScript translates src/event/mod.rs::event_initialization_script verbatim.
func EventInitializationScript(functionName, listeners string) string {
	return fmt.Sprintf(
		`Object.defineProperty(window, '%s', {
      value: function (eventData, ids) {
        const listeners = (window['%s'] && window['%s'][eventData.event]) || []
        for (const id of ids) {
          const listener = listeners[id]
          if (listener) {
            eventData.id = id
            window.__TAURI_INTERNALS__.runCallback(listener.handlerId, eventData)
          }
        }
      }
    });
  `,
		functionName,
		listeners,
		listeners,
	)
}

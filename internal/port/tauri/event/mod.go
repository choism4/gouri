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

package event

import (
	"bytes"
	"encoding/json"
	"fmt"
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

// MarshalJSON matches #[serde(tag = "kind")].
func (t EventTarget) MarshalJSON() ([]byte, error) {
	switch t.Kind {
	case TargetAny, TargetApp:
		return json.Marshal(struct {
			Kind EventTargetKind `json:"kind"`
		}{Kind: t.Kind})
	case TargetAnyLabel, TargetWindow, TargetWebview, TargetWebviewWindow:
		return json.Marshal(struct {
			Kind  EventTargetKind `json:"kind"`
			Label string          `json:"label"`
		}{Kind: t.Kind, Label: t.Label})
	default:
		return nil, fmt.Errorf("unknown EventTarget kind %q", t.Kind)
	}
}

// UnmarshalJSON matches #[serde(tag = "kind")].
func (t *EventTarget) UnmarshalJSON(data []byte) error {
	var raw struct {
		Kind  EventTargetKind `json:"kind"`
		Label *string         `json:"label"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Kind {
	case TargetAny, TargetApp:
		*t = EventTarget{Kind: raw.Kind}
		return nil
	case TargetAnyLabel, TargetWindow, TargetWebview, TargetWebviewWindow:
		if raw.Label == nil {
			return fmt.Errorf("missing field `label` for EventTarget kind %q", raw.Kind)
		}
		*t = EventTarget{Kind: raw.Kind, Label: *raw.Label}
		return nil
	default:
		return fmt.Errorf("unknown variant `%s` for EventTarget", raw.Kind)
	}
}

// EmitArgs mirrors tauri::event::EmitArgs.
type EmitArgs struct {
	Event   EventName
	Payload string
}

// NewEmitArgs mirrors EmitArgs::new using serde_json-compatible serialization
// (no HTML escaping of <, >, &, no trailing newline).
func NewEmitArgs(event EventName, payload any) (EmitArgs, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		return EmitArgs{}, err
	}
	raw := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	raw = unescapeLineSeparators(raw)
	return EmitArgs{Event: event, Payload: string(raw)}, nil
}

func unescapeLineSeparators(in []byte) []byte {
	if !bytes.Contains(in, []byte(`\u202`)) {
		return in
	}
	var out bytes.Buffer
	out.Grow(len(in))
	for i := 0; i < len(in); i++ {
		if in[i] == '\\' && i+1 < len(in) {
			if in[i+1] == '\\' {
				out.WriteByte('\\')
				out.WriteByte('\\')
				i++
				continue
			}
			if i+5 < len(in) && in[i+1] == 'u' && in[i+2] == '2' && in[i+3] == '0' && in[i+4] == '2' {
				switch in[i+5] {
				case '8':
					out.WriteString("\u2028")
					i += 5
					continue
				case '9':
					out.WriteString("\u2029")
					i += 5
					continue
				}
			}
		}
		out.WriteByte(in[i])
	}
	return out.Bytes()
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

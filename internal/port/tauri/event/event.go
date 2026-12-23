// Package event is the event part of tauri 2.12.7: src/event/mod.rs,
// src/event/event_name.rs, src/event/listener.rs and the emit functions of
// src/manager/mod.rs. It has the listeners a page registers; Gouri has no
// listeners on the Go side, so that half is not here.
package event

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// Names of the properties the scripts below put on window.
const (
	FunctionName        = "__internal_unstable_listeners_function_id__"
	ListenersObjectName = "__internal_unstable_listeners_object_id__"
)

// ID is tauri::EventId.
type ID = uint32

// Name is tauri::EventName: a checked event name.
type Name struct{ s string }

func isNameValid(event string) bool {
	for _, c := range event {
		if !(unicode.IsLetter(c) || unicode.IsNumber(c) || c == '-' || c == '/' || c == ':' || c == '_') {
			return false
		}
	}
	return true
}

// NewName checks event as EventName::new does.
func NewName(event string) (Name, error) {
	if !isNameValid(event) {
		return Name{}, fmt.Errorf("only alphanumeric, '-', '/', ':', '_' permitted for event names: %q", event)
	}
	return Name{event}, nil
}

func (n Name) String() string { return n.s }

// UnmarshalJSON is the Deserialize implementation of EventName.
func (n *Name) UnmarshalJSON(b []byte) error {
	var s *string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s == nil {
		return errors.New("invalid type: null, expected a string")
	}
	if !isNameValid(*s) {
		return errors.New("Event name must include only alphanumeric characters, `-`, `/`, `:` and `_`.") //nolint:staticcheck // upstream text
	}
	n.s = *s
	return nil
}

// Kind is the variant of a Target, spelled as serde writes the tag.
type Kind string

const (
	KindAny           Kind = "Any"
	KindAnyLabel      Kind = "AnyLabel"
	KindApp           Kind = "App"
	KindWindow        Kind = "Window"
	KindWebview       Kind = "Webview"
	KindWebviewWindow Kind = "WebviewWindow"
)

// Target is tauri::EventTarget.
type Target struct {
	Kind  Kind
	Label string // empty for Any and App
}

func (t Target) labelled() bool { return t.Kind != KindAny && t.Kind != KindApp }

// MarshalJSON writes the enum as serde does with #[serde(tag = "kind")].
func (t Target) MarshalJSON() ([]byte, error) {
	if !t.labelled() {
		return json.Marshal(struct {
			Kind Kind `json:"kind"`
		}{t.Kind})
	}
	return json.Marshal(struct {
		Kind  Kind   `json:"kind"`
		Label string `json:"label"`
	}{t.Kind, t.Label})
}

// UnmarshalJSON reads the enum as serde does with #[serde(tag = "kind")].
func (t *Target) UnmarshalJSON(b []byte) error {
	var raw struct {
		Kind  *Kind   `json:"kind"`
		Label *string `json:"label"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if raw.Kind == nil {
		return errors.New("missing field `kind`")
	}
	switch *raw.Kind {
	case KindAny, KindApp:
		*t = Target{Kind: *raw.Kind}
	case KindAnyLabel, KindWindow, KindWebview, KindWebviewWindow:
		if raw.Label == nil {
			return errors.New("missing field `label`")
		}
		*t = Target{Kind: *raw.Kind, Label: *raw.Label}
	default:
		return fmt.Errorf("unknown variant `%s`, expected one of `Any`, `AnyLabel`, `App`, `Window`, `Webview`, `WebviewWindow`", *raw.Kind)
	}
	return nil
}

// Filter decides whether a listener with this target gets an event.
type Filter func(candidate Target) bool

// matchAnyOrFilter: a listener of Any gets every event, also a targeted one.
func matchAnyOrFilter(t Target, f Filter) bool {
	return t.Kind == KindAny || f == nil || f(t)
}

// ToTarget is the filter of AppManager::emit_to. It is nil for Any, which
// reaches every listener.
func ToTarget(target Target) Filter {
	if target.Kind == KindAny {
		return nil
	}
	return func(c Target) bool {
		switch target.Kind {
		case KindAnyLabel:
			return c.labelled() && c.Label == target.Label
		case KindWindow, KindWebview, KindWebviewWindow:
			return (c.Kind == KindAnyLabel || c.Kind == target.Kind) && c.Label == target.Label
		}
		return c == target
	}
}

// ToWindow is the filter of Window::emit_to_window, used for the window events
// (moved, resized, focus, close requested, destroyed, scale, theme).
func ToWindow(label string) Filter {
	return func(c Target) bool {
		return (c.Kind == KindWindow || c.Kind == KindWebviewWindow) && c.Label == label
	}
}

// EmitArgs is an event with its payload already written as JSON.
type EmitArgs struct {
	Event   Name
	Payload string
}

func listenScript(target []byte, event Name, id ID, handler uint64) string {
	return fmt.Sprintf(`(function () {
  if (window['%[1]s'] === void 0) {
    Object.defineProperty(window, '%[1]s', { value: Object.create(null) });
  }
  if (window['%[1]s']['%[2]s'] === void 0) {
    Object.defineProperty(window['%[1]s'], '%[2]s', { value: Object.create(null) });
  }
  const eventListeners = window['%[1]s']['%[2]s']
  const listener = {
    target: %[3]s,
    handlerId: %[4]d
  };
  Object.defineProperty(eventListeners, '%[5]d', { value: listener, configurable: true });
})()`, ListenersObjectName, event, scriptSafe(target), handler, id)
}

func emitScript(args EmitArgs, ids []ID) string {
	var sb strings.Builder
	for i, id := range ids {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(strconv.FormatUint(uint64(id), 10))
	}
	return fmt.Sprintf("(function () { const fn = window['%s']; fn && fn({event: '%s', payload: %s}, [%s]) })()",
		FunctionName, args.Event, scriptSafe([]byte(args.Payload)), sb.String())
}

// scriptSafe keeps JSON a valid script in engines where U+2028 and U+2029 end a line.
func scriptSafe(b []byte) []byte {
	b = bytes.ReplaceAll(b, []byte("\u2028"), []byte(`\u2028`))
	return bytes.ReplaceAll(b, []byte("\u2029"), []byte(`\u2029`))
}

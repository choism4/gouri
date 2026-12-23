// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/event/plugin.rs and src/event/init.js.
//
// App/Webview/Plugin Builder types are not yet translated; small interfaces
// represent the four commands (listen, unlisten, emit, emit_to) and the rendered
// init script.

package event

import "encoding/json"

// PluginWebview is the minimal subset of tauri::Webview used by src/event/plugin.rs.
type PluginWebview interface {
	ListenJS(event EventName, target EventTarget, handler CallbackFn) (EventId, error)
	UnlistenJS(event EventName, eventID EventId) error
}

// PluginApp is the minimal subset of tauri::AppHandle used by src/event/plugin.rs.
type PluginApp interface {
	Emit(event string, payload json.RawMessage) error
	EmitTo(target EventTarget, event string, payload json.RawMessage) error
}

// PluginListen mirrors event::plugin::listen.
func PluginListen(webview PluginWebview, event EventName, target EventTarget, handler CallbackFn) (EventId, error) {
	return webview.ListenJS(event, target, handler)
}

// PluginUnlisten mirrors event::plugin::unlisten.
func PluginUnlisten(webview PluginWebview, event EventName, eventID EventId) error {
	return webview.UnlistenJS(event, eventID)
}

// PluginEmit mirrors event::plugin::emit.
func PluginEmit(app PluginApp, event EventName, payload json.RawMessage) error {
	return app.Emit(event.AsStr(), payload)
}

// PluginEmitTo mirrors event::plugin::emit_to.
func PluginEmitTo(app PluginApp, target EventTarget, event EventName, payload json.RawMessage) error {
	return app.EmitTo(target, event.AsStr(), payload)
}

// PluginInitScript mirrors the rendered src/event/init.js produced by event::plugin::init.
func PluginInitScript(listeners *Listeners) string {
	unregisterFn := "(event, eventId) => " + UnlistenJSScript(listeners.ListenersObjectName(), "event", "eventId")
	return `// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

// eslint-disable-next-line
Object.defineProperty(window, '__TAURI_EVENT_PLUGIN_INTERNALS__', {
  value: {
    unregisterListener: ` + unregisterFn + `
  }
})
`
}

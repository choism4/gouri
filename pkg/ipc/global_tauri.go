package ipc

import _ "embed"

// global_tauri.js is generated from js/@gouri-apps/tauri-compat by
// internal/jsbundle; regenerate it with
//
//	GOURI_UPDATE_GLOBAL_TAURI=1 go test -run TestGlobalTauriScriptIsGenerated ./pkg/ipc
//
//go:embed global_tauri.js
var globalTauriScript string

// GlobalTauriNamespace is one property of window.__TAURI__: Key is upstream's
// name, Module the compat module behind it. Plugin namespaces are defined like
// a plugin's api-iife.js (non-enumerable, read-only).
type GlobalTauriNamespace struct {
	Key    string
	Module string
	Plugin bool
}

// GlobalTauriNamespaces lists window.__TAURI__'s properties in Tauri v2's
// layout: bundle.global.js's core modules and the api-iife.js property of each
// plugin Gouri ships. @tauri-apps/api/image and /mocks have no Gouri module.
var GlobalTauriNamespaces = []GlobalTauriNamespace{
	{Key: "app", Module: "app.js"},
	{Key: "core", Module: "core.js"},
	{Key: "dpi", Module: "dpi.js"},
	{Key: "event", Module: "event.js"},
	{Key: "menu", Module: "menu.js"},
	{Key: "path", Module: "path.js"},
	{Key: "tray", Module: "tray.js"},
	{Key: "webview", Module: "webview.js"},
	{Key: "webviewWindow", Module: "webviewWindow.js"},
	{Key: "window", Module: "window.js"},
	{Key: "autostart", Module: "plugin-autostart.js", Plugin: true},
	{Key: "clipboardManager", Module: "plugin-clipboard.js", Plugin: true},
	{Key: "deepLink", Module: "plugin-deep-link.js", Plugin: true},
	{Key: "dialog", Module: "plugin-dialog.js", Plugin: true},
	{Key: "fs", Module: "plugin-fs.js", Plugin: true},
	{Key: "globalShortcut", Module: "plugin-global-shortcut.js", Plugin: true},
	{Key: "http", Module: "plugin-http.js", Plugin: true},
	{Key: "log", Module: "plugin-log.js", Plugin: true},
	{Key: "notification", Module: "plugin-notification.js", Plugin: true},
	{Key: "opener", Module: "plugin-opener.js", Plugin: true},
	{Key: "os", Module: "plugin-os.js", Plugin: true},
	{Key: "process", Module: "plugin-process.js", Plugin: true},
	{Key: "shell", Module: "plugin-shell.js", Plugin: true},
	{Key: "sql", Module: "plugin-sql.js", Plugin: true},
	{Key: "store", Module: "plugin-store.js", Plugin: true},
	{Key: "updater", Module: "plugin-updater.js", Plugin: true},
	{Key: "upload", Module: "plugin-upload.js", Plugin: true},
	{Key: "windowState", Module: "plugin-window-state.js", Plugin: true},
}

// GlobalTauriScript returns the script that defines window.__TAURI__ when
// app.withGlobalTauri is true, the way Tauri injects bundle.global.js and the
// plugins' api-iife.js: at document start, in the main frame only, after the
// IPC internals. It only reads __TAURI_INTERNALS__ when an API is called.
func GlobalTauriScript() string {
	return globalTauriScript
}

// PrependGlobalTauri returns a copy of initScripts with GlobalTauriScript in
// front when enabled (app.withGlobalTauri). Runtimes call it where they copy
// the app's init scripts, so window.__TAURI__ follows the IPC internals and
// precedes app scripts, as in Tauri.
func PrependGlobalTauri(enabled bool, initScripts []string) []string {
	out := make([]string, 0, len(initScripts)+1)
	if enabled {
		out = append(out, GlobalTauriScript())
	}
	return append(out, initScripts...)
}

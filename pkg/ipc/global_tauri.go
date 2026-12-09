package ipc

import (
	"fmt"
	"sync"

	"github.com/choism4/gouri/internal/jsbundle"
	compatassets "github.com/choism4/gouri/pkg/migrate/compat_assets"
)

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
	{Key: "log", Module: "plugin-log.js", Plugin: true},
	{Key: "notification", Module: "plugin-notification.js", Plugin: true},
	{Key: "opener", Module: "plugin-opener.js", Plugin: true},
	{Key: "os", Module: "plugin-os.js", Plugin: true},
	{Key: "process", Module: "plugin-process.js", Plugin: true},
	{Key: "shell", Module: "plugin-shell.js", Plugin: true},
	{Key: "sql", Module: "plugin-sql.js", Plugin: true},
	{Key: "updater", Module: "plugin-updater.js", Plugin: true},
	{Key: "windowState", Module: "plugin-window-state.js", Plugin: true},
}

// GlobalTauriScript returns the script that defines window.__TAURI__ when
// app.withGlobalTauri is true, the way Tauri injects bundle.global.js and the
// plugins' api-iife.js: at document start, in the main frame only, after the
// IPC internals. It only reads __TAURI_INTERNALS__ when an API is called.
//
// The script is bundled from the embedded compat modules the first time it is
// needed and reused for the rest of the process, so it is never out of date
// with them and never merged by hand. The embedded modules always bundle (the
// pkg/ipc tests build the same script); if they ever did not, that is a build
// defect and GlobalTauriScript panics with the bundler's error.
func GlobalTauriScript() string {
	globalTauri.once.Do(func() {
		globalTauri.script, globalTauri.err = bundleGlobalTauri()
	})
	if globalTauri.err != nil {
		panic(fmt.Sprintf("ipc: bundling window.__TAURI__ from the embedded compat modules: %v", globalTauri.err))
	}
	return globalTauri.script
}

var globalTauri struct {
	once   sync.Once
	script string
	err    error
}

func bundleGlobalTauri() (string, error) {
	ns := make([]jsbundle.Namespace, 0, len(GlobalTauriNamespaces))
	for _, n := range GlobalTauriNamespaces {
		ns = append(ns, jsbundle.Namespace{Key: n.Key, Module: n.Module, Plugin: n.Plugin})
	}
	return jsbundle.Bundle(compatassets.Modules, ns)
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

package migrate

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

// upstreamGlobalKeys is the window.__TAURI__ property each upstream package
// defines with withGlobalTauri: bundle.global.js for @tauri-apps/api modules,
// and the defineProperty(window.__TAURI__, ...) of each plugin's api-iife.js
// (plugins-workspace at dbddc28).
var upstreamGlobalKeys = map[string]string{
	"@tauri-apps/api/app":                  "app",
	"@tauri-apps/api/core":                 "core",
	"@tauri-apps/api/dpi":                  "dpi",
	"@tauri-apps/api/event":                "event",
	"@tauri-apps/api/image":                "image",
	"@tauri-apps/api/menu":                 "menu",
	"@tauri-apps/api/path":                 "path",
	"@tauri-apps/api/tray":                 "tray",
	"@tauri-apps/api/webview":              "webview",
	"@tauri-apps/api/webviewWindow":        "webviewWindow",
	"@tauri-apps/api/window":               "window",
	"@tauri-apps/plugin-autostart":         "autostart",
	"@tauri-apps/plugin-cli":               "cli",
	"@tauri-apps/plugin-clipboard-manager": "clipboardManager",
	"@tauri-apps/plugin-deep-link":         "deepLink",
	"@tauri-apps/plugin-dialog":            "dialog",
	"@tauri-apps/plugin-fs":                "fs",
	"@tauri-apps/plugin-global-shortcut":   "globalShortcut",
	"@tauri-apps/plugin-http":              "http",
	"@tauri-apps/plugin-log":               "log",
	"@tauri-apps/plugin-notification":      "notification",
	"@tauri-apps/plugin-opener":            "opener",
	"@tauri-apps/plugin-os":                "os",
	"@tauri-apps/plugin-positioner":        "positioner",
	"@tauri-apps/plugin-process":           "process",
	"@tauri-apps/plugin-shell":             "shell",
	"@tauri-apps/plugin-sql":               "sql",
	"@tauri-apps/plugin-store":             "store",
	"@tauri-apps/plugin-stronghold":        "stronghold",
	"@tauri-apps/plugin-updater":           "updater",
	"@tauri-apps/plugin-upload":            "upload",
	"@tauri-apps/plugin-websocket":         "websocket",
	"@tauri-apps/plugin-window-state":      "windowState",
}

// Every upstream package the compat layer ships must also be reachable as
// window.__TAURI__.<key>, backed by the same module, so a merged plugin
// cannot be left out of withGlobalTauri.
func TestGlobalTauriHasEveryShippedNamespace(t *testing.T) {
	byKey := map[string]ipc.GlobalTauriNamespace{}
	for _, n := range ipc.GlobalTauriNamespaces {
		byKey[n.Key] = n
	}
	for _, a := range TauriCompatAliases() {
		key, ok := upstreamGlobalKeys[a.Module]
		if !ok {
			continue // a Gouri-only alias or the package root
		}
		n, ok := byKey[key]
		if !ok {
			t.Errorf("window.__TAURI__.%s is missing for %s (%s)", key, a.Module, a.JSFile)
			continue
		}
		if n.Module != a.JSFile {
			t.Errorf("window.__TAURI__.%s is %s, but %s resolves to %s", key, n.Module, a.Module, a.JSFile)
		}
		if wantPlugin := strings.HasPrefix(a.Module, "@tauri-apps/plugin-"); n.Plugin != wantPlugin {
			t.Errorf("window.__TAURI__.%s: Plugin = %v, want %v", key, n.Plugin, wantPlugin)
		}
	}
}

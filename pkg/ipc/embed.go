package ipc

import (
	_ "embed"
	"runtime"
	"strings"
)

//go:embed bridge.js
var bridgeScript string

//go:embed tauri_internals.js
var tauriInternalsScript string

// BridgeScript returns the self-contained Gouri WKWebView bootstrap script
// suitable for injection at WKUserScriptInjectionTimeAtDocumentStart. It
// includes TauriInternalsScript, so it also works without a runtime bridge.
func BridgeScript() string {
	return bridgeScript + "\n" + TauriInternalsScript()
}

// TauriInternalsScript returns the shared script that defines
// window.__TAURI_INTERNALS__ (invoke, ipc, transformCallback,
// unregisterCallback, runCallback, callbacks, convertFileSrc, metadata,
// plugins.path), window.isTauri and window.__TAURI_EVENT_PLUGIN_INTERNALS__
// on top of window.__GOURI_INTERNALS__, exactly as Tauri v2 defines them.
// Runtimes inject it after their transport script; it is idempotent.
func TauriInternalsScript() string {
	return tauriInternalsScriptFor(runtime.GOOS)
}

func tauriInternalsScriptFor(goos string) string {
	osName := goos
	if goos == "darwin" {
		osName = "macos"
	}
	return strings.Replace(tauriInternalsScript, "__GOURI_TAURI_OS_NAME__", osName, 1)
}

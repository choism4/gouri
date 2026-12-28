package desktopadapter

import (
	"cmp"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/tauriguest"
)

// Top-level var declarations in the original scripts create writable,
// enumerable, non-configurable window properties. Our origin guard is a
// function, so declare and fill those properties inside the same guard.
type tauriGlobals struct {
	declarations string
	scripts      []string
}

func pluginGlobalName(source string) string {
	body, ok := strings.CutPrefix(source, `if("__TAURI__"in window){var `)
	if !ok {
		return ""
	}
	name, _, ok := strings.Cut(body, "=")
	if !ok || !strings.HasPrefix(name, "__TAURI_PLUGIN_") || !strings.HasSuffix(name, "__") {
		return ""
	}
	for _, c := range name {
		if c != '_' && !(c >= 'A' && c <= 'Z') && !(c >= '0' && c <= '9') {
			return ""
		}
	}
	return name
}

// Cargo supplies the core bundle first and plugin bundles in DEP_* order.
// Backend registration order is independent of this JavaScript order.
func tauriGlobalScripts(app Application, plugins []string) *tauriGlobals {
	type script struct{ name, body string }
	group := make([]script, 0, len(plugins)+1)
	group = append(group, script{"__TAURI_IIFE__", tauri.GlobalTauriScriptForVersion(app.TauriCrateVersion)})
	for _, body := range plugins {
		name := pluginGlobalName(body)
		if name != "" && len(app.TauriPluginVersions) != 0 {
			id := strings.TrimSuffix(strings.TrimPrefix(name, "__TAURI_PLUGIN_"), "__")
			plugin := strings.ToLower(strings.ReplaceAll(id, "_", "-"))
			body = tauriguest.Script(plugin, app.TauriPluginVersions[plugin], body)
		}
		group = append(group, script{name, body})
	}
	slices.SortStableFunc(group[1:], func(a, b script) int { return cmp.Compare(a.name, b.name) })

	g := &tauriGlobals{scripts: make([]string, 0, len(group))}
	var early strings.Builder
	for _, s := range group {
		body := s.body
		if name := s.name; name != "" {
			declare := "if (!Object.prototype.hasOwnProperty.call(window, '" + name + "')) {\n" +
				"  Object.defineProperty(window, '" + name + "', { writable: true, enumerable: true });\n}\n"
			// WebKit lists global variables before properties added to
			// window. WebView2 declares each variable at its script start.
			if app.effectiveGOOS() == "windows" {
				body = declare + body
			} else {
				early.WriteString(declare)
			}
			body += "\nif (typeof " + name + " !== 'undefined' && window." + name + " === undefined) window." + name + " = " + name + ";"
		}
		g.scripts = append(g.scripts, body)
	}
	g.declarations = early.String()
	return g
}

package desktopadapter

import (
	"cmp"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
)

// The document-start origin check runs each script inside a function.
// Tauri's bundles declare their public bindings with top-level var. Restore
// just those bindings inside the same check, leaving the bundle unmodified.
func tauriGlobalScript(source, name string) string {
	if name == "" {
		return source
	}
	return source + "\nif (typeof " + name + " !== 'undefined' && !Object.prototype.hasOwnProperty.call(window, '" + name + "')) {\n" +
		"  Object.defineProperty(window, '" + name + "', { value: " + name + ", writable: true, enumerable: true });\n}"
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
func tauriGlobalScripts(version string, plugins []string) []string {
	type script struct{ name, body string }
	group := make([]script, 0, len(plugins))
	for _, body := range plugins {
		group = append(group, script{pluginGlobalName(body), body})
	}
	slices.SortStableFunc(group, func(a, b script) int { return cmp.Compare(a.name, b.name) })
	scripts := make([]string, 0, len(plugins)+1)
	scripts = append(scripts, tauriGlobalScript(tauri.GlobalTauriScriptForVersion(version), "__TAURI_IIFE__"))
	for _, s := range group {
		scripts = append(scripts, tauriGlobalScript(s.body, s.name))
	}
	return scripts
}

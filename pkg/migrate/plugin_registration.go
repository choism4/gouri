package migrate

import (
	"regexp"
	"strings"
)

// A linked plugin can supply api-iife.js without a runtime registration.
// Look for direct .plugin(crate::init()) and .plugin(crate::Builder::…)
// registrations, including local imports. Leave unresolved patterns to
// the existing plugin migration path.
var directRegistration = regexp.MustCompile(`\.\s*plugin\s*\(\s*((?:[a-zA-Z_]\w*\s*::\s*)*[a-zA-Z_]\w*)\s*\(`)

// A Cargo package rename determines the root of Rust paths. Collect
// unambiguous names after resolving workspace dependencies. Conflicting
// roots in target-specific tables require a manual port.
func (member cargoMember) pluginAliases() map[string]string {
	names := map[string]string{}
	add := func(raw any) {
		deps, _ := raw.(map[string]any)
		for alias, dep := range deps {
			fields, _ := dep.(map[string]any)
			name, _ := fields["package"].(string)
			if name == "" {
				name = alias
			}
			alias = strings.ReplaceAll(alias, "-", "_")
			name = strings.ReplaceAll(name, "-", "_")
			if old, seen := names[alias]; seen && old != name {
				name = ""
			}
			names[alias] = name
		}
	}
	add(member.manifest["dependencies"])
	targets, _ := member.manifest["target"].(map[string]any)
	for _, raw := range targets {
		table, _ := raw.(map[string]any)
		add(table["dependencies"])
	}
	for alias, name := range names {
		if alias == name || !strings.HasPrefix(name, "tauri_plugin_") {
			delete(names, alias)
		}
	}
	return names
}

func (m *rustModule) pluginRegistrations(out map[string][]commandTarget, fn pluginFunction, masked string) {
	for _, match := range directRegistration.FindAllStringSubmatchIndex(masked, -1) {
		path := m.pluginPath(fn.body[match[2]:match[3]])
		name, constructor, ok := strings.Cut(path, "::")
		if !ok || !strings.HasPrefix(name, "tauri_plugin_") {
			continue
		}
		switch constructor {
		case "init", "Builder::default", "Builder::new":
		default:
			continue
		}
		plugin := strings.ReplaceAll(strings.TrimPrefix(name, "tauri_plugin_"), "_", "-")
		t := fn.target.atRegistration(fn.body, masked[:match[0]])
		out[plugin] = append(out[plugin], t)
	}
}

func (setup pluginSetup) active(target cargoTarget) bool {
	if len(setup.registrations) == 0 {
		return true
	}
	for _, r := range setup.registrations {
		if r.unknown || r.active(target) {
			return true
		}
	}
	return false
}

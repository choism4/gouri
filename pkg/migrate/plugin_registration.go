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

var (
	pluginCall = regexp.MustCompile(`\.\s*plugin(?:_boxed)?\s*\(`)
	appContext = regexp.MustCompile(`\.\s*(?:run|build)\s*\(\s*(?:::)?\s*(?:tauri\s*::\s*)?generate_context\s*!`)
)

// Only infer missing registrations in a full application. A source
// fragment may leave the builder and its handlers in a different crate.
func hasAppBuilder(modules []*rustModule) bool {
	for _, m := range modules {
		for _, fn := range m.pluginFunctions {
			if !strings.Contains(fn.body, "generate_context") {
				continue
			}
			masked := maskRustLiterals(fn.body)
			if !appContext.MatchString(masked) {
				continue
			}
			for _, match := range rustConstructor.FindAllStringSubmatch(masked, -1) {
				if m.pluginPath(match[1]) == "tauri::Builder" {
					return true
				}
			}
		}
	}
	return false
}

// Return false if any registration could install another dependency.
// Still collect all resolved calls and their individual target conditions.
func (m *rustModule) pluginRegistrations(out map[string][]commandTarget, fn pluginFunction, masked string) bool {
	remaining := len(pluginCall.FindAllStringIndex(masked, -1))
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
		remaining--
	}
	return remaining == 0
}

type pluginMode struct {
	active bool
	guard  string
}

// Coalesce profiles when the same plugin is enabled in both. A disabled
// registration still needs the JavaScript API contributed by Cargo.
func (setup pluginSetup) modes(target cargoTarget) []pluginMode {
	prod := setup.active(target, false)
	dev := setup.active(target, true)
	if prod == dev {
		return []pluginMode{{active: prod}}
	}
	return []pluginMode{{dev, developmentGuard}, {prod, "!" + developmentGuard}}
}

func (setup pluginSetup) active(target cargoTarget, development bool) bool {
	if len(setup.registrations) == 0 {
		return !setup.guestOnly
	}
	for _, r := range setup.registrations {
		if r.unknown || r.active(target, development) {
			return true
		}
	}
	return false
}

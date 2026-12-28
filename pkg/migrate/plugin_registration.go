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
		t := fn.registrationTarget(masked[:match[0]])
		out[plugin] = append(out[plugin], t)
	}
}

// Only attributes of the registration's statement and enclosing blocks
// apply. In particular, a previous cfg-gated let binding or a sibling
// block must not disable the following plugin.
func (fn pluginFunction) registrationTarget(prefix string) commandTarget {
	target := fn.target
	var starts []int
	for i, c := range prefix {
		switch c {
		case '{':
			starts = append(starts, i+1)
		case '}', ';':
			if c == '}' && len(starts) > 0 {
				starts = starts[:len(starts)-1]
			}
			if len(starts) > 0 {
				starts[len(starts)-1] = i + 1
			}
		}
	}
	for _, start := range starts {
		pos := skipSpacesAndNewlines(prefix, start)
		for pos < len(prefix) && prefix[pos] == '#' {
			open := skipSpacesAndNewlines(prefix, pos+1)
			if open >= len(prefix) || prefix[open] != '[' {
				break
			}
			end, _ := matchBalanced(fn.body, open, '[', ']')
			if end <= open+1 || end > len(prefix) || fn.body[end-1] != ']' {
				break
			}
			target = target.restrict([]rustAttr{{content: fn.body[open+1 : end-1]}})
			pos = skipSpacesAndNewlines(prefix, end)
		}
	}
	return target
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

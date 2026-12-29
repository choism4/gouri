package migrate

import (
	"regexp"
	"slices"
	"strings"
)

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
	pluginCall    = regexp.MustCompile(`\.\s*plugin(_boxed)?\s*\(`)
	pluginFactory = regexp.MustCompile(`^((?:[a-zA-Z_]\w*\s*::\s*)*[a-zA-Z_]\w*)\s*\(`)
	boxedPlugin   = regexp.MustCompile(`^(?:(?:std|alloc)\s*::\s*boxed\s*::\s*)?Box\s*::\s*new\s*\(`)
	namedPlugin   = regexp.MustCompile(`^([a-zA-Z_]\w*)(?:\s*\.\s*build\s*\(\s*\))?$`)
	appContext    = regexp.MustCompile(`\.\s*(?:run|build)\s*\(\s*(?:::)?\s*(?:tauri\s*::\s*)?generate_context\s*!`)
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
			imports := scanBlockImports(masked)
			for _, match := range rustConstructor.FindAllStringSubmatchIndex(masked, -1) {
				local := m.withImports(imports.at(match[0]))
				if local.pluginPath(masked[match[2]:match[3]]) == "tauri::Builder" {
					return true
				}
			}
		}
	}
	return false
}

// A linked plugin can supply api-iife.js without a runtime registration.
// Resolve plugin(value), plugin(builder.build()) and plugin_boxed(Box::new(...))
// as well as direct calls. Unknown factories retain dependency discovery.
// Return the range of the actual installed expression. Preserve source
// positions for local bindings, block imports and literal arguments.
func pluginValue(masked string, match []int, allowBuild bool) (int, int, bool) {
	end, _ := matchBalanced(masked, match[1]-1, '(', ')')
	if end <= match[1] || end > len(masked) || masked[end-1] != ')' {
		return 0, 0, false
	}
	start, end := match[1], end-1
	trim := func() {
		start = skipSpacesAndNewlines(masked[:end], start)
		body := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(masked[start:end]), ","))
		end = start + len(body)
	}
	trim()
	if match[2] >= 0 {
		wrap := boxedPlugin.FindStringIndex(masked[start:end])
		if wrap == nil || !matchesOuterDelim(masked[start+wrap[1]-1:end], '(', ')') {
			return 0, 0, false
		}
		start += wrap[1]
		end--
		trim()
	}
	if id := namedPlugin.FindStringSubmatch(masked[start:end]); id != nil && (allowBuild || id[0] == id[1]) {
		i, j, ok := localInitializer(masked[:match[0]], id[1])
		if !ok {
			return 0, 0, false
		}
		start, end = i, j
		trim()
	}
	return start, end, start < end
}

// Return false if any registration could install another dependency.
// Still collect all resolved calls and their individual target conditions.
func (m *rustModule) pluginRegistrations(out map[string][]commandTarget, fn *pluginFunction, masked string, imports blockImports) bool {
	calls := pluginCall.FindAllStringSubmatchIndex(masked, -1)
	remaining := len(calls)
	for _, match := range calls {
		pos, end, ok := pluginValue(masked, match, true)
		if !ok {
			continue
		}
		factory := pluginFactory.FindStringSubmatch(masked[pos:end])
		if factory == nil {
			continue
		}
		local := m.withImports(imports.at(pos))
		path := local.pluginPath(factory[1])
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
		if startupPhase(masked[:match[0]], match[0], fn.inSetup) == setupPhase && slices.ContainsFunc(translatedPlugins, func(p translatedPlugin) bool { return p.name == plugin }) {
			stop, _ := matchBalanced(masked, match[1]-1, '(', ')')
			if fn.setupPlugins == nil {
				fn.setupPlugins = make(map[string]setupRegistration)
			}
			key := fn.body[match[0]:stop]
			if _, local := fn.setupPlugins[key]; !local {
				fn.setupPlugins[key] = setupRegistration{crate: plugin}
			}
		}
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

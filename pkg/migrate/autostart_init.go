package migrate

import (
	"regexp"
	"strings"
)

var rustPluginCall = regexp.MustCompile(`\b([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*\(`)

// init(launcher, args) is a convenience constructor for the same Builder.
// Resolve imported names so an unrelated init function stays unrelated.
func (b pluginBuilder) autostartInit(fn pluginFunction, masked string, result pluginSetups, imports blockImports) {
	scope := b.scope
	for _, m := range rustPluginCall.FindAllStringSubmatchIndex(masked, -1) {
		b.scope = scope.withImports(imports.at(m[0]))
		if b.scope.pluginPath(fn.body[m[2]:m[3]]) != "tauri_plugin_autostart::init" {
			continue
		}
		if _, seen := result[b.plugin.name]; seen || fn.conditional {
			result[b.plugin.name] = pluginSetup{unresolved: true}
			return
		}
		open := m[1] - 1
		end, _ := matchBalanced(fn.body, open, '(', ')')
		if end <= open+1 || fn.body[end-1] != ')' || !startupRegistration(masked, m[0], end) || !b.launchOptions(fn.body[open+1:end-1]) {
			result[b.plugin.name] = pluginSetup{unresolved: true}
			return
		}
		result[b.plugin.name] = b.source()
	}
}

func (b *pluginBuilder) launchOptions(raw string) bool {
	args := splitTopLevel(strings.TrimSuffix(strings.TrimSpace(raw), ","), ',')
	if len(args) != 2 {
		return false
	}
	launcher := b.scope.pluginPath(strings.TrimSpace(args[0]))
	switch launcher {
	case "tauri_plugin_autostart::MacosLauncher::LaunchAgent", "tauri_plugin_autostart::MacosLauncher::default()", "Default::default()":
	case "tauri_plugin_autostart::MacosLauncher::AppleScript":
		b.opts = append(b.opts, builderOption{value: "tauriplugin.AutostartAppleScript()"})
	default:
		return false
	}
	arg := strings.TrimSpace(args[1])
	switch arg {
	case "None", "Option::None", "std::option::Option::None":
		return true
	}
	name, list, ok := b.call(arg)
	if !ok || (name != "Some" && name != "Option::Some" && name != "std::option::Option::Some") {
		return false
	}
	opts := b.listOption("AutostartArgs", list)
	if opts == "" {
		return false
	}
	b.opts = append(b.opts, builderOption{value: opts})
	return true
}

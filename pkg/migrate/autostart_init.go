package migrate

import "strings"

// init(launcher, args) is a convenience constructor for the same Builder.
func (b *pluginBuilder) autostartInit(body, masked string, start, open int) pluginSetup {
	end, _ := matchBalanced(body, open, '(', ')')
	if end <= open+1 || body[end-1] != ')' || !b.startupRegistration(masked, start, end) || !b.launchOptions(body[open+1:end-1]) {
		return pluginSetup{unresolved: true}
	}
	return b.source()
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

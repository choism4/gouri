package migrate

import (
	"regexp"
	"strings"
)

var startupOption = regexp.MustCompile(`\.\s*(?:any_thread|invoke_system|append_invoke_initialization_script|device_event_filter|enable_macos_default_menu|activate_ignoring_other_apps)\s*\(`)

func (b *pluginBuilder) deviceFilter(arg string) string {
	path := strings.TrimPrefix(b.scope.pluginPath(arg), "::")
	switch path {
	case "tauri::DeviceEventFilter::Always", "tauri::DeviceEventFilter::Unfocused", "tauri::DeviceEventFilter::Never":
		return "gourirt.DeviceEventFilter" + strings.TrimPrefix(path, "tauri::DeviceEventFilter::")
	}
	return ""
}

func (b *pluginBuilder) startupOption(method, raw, prefix string) string {
	arg := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), ","))
	var call string
	switch method {
	case "invoke_system":
		call = "WithInvokeSystem"
		arg = b.initialScript(arg, prefix)
	case "append_invoke_initialization_script":
		call = "WithInvokeInitializationScript"
		arg = b.initialScript(arg, prefix)
	case "device_event_filter":
		call = "WithDeviceEventFilter"
		arg = b.deviceFilter(arg)
	case "enable_macos_default_menu", "activate_ignoring_other_apps":
		arg = b.setupLiteral(arg, "bool")
		call = "WithMacOSDefaultMenu"
		if method == "activate_ignoring_other_apps" {
			call = "WithActivateIgnoringOtherApps"
		}
	default:
		return ""
	}
	if arg == "" {
		return ""
	}
	return "\nopts=append(opts,gourirt." + call + "(" + arg + "))\n"
}

// Resolve a script from a single immutable binding at the start of the
// entry function. Look only at statements preceding the builder. A let in
// another callback cannot supply the initialization script.
func (b *pluginBuilder) initialScript(arg, prefix string) string {
	name := strings.TrimSpace(strings.TrimPrefix(arg, "&"))
	if id, stop := readIdent(name, 0); id != "" && stop == len(name) && id != "_" {
		masked := maskRustLiterals(prefix)
		start := setupEntry.FindStringIndex(masked)
		if start == nil {
			return ""
		}
		found := false
		for pos := start[1]; pos < len(masked); {
			keyword, _ := readIdent(masked, pos)
			if keyword != "let" && keyword != "use" {
				break
			}
			stop := setupTerminator(masked[pos:])
			if stop < 0 {
				break
			}
			stmt := prefix[pos : pos+stop]
			if keyword == "let" {
				decl := setupLet.FindStringSubmatch(stmt)
				if decl != nil && decl[1] == name {
					if found || strings.Fields(stmt)[1] == "mut" {
						return ""
					}
					arg = strings.TrimSpace(stmt[len(decl[0]):])
					found = true
				} else if regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).MatchString(strings.SplitN(masked[pos:pos+stop], "=", 2)[0]) {
					return ""
				}
			}
			pos = skipSpacesAndNewlines(masked, pos+stop+1)
		}
	}
	return b.script(arg, ".js", ".mjs", ".cjs")
}

// A platform-only reassignment must preserve the same builder on the other
// targets. Keep the original condition for any_thread. Mac-specific methods
// are already inert on the remaining desktop platforms.
var builderGuard = regexp.MustCompile(`^#\s*\[\s*cfg\s*\(`)

func platformBuilderAttribute(text string) (stop int, macOnly bool, threadGuard string) {
	at := builderGuard.FindStringIndex(text)
	if at == nil {
		return 0, false, ""
	}
	end, _ := matchBalanced(text, at[1]-1, '(', ')')
	if end < at[1] || text[end-1] != ')' {
		return 0, false, ""
	}
	stop = skipSpacesAndNewlines(text, end)
	if stop >= len(text) || text[stop] != ']' {
		return 0, false, ""
	}
	pred := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text[at[1]:end-1]), ","))
	guard, ok := (rustFeatures{}).cfgExpr(pred, false)
	if !ok {
		return 0, false, ""
	}
	macOnly, threadOK, enabled := true, true, false
	for _, platform := range []string{"macos", "linux", "windows"} {
		for _, arch := range cargoArchs(platform) {
			target := cargoTarget{platform: platform, arch: arch}
			match := target.matchCfg(pred, true)
			if match != (platform == "macos") {
				macOnly = false
			}
			if match && platform == "macos" {
				threadOK = false
			}
			enabled = enabled || match
		}
	}
	if macOnly {
		return stop + 1, true, ""
	}
	if threadOK && enabled {
		return stop + 1, false, guard
	}
	return 0, false, ""
}

func anyThreadStatement(body string, at int) bool {
	name, arg, end := setupNextMethod(body, at)
	if name != "any_thread" || strings.TrimSpace(arg) != "" {
		return false
	}
	at = skipSpacesAndNewlines(body, end)
	return at < len(body) && body[at] == ';'
}

func macBuilderOptions(body string, at int) bool {
	for {
		name, arg, end := setupNextMethod(body, at)
		switch name {
		case "enable_macos_default_menu", "activate_ignoring_other_apps":
			// The value is checked by startupOption on the joined builder.
			if arg == "" {
				return false
			}
		case "on_web_content_process_terminate":
			// The webview hook only runs on macOS. Resolve its body on the
			// joined builder so unsupported actions do not hide later setup.
		default:
			return false
		}
		at = skipSpacesAndNewlines(body, end)
		if at >= len(body) {
			return false
		}
		if body[at] == ';' {
			return true
		}
	}
}

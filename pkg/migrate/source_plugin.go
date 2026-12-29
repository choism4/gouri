package migrate

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A plugin's invoke_handler gets its own namespace. Record even builders
// whose registration is not known, so their commands never become public
// application commands on the strength of a #[tauri::command] alone.
type sourcePlugin struct {
	nameExpr, scriptExpr  string
	name, script          string
	allFrames, registered bool
	hooks                 []string
	scope                 *rustModule
	order                 int
}

var sourcePluginConstructor = regexp.MustCompile(`\b([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*::\s*(?:<|new\s*\()`)
var pluginAfterGenerics = regexp.MustCompile(`^\s*::\s*new\s*\(`)
var handlerPluginAttr = regexp.MustCompile(`^\s*#\s*!\s*\[\s*plugin\s*\(\s*\w+\s*\)\s*\]`)

func sourcePluginHandlers(body, masked string, m *rustModule, imports blockImports) map[int]*sourcePlugin {
	out := map[int]*sourcePlugin{}
	for _, start := range sourcePluginConstructor.FindAllStringSubmatchIndex(masked, -1) {
		scope := m.withImports(imports.at(start[0]))
		path := scope.pluginPath(masked[start[2]:start[3]])
		if path != "tauri::plugin::Builder" && path != "crate::tauri::plugin::Builder" {
			continue
		}
		open := start[1] - 1
		if masked[open] == '<' {
			end, _ := matchBalanced(masked, open, '<', '>')
			if end <= open+1 || end > len(masked) || masked[end-1] != '>' {
				continue
			}
			next := pluginAfterGenerics.FindStringIndex(masked[end:])
			if next == nil {
				continue
			}
			open = end + next[1] - 1
		}
		pos, _ := matchBalanced(masked, open, '(', ')')
		if pos <= open+1 || pos > len(masked) || masked[pos-1] != ')' {
			continue
		}
		p := &sourcePlugin{scope: scope, nameExpr: strings.TrimSuffix(strings.TrimSpace(body[open+1:pos-1]), ",")}
		for {
			method := setupMethod.FindStringSubmatch(masked[pos:])
			if method == nil {
				break
			}
			dot := skipSpacesAndNewlines(masked, pos)
			open = pos + len(method[0]) - 1
			pos, _ = matchBalanced(masked, open, '(', ')')
			if pos <= open+1 || pos > len(masked) || masked[pos-1] != ')' {
				break
			}
			arg := strings.TrimSuffix(strings.TrimSpace(body[open+1:pos-1]), ",")
			if method[1] == "build" {
				p.registered = arg == "" && startupRegistration(masked, start[0], pos)
				break
			}
			switch method[1] {
			case "invoke_handler":
				out[dot] = p
			case "js_init_script", "js_init_script_on_all_frames":
				p.scriptExpr = arg
				p.allFrames = method[1] == "js_init_script_on_all_frames"
			default:
				p.hooks = append(p.hooks, method[1])
			}
		}
	}
	return out
}

func resolveSourcePlugins(raw *rawRustScan, project string) {
	var seen []*sourcePlugin
	for _, h := range raw.handlers {
		p := h.plugin
		if p == nil || slices.Contains(seen, p) {
			continue
		}
		p.order = len(seen)
		seen = append(seen, p)
		b := pluginBuilder{scope: p.scope, symbols: defaultSymbols(raw.modules), project: project, file: h.file}
		p.name, _ = strconv.Unquote(b.label(p.nameExpr))
		if p.scriptExpr != "" {
			p.script = b.script(p.scriptExpr, ".js", ".mjs")
			if p.script == "" {
				p.hooks = append(p.hooks, "js_init_script")
			}
		}
		if p.name == "" || p.name == "tauri" || p.name == "core" || strings.Contains(p.name, "|") {
			p.registered = false
		}
		if !p.registered {
			raw.warnings = append(raw.warnings, fmt.Sprintf("%s:%d: cannot determine static plugin registration for %q; port its plugin builder and handler together", h.file, h.line, p.name))
		} else if len(p.hooks) > 0 {
			raw.warnings = append(raw.warnings, fmt.Sprintf("%s:%d: port plugin %q callbacks (%s) on its Go PluginBuilder in MigratedPlugins", h.file, h.line, p.name, strings.Join(p.hooks, ", ")))
		}
	}
}

func (c RustCommand) localName() string {
	if c.plugin == nil {
		return c.Name
	}
	return strings.TrimPrefix(c.Name, "plugin:"+c.plugin.name+"|")
}

package migrate

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type pluginProtocol struct {
	method, args string
}

// A plugin's invoke_handler gets its own namespace. Record even builders
// whose registration is not known, so their commands never become public
// application commands on the strength of a #[tauri::command] alone.
type sourcePlugin struct {
	pageExpr, navigationExpr, windowExpr, viewExpr string
	setupExpr, eventExpr, dropExpr                 string
	configExpr                                     string
	setup                                          *pluginSetupHook
	protocols                                      []pluginProtocol
	callbacks                                      []string
	start, end, line, handler                      int
	file                                           string
	built, replaced, inSetup, alsoAtStartup        bool
	nameExpr, scriptExpr                           string
	name, script                                   string
	allFrames, registered                          bool
	hooks                                          []string
	scope                                          *rustModule
	order                                          int
}

var sourcePluginConstructor = regexp.MustCompile(`\b([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*::\s*(?:<|new\s*\()`)
var pluginAfterGenerics = regexp.MustCompile(`^\s*::\s*new\s*\(`)
var handlerPluginAttr = regexp.MustCompile(`^\s*#\s*!\s*\[\s*plugin\s*\(\s*\w+\s*\)\s*\]`)

func (fn *pluginFunction) sourcePluginHandlers(masked string, m *rustModule, imports blockImports, line int) map[int]*sourcePlugin {
	body := fn.body
	out := map[int]*sourcePlugin{}
	for _, start := range sourcePluginConstructor.FindAllStringSubmatchIndex(masked, -1) {
		scope := m.withImports(imports.at(start[0]))
		path := scope.pluginPath(masked[start[2]:start[3]])
		if path != "tauri::plugin::Builder" && path != "crate::tauri::plugin::Builder" {
			continue
		}
		open := start[1] - 1
		config := "()"
		if masked[open] == '<' {
			end, _ := matchBalanced(masked, open, '<', '>')
			if end <= open+1 || end > len(masked) || masked[end-1] != '>' {
				continue
			}
			args := menuArgs(body[open+1 : end-1])
			if len(args) == 2 {
				config = args[1]
			} else if len(args) != 1 {
				config = ""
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
		p := &sourcePlugin{scope: scope, configExpr: config, start: start[0], file: fn.file, line: line + strings.Count(body[:start[0]], "\n"), nameExpr: strings.TrimSuffix(strings.TrimSpace(body[open+1:pos-1]), ",")}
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
				p.built, p.end = arg == "", pos
				break
			}
			switch method[1] {
			case "register_uri_scheme_protocol", "register_asynchronous_uri_scheme_protocol":
				p.protocols = append(p.protocols, pluginProtocol{method[1], arg})
			case "setup":
				p.setupExpr = arg
			case "on_event":
				p.eventExpr = arg
			case "on_drop":
				p.dropExpr = arg
			case "on_page_load":
				p.pageExpr = arg
			case "on_navigation":
				p.navigationExpr = arg
			case "on_window_ready":
				p.windowExpr = arg
			case "on_webview_ready":
				p.viewExpr = arg
			case "invoke_handler":
				p.handler = dot
				out[dot] = p
			case "js_init_script", "js_init_script_on_all_frames":
				p.scriptExpr = arg
				p.allFrames = method[1] == "js_init_script_on_all_frames"
			default:
				p.hooks = append(p.hooks, method[1])
			}
		}
		fn.plugins = append(fn.plugins, p)
	}
	return out
}

// A no-argument plugin factory can live in a different module from the
// builder that installs it. Require the builder to be the returned value,
// not one of several expressions under a condition or in a callback.
var factoryBody = regexp.MustCompile(`^\s*(\w+)\s*(?:<[^{}();]*>)?\s*\(\s*\)\s*->\s*([^;{}]+)\{`)
var factoryUse = regexp.MustCompile(`^\s*use\b[^;]+;`)
var factoryCall = regexp.MustCompile(`^((?:[a-zA-Z_]\w*\s*::\s*)*[a-zA-Z_]\w*)\s*(?:::\s*<[^;{}()]*>)?\s*\(\s*\)$`)

func (p *sourcePlugin) factory(body string) (name, config string) {
	if !p.built {
		return "", ""
	}
	prefix := body[:p.start]
	m := factoryBody.FindStringSubmatch(prefix)
	if m == nil {
		return "", ""
	}
	prefix = prefix[len(m[0]):]
	for {
		loc := factoryUse.FindStringIndex(prefix)
		if loc == nil {
			break
		}
		prefix = prefix[loc[1]:]
	}
	tail := strings.TrimSpace(body[p.end:])
	if strings.TrimSpace(prefix) == "return" {
		tail = strings.TrimSpace(strings.TrimPrefix(tail, ";"))
	} else if strings.TrimSpace(prefix) != "" {
		return "", ""
	}
	if tail != "}" {
		return "", ""
	}
	// Rust can infer the plugin config from a factory's return type
	// even when neither the builder nor the callback names the type.
	typ, args, found := strings.Cut(strings.TrimSpace(m[2]), "<")
	if found && strings.HasSuffix(args, ">") && p.scope.pluginPath(strings.TrimSpace(typ)) == "tauri::plugin::TauriPlugin" {
		if params := menuArgs(args[:len(args)-1]); len(params) == 2 {
			config = params[1]
		}
	}
	return m[1], config
}

// PluginStore::register removes a previous plugin of the same name and
// appends the replacement. Scripts and setup run in registration order.
func (raw *rawRustScan) registerSourcePlugin(p *sourcePlugin) {
	if p == nil || !p.built || p.name == "" || p.name == "tauri" || p.name == "core" || strings.Contains(p.name, "|") {
		return
	}
	for i, prev := range raw.sourcePlugins {
		// Registrations in setup execute later. Existing webviews have
		// already received the builder's original initialization scripts.
		if !p.inSetup && prev.name == p.name {
			prev.registered = false
			prev.replaced = true
			raw.sourcePlugins = slices.Delete(raw.sourcePlugins, i, i+1)
			break
		}
	}
	p.registered = true
	raw.sourcePlugins = append(raw.sourcePlugins, p)
}

// Each setter replaces a previous closure. Translate only complete
// callbacks. An incomplete navigation condition can change which URLs load.
func (p *sourcePlugin) resolveCallbacks(b pluginBuilder) {
	add := func(method, goName, call string) {
		if call == "" {
			p.hooks = append(p.hooks, method)
			return
		}
		p.callbacks = append(p.callbacks, goName+"("+call+")")
	}
	// Keep the entire set of URI schemes on the plugin. Promoting an
	// individual handler to the app would change its installation time.
	var protocols []string
	for _, entry := range p.protocols {
		call := b.protocolCall(entry.args, entry.method == "register_asynchronous_uri_scheme_protocol")
		if call == "" {
			for _, item := range p.protocols {
				p.hooks = append(p.hooks, item.method)
			}
			protocols = nil
			break
		}
		protocols = append(protocols, "Register"+call)
	}
	p.callbacks = append(p.callbacks, protocols...)
	if p.setupExpr != "" {
		p.setup = b.pluginSetupHandler(p.setupExpr, p.configExpr)
		if p.setup == nil {
			p.hooks = append(p.hooks, "setup")
		}
	}
	if p.eventExpr != "" {
		// Every plugin runs its callback before the app's run handler.
		// A final empty closure clears any previous callback.
		if code, ok := b.runHandler(p.eventExpr); !ok || code != "" {
			add("on_event", "OnEvent", code)
		}
	}
	if p.dropExpr != "" {
		if code, ok := b.pluginDropHandler(p.dropExpr); !ok || code != "" {
			add("on_drop", "OnDrop", code)
		}
	}
	if p.windowExpr != "" {
		add("on_window_ready", "OnWindowReady", b.readyHandler(p.windowExpr, true))
	}
	if p.viewExpr != "" {
		add("on_webview_ready", "OnWebviewReady", b.readyHandler(p.viewExpr, false))
	}
	if p.pageExpr != "" {
		add("on_page_load", "OnPageLoad", b.pageHandler(p.pageExpr, false, false))
	}
	if p.navigationExpr != "" {
		add("on_navigation", "OnNavigation", b.navigationCallback(p.navigationExpr, true))
	}
}

func (b *pluginBuilder) pluginDropHandler(expr string) (string, bool) {
	closure := eventClosure.FindStringSubmatch(expr)
	if closure == nil || closure[2] != "" {
		return "", false
	}
	body := strings.TrimSpace(expr[len(closure[0]):])
	if inside, tail, ok := eventBlock(body); ok && tail == "" {
		if inside == "" {
			return "", true
		}
		body = inside
	}
	actions := b.runActions(body, runPattern{app: closure[1]})
	if actions == "" {
		return "", false
	}
	return "func(app gourirt.AppHandle){" + actions + "}", true
}

func resolveSourcePlugins(raw *rawRustScan, project string) {
	symbols := defaultSymbols(raw.modules)
	var records *stateRecords
	factories := newRustSymbols[sourcePlugin](raw.modules)
	var builders []*sourcePlugin
	var functions *rustSymbols[protocolFunction]
	for _, m := range raw.modules {
		for _, fn := range m.pluginFunctions {
			for _, p := range fn.plugins {
				builders = append(builders, p)
				b := pluginBuilder{scope: p.scope, symbols: symbols, project: project, file: p.file}
				if m.dependency != nil {
					b.project = m.dependency.dir
				} else if len(p.protocols) > 0 {
					if functions == nil {
						functions = protocolFunctions(raw.modules)
					}
					b.protocols = functions
				}
				p.name, _ = strconv.Unquote(b.label(p.nameExpr))
				name, config := p.factory(fn.body)
				if config != "" && (p.configExpr == "()" || p.configExpr == "_") {
					p.configExpr = config
				}
				if p.setupExpr != "" {
					if records == nil {
						records = indexStateRecords(raw)
					}
					b.configRecords = records
				}
				p.resolveCallbacks(b)
				if p.scriptExpr != "" {
					p.script = b.script(p.scriptExpr, ".js", ".mjs")
					if p.script == "" {
						p.hooks = append(p.hooks, "js_init_script")
					}
				}
				if _, all := fn.target.onDesktop(); !all {
					continue
				}
				if name != "" {
					key := m.path + "::" + name
					if _, seen := factories.paths[key]; seen {
						factories.paths[key] = nil
					} else {
						factories.paths[key] = p
					}
				}
			}
		}
	}
	if len(builders) == 0 {
		return
	}
	var deferred []*sourcePlugin
	for _, m := range raw.modules {
		for i := range m.pluginFunctions {
			fn := &m.pluginFunctions[i]
			if m.dependency != nil || !fn.inSetup && !entryFunction.MatchString(fn.body) {
				continue
			}
			if _, all := fn.target.onDesktop(); !all {
				continue
			}
			masked := maskRustLiterals(fn.body)
			imports := scanBlockImports(masked)
			for _, match := range pluginCall.FindAllStringSubmatchIndex(masked, -1) {
				phase := startupPhase(masked[:match[0]], match[0], fn.inSetup)
				if phase == unknownPhase {
					continue
				}
				start, end, ok := pluginValue(masked, match, false)
				if !ok {
					continue
				}
				var plugin *sourcePlugin
				if call := factoryCall.FindStringSubmatch(fn.body[start:end]); call != nil {
					scope := m.withImports(imports.at(start))
					plugin = factories.lookup(scope, pathSeparator.ReplaceAllString(call[1], "::"))
				} else {
					for _, p := range fn.plugins {
						if p.start == start && p.end == end {
							plugin = p
							break
						}
					}
				}
				if plugin == nil {
					continue
				}
				if phase == builderPhase {
					raw.registerSourcePlugin(plugin)
					continue
				}
				// Keep the call site, not the possibly remote factory body.
				// Only the setup parser can establish its receiver and order.
				stop, _ := matchBalanced(masked, match[1]-1, '(', ')')
				if fn.setupPlugins == nil {
					fn.setupPlugins = make(map[string]setupRegistration)
				}
				fn.setupPlugins[fn.body[match[0]:stop]] = setupRegistration{source: plugin}
				deferred = append(deferred, plugin)
			}
		}
	}
	for _, p := range deferred {
		if p.registered {
			// The same Rust factory may be called on the builder and again
			// in setup. Each call creates a fresh plugin with the same hooks.
			p.alsoAtStartup = p.alsoAtStartup || !p.inSetup
			p.inSetup = true
			continue
		}
		// Distinct command implementations for one plugin can collide
		// in the generated backend. Also leave unresolved hooks manual.
		if slices.ContainsFunc(raw.sourcePlugins, func(old *sourcePlugin) bool {
			return old.name == p.name && (old.handler != 0 || p.handler != 0 || len(old.hooks) != 0 || len(p.hooks) != 0)
		}) {
			raw.warnings = append(raw.warnings, fmt.Sprintf("%s:%d: port the replacement of plugin %q during setup with gourirt.RegisterPlugin", p.file, p.line, p.name))
			continue
		}
		p.inSetup = true
		raw.registerSourcePlugin(p)
	}
	for _, p := range builders {
		if !p.registered && !p.replaced {
			raw.warnings = append(raw.warnings, fmt.Sprintf("%s:%d: cannot determine static plugin registration for %q; port its plugin builder and handler together", p.file, p.line, p.name))
		} else if p.registered && len(p.hooks) > 0 {
			raw.warnings = append(raw.warnings, fmt.Sprintf("%s:%d: port plugin %q callbacks (%s) on its Go PluginBuilder in MigratedPlugins", p.file, p.line, p.name, strings.Join(p.hooks, ", ")))
		}
	}
	for i, p := range raw.sourcePlugins {
		p.order = i
	}
}

// A plugin setup or page-load callback belongs to that plugin. Do not
// mistake it for a second application callback on the enclosing builder.
func (fn pluginFunction) applicationMask() string {
	masked := maskRustLiterals(fn.body)
	if len(fn.plugins) == 0 {
		return masked
	}
	buf := []byte(masked)
	for _, p := range fn.plugins {
		if p.built {
			for i := p.start; i < p.end; i++ {
				buf[i] = ' '
			}
		}
	}
	return string(buf)
}

func (c RustCommand) localName() string {
	if c.plugin == nil {
		return c.Name
	}
	return strings.TrimPrefix(c.Name, "plugin:"+c.plugin.name+"|")
}

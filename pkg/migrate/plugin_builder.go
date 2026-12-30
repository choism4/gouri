package migrate

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Registration and builder options are separate. A linked dependency
// can contribute its guest API even when no constructor is registered.
type pluginSetup struct {
	guestOnly       bool
	inSetup         bool
	registrations   []commandTarget
	before, call    string
	unresolved      bool
	instanceHandler bool
	shortcutHandler bool
	installerArgs   []string
}

var (
	rustPluginCall  = regexp.MustCompile(`\b([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*\(`)
	builderResult   = regexp.MustCompile(`^\s*(?:\?|\.\s*unwrap\s*\(\s*\)|\.\s*expect\s*\()`)
	consumeBuilder  = regexp.MustCompile(`^\s*\.\s*build\s*\(\s*\)`)
	rustConstructor = regexp.MustCompile(`\b([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*::\s*(?:new|default)\s*\(\s*\)`)
	rustLetBefore   = regexp.MustCompile(`\blet\s+(?:mut\s+)?([a-zA-Z_]\w*)\s*=\s*$`)
	rustLetFlags    = regexp.MustCompile(`(?s)^let\s+([a-zA-Z_]\w*)\s*=\s*(.+)$`)
)

// Function bodies have already had their comments removed by the scanner.
// Preserve byte positions so that literal arguments can still be read.
func maskRustLiterals(body string) string {
	data := []byte(body)
	for i := 0; i < len(body); {
		end := i
		switch body[i] {
		case '"':
			end, _ = skipRustString(body, i)
		case 'r':
			if isRawStringStart(body, i) {
				end, _ = skipRustString(body, i)
			}
		case '\'':
			if stop, ok := skipCharLiteral(body, i); ok {
				end = stop
			}
		}
		if end <= i {
			i++
			continue
		}
		for ; i < end; i++ {
			data[i] = ' '
		}
	}
	return string(data)
}

func (m *rustModule) pluginPath(s string) string {
	path := m.importedPath(s)
	name, _, _ := strings.Cut(path, "::")
	if real, ok := m.pluginAliases[name]; ok {
		path = real + path[len(name):]
	}
	return path
}

type pluginFunction struct {
	manualContext       bool
	contextCode         contextEdits
	threadGuards        []string
	callback            *setupCallback
	namedSetup, inSetup bool
	setupPlugins        map[string]setupRegistration
	plugins             []*sourcePlugin
	target              commandTarget
	file                string
	body                string
	conditional         bool
}

var cfgAttribute = regexp.MustCompile(`\bcfg\s*\(`)

func conditionalPlugin(attrs []rustAttr) bool {
	for _, attr := range attrs {
		if cfgAttribute.MatchString(attr.content) {
			return true
		}
	}
	return false
}

type pluginSetups map[string]pluginSetup

type pluginBuilder struct {
	protocols       *rustSymbols[protocolFunction]
	deepLinks       bool
	hasStore        bool
	hasCLI          bool
	hasWindowState  bool
	hasDialog       bool
	hasShortcuts    bool
	shortcutLocals  map[string]shortcutBinding
	hasFS           bool
	inSetup         bool
	stateRecords    *stateRecords
	configRecords   *stateRecords
	pluginConfig    *setupConfig
	project, file   string
	plugin          translatedPlugin
	scope           *rustModule
	prefix          string // preceding Rust statements in the current function
	symbols         rustSymbols[defaultItem]
	opts            []builderOption
	instanceCall    string
	shortcutHandler bool
	installerArgs   []string
}
type builderOption struct{ condition, value string }

// Shortcut registration and updater headers return Result<Self>.
// Consume only propagation and infallible-on-success extraction. Helpers
// like or_else can choose a different builder and require a manual port.
func consumeBuilderResult(body string, pos int) (int, bool) {
	m := builderResult.FindStringIndex(body[pos:])
	if m == nil {
		return 0, false
	}
	end := pos + m[1]
	if body[end-1] == '(' {
		stop, _ := matchBalanced(body, end-1, '(', ')')
		if stop <= end || body[stop-1] != ')' {
			return 0, false
		}
		if _, ok := extractRustStringLiteral(strings.TrimSpace(body[end : stop-1])); !ok {
			return 0, false
		}
		end = stop
	}
	return end, true
}

func resolvePluginSetups(modules []*rustModule, project string, records *stateRecords) pluginSetups {
	result := pluginSetups{}
	registrations := map[string][]commandTarget{}
	var indirect bool
	known := map[string]translatedPlugin{}
	for _, p := range translatedPlugins {
		if p.builder {
			known["tauri_plugin_"+strings.ReplaceAll(p.name, "-", "_")+"::Builder"] = p
		}
	}
	items := defaultSymbols(modules)
	for _, scope := range modules {
		if scope.dependency != nil {
			continue
		}
		for i := range scope.pluginFunctions {
			fn := &scope.pluginFunctions[i]
			body := fn.body
			masked := maskRustLiterals(body)
			imports := scanBlockImports(masked)
			if !scope.pluginRegistrations(registrations, fn, masked, imports) {
				indirect = true
			}
			// These constructors take arguments, unlike Builder::new().
			for _, m := range rustPluginCall.FindAllStringSubmatchIndex(masked, -1) {
				local := scope.withImports(imports.at(m[0]))
				switch local.pluginPath(body[m[2]:m[3]]) {
				case "tauri_plugin_single_instance::init":
					if _, seen := result["single-instance"]; seen || fn.conditional {
						result["single-instance"] = pluginSetup{}
						continue
					}
					b := pluginBuilder{scope: local, inSetup: fn.inSetup, plugin: known["tauri_plugin_single_instance::Builder"], symbols: items, stateRecords: records}
					result["single-instance"] = b.instanceInit(body, masked, m[0], m[1]-1)
				case "tauri_plugin_autostart::init":
					if _, seen := result["autostart"]; seen || fn.conditional {
						result["autostart"] = pluginSetup{unresolved: true}
						continue
					}
					b := pluginBuilder{scope: local, inSetup: fn.inSetup, plugin: known["tauri_plugin_autostart::Builder"], symbols: items}
					result["autostart"] = b.autostartInit(body, masked, m[0], m[1]-1)
				case "tauri_plugin_localhost::Builder::new":
					if _, seen := result["localhost"]; seen || fn.conditional {
						result["localhost"] = pluginSetup{unresolved: true}
						continue
					}
					b := pluginBuilder{scope: local, inSetup: fn.inSetup, symbols: items}
					call := b.localhostCall(body, masked, m[0], m[1]-1)
					result["localhost"] = pluginSetup{call: call, unresolved: call == ""}
				}
			}
			for _, match := range rustConstructor.FindAllStringSubmatchIndex(masked, -1) {
				local := scope.withImports(imports.at(match[0]))
				plugin, ok := known[local.pluginPath(body[match[2]:match[3]])]
				if !ok {
					continue
				}
				b := pluginBuilder{scope: local, inSetup: fn.inSetup, plugin: plugin, symbols: items, project: project, file: fn.file, stateRecords: records}
				conditionalSQL := plugin.name == "sql" && (fn.conditional || !directSQLPlugin(masked[:match[0]]))
				conditionalBuilder := (plugin.name == "global-shortcut" || plugin.name == "single-instance" || plugin.name == "updater") && fn.conditional
				if _, seen := result[plugin.name]; seen || conditionalSQL || conditionalBuilder || !b.chain(body, masked, match[0], match[1]) {
					result[plugin.name] = pluginSetup{unresolved: true}
				} else {
					setup := b.source()
					setup.shortcutHandler = b.shortcutHandler
					setup.installerArgs = b.installerArgs
					result[plugin.name] = setup
				}
			}
		}
	}
	// Only infer absence from an actual application with a known list of
	// registrations. Keep the dependency fallback for partial sources and
	// factories that may return any plugin.
	if !indirect && hasAppBuilder(modules) {
		for _, p := range translatedPlugins {
			if len(registrations[p.name]) == 0 {
				result[p.name] = pluginSetup{guestOnly: true}
			}
		}
	}
	// Each official crate must have one unambiguous constructor. Do
	// not reuse the same native instance for multiple installations.
	for _, scope := range modules {
		for _, fn := range scope.pluginFunctions {
			for key, plugin := range fn.setupPlugins {
				if plugin.crate != "" && len(registrations[plugin.crate]) != 1 {
					delete(fn.setupPlugins, key)
				}
			}
		}
	}
	for name, targets := range registrations {
		s := result[name]
		s.registrations = targets
		result[name] = s
	}
	return result
}

// Accept a directly chained builder or a named builder with adjacent
// shadowing statements. Don't guess how an arbitrary function transforms it.
func (b *pluginBuilder) chain(body, masked string, start, pos int) bool {
	b.prefix = body[:start]
	binding := rustLetBefore.FindStringSubmatch(masked[:start])
	var condition string
	seen := map[string]bool{}
	for {
		pos = skipSpacesAndNewlines(body, pos)
		if pos >= len(body) {
			return false
		}
		if body[pos] == ';' && binding != nil && b.plugin.name != "global-shortcut" && b.plugin.name != "updater" {
			tail := strings.TrimSpace(body[pos+1:])
			name := binding[1]
			cond, rest, ok := b.scope.commandTarget.features.builderCondition(tail)
			if !ok {
				return false
			}
			if assignment := rustLetFlags.FindStringSubmatch(rest); assignment != nil && assignment[1] == name {
				rhs := strings.TrimSpace(assignment[2])
				if id, end := readIdent(rhs, 0); id == name {
					pos = len(body) - len(rhs) + end
					condition = cond
					continue
				}
			}
			// A builder may be consumed later in the app's plugin list.
			// Any intervening use, including passing it through a helper,
			// makes the final options ambiguous.
			suffix := masked[pos+1:]
			use := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).FindStringIndex(suffix)
			return use != nil && consumeBuilder.MatchString(suffix[use[1]:])
		}
		if body[pos] != '.' {
			return false
		}
		method, end := readIdent(body, skipSpacesAndNewlines(body, pos+1))
		open := skipSpacesAndNewlines(body, end)
		if open >= len(body) || body[open] != '(' {
			return false
		}
		stop, _ := matchBalanced(body, open, '(', ')')
		if stop <= open+1 || body[stop-1] != ')' {
			return false
		}
		arg := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body[open+1:stop-1]), ","))
		if method == "build" {
			if b.plugin.name == "single-instance" {
				if !b.startupRegistration(masked, start, stop) {
					b.instanceCall = ""
				} else if !seen["callback"] {
					b.instanceCall = "tauriplugin.SingleInstance(nil)"
				}
			}
			startup := b.plugin.name == "global-shortcut" || b.plugin.name == "updater"
			configured := len(b.opts) > 0 || b.shortcutHandler || len(b.installerArgs) > 0
			if startup && configured && !b.startupRegistration(masked, start, stop) {
				return false
			}
			return arg == "" && condition == ""
		}
		if b.plugin.name == "global-shortcut" && (method == "with_shortcut" || method == "with_shortcuts") ||
			b.plugin.name == "updater" && method == "header" {
			var ok bool
			stop, ok = consumeBuilderResult(body, stop)
			if !ok {
				return false
			}
		}
		switch method {
		case "with_shortcut", "with_shortcuts", "skip_initial_state", "args", "arg", "target", "targets", "clear_targets", "level_for", "add_migrations":
		default:
			// Each of these logging calls updates the same dispatch in
			// declaration order, including repeated formatter choices.
			logUpdate := b.plugin.name == "log" && (method == "clear_format" || method == "format" || method == "timezone_strategy" || method == "level" || method == "filter")
			if seen[method] && b.plugin.name != "updater" && !logUpdate {
				return false
			}
		}
		if b.plugin.name == "sql" && condition != "" {
			return false
		}
		seen[method] = true
		if b.plugin.name == "single-instance" && method == "callback" && condition == "" {
			b.instanceCall = b.instanceHandler(arg)
		}
		value, ok := b.option(method, arg)
		if !ok {
			return false
		}
		if value != "" {
			b.opts = append(b.opts, builderOption{condition, value})
		}
		pos = stop
	}
}

func (features rustFeatures) builderCondition(text string) (condition, rest string, ok bool) {
	rest = strings.TrimSpace(text)
	if !strings.HasPrefix(rest, "#[") {
		return "", rest, true
	}
	end, _ := matchBalanced(rest, 1, '[', ']')
	if end < 3 || rest[end-1] != ']' {
		return "", "", false
	}
	preds := cfgPredicates(rest[2 : end-1])
	if len(preds) == 0 {
		return "", "", false
	}
	var terms []string
	for _, pred := range preds {
		term, ok := features.cfgExpr(pred, true)
		if !ok {
			return "", "", false
		}
		terms = append(terms, term)
	}
	return combineCfg(terms, false), strings.TrimSpace(rest[end:]), true
}

func (b *pluginBuilder) source() pluginSetup {
	if b.plugin.name == "single-instance" {
		setup := pluginSetup{call: b.plugin.source}
		if b.instanceCall != "" {
			setup.call = b.instanceCall
			setup.instanceHandler = true
		}
		if len(b.opts) == 0 {
			return setup
		}
		// The first argument is the callback. Keep the D-Bus option
		// separate from the options contributed by Cargo features.
		option := b.opts[0]
		value := option.value
		var before string
		if option.condition != "" {
			before = fmt.Sprintf("\nvar instanceID tauriplugin.SingleInstanceOption\nif %s { instanceID = %s }\n", option.condition, value)
			value = "instanceID"
		}
		setup.before = before
		setup.call = strings.TrimSuffix(setup.call, ")") + ", " + value + ")"
		return setup
	}
	if len(b.opts) == 0 {
		return pluginSetup{call: b.plugin.source}
	}
	call := strings.TrimSuffix(b.plugin.source, "()")
	variable := map[string]string{"window-state": "layoutOpts", "autostart": "loginOpts", "opener": "linkOpts", "log": "logOpts"}[b.plugin.name]
	var direct []string
	var setup strings.Builder
	for _, opt := range b.opts {
		if opt.condition == "" && setup.Len() == 0 {
			direct = append(direct, opt.value)
			continue
		}
		if setup.Len() == 0 {
			fmt.Fprintf(&setup, "\n%s:=[]%sOption{%s}\n", variable, call, strings.Join(direct, ", "))
		}
		if opt.condition != "" {
			fmt.Fprintf(&setup, "if %s {", opt.condition)
		}
		fmt.Fprintf(&setup, "%s=append(%s,%s)\n", variable, variable, opt.value)
		if opt.condition != "" {
			setup.WriteString("}\n")
		}
	}
	args := strings.Join(direct, ", ")
	if setup.Len() > 0 {
		args = variable + "..."
	}
	return pluginSetup{before: setup.String(), call: call + "(" + args + ")"}
}

// call accepts one complete Rust call. In particular an appended method such
// as a per-target formatter must not be mistaken for part of the arguments.
func (b *pluginBuilder) call(expr string) (name, arg string, ok bool) {
	open := strings.IndexByte(expr, '(')
	if open < 1 || !strings.HasSuffix(expr, ")") {
		return "", "", false
	}
	if stop, _ := matchBalanced(expr, open, '(', ')'); stop != len(expr) {
		return "", "", false
	}
	arg = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr[open+1:len(expr)-1]), ","))
	return b.scope.pluginPath(strings.TrimSpace(expr[:open])), arg, true
}

// Return quoted Go strings only. A Rust identifier must resolve to a
// literal string constant in the correct source module.
func (b *pluginBuilder) label(expr string) string {
	expr = strings.TrimSpace(expr)
	if name, arg, ok := b.call(expr); ok && (name == "String::from" || name == "std::string::String::from") {
		expr = arg
	}
	for _, suffix := range []string{".to_string()", ".to_owned()", ".into()"} {
		expr = strings.TrimSpace(strings.TrimSuffix(expr, suffix))
	}
	expr = strings.TrimSpace(strings.TrimPrefix(expr, "&"))
	if strings.HasPrefix(expr, `"`) || isRawStringStart(expr, 0) {
		if value, ok := decodeRustString(expr); ok {
			return strconv.Quote(value)
		}
		return ""
	}
	if b.plugin.name == "log" && b.scope.pluginPath(expr) == logCrate+"WEBVIEW_TARGET" {
		return `"webview"`
	}
	item := b.symbols.lookup(b.scope, expr)
	var value string
	if item == nil || !item.constant || json.Unmarshal([]byte(item.literal), &value) != nil {
		return ""
	}
	return strconv.Quote(value)
}

// A default setting can be represented by no option. Unknown methods or
// expressions invalidate the whole translation of this builder.
func (b *pluginBuilder) option(method, arg string) (string, bool) {
	var value string
	switch b.plugin.name {
	case "single-instance":
		switch method {
		case "callback":
			// A custom callback does not invalidate a literal dbus_id.
			return "", arg != ""
		case "dbus_id":
			if text := b.label(arg); text != "" {
				value = "tauriplugin.DBusID(" + text + ")"
			}
		}
	case "global-shortcut":
		return b.shortcutOption(method, arg)
	case "updater":
		return b.updaterOption(method, arg)
	case "sql":
		if method == "add_migrations" {
			value = b.sqlMigrations(arg)
		}
	case "log":
		return b.logOption(method, arg)
	case "window-state":
		value = b.windowOption(method, arg)
	case "opener":
		if method == "open_js_links_on_click" && (arg == "true" || arg == "false") {
			value = "tauriplugin.OpenLinksOnClick(" + arg + ")"
		}
	case "autostart":
		switch method {
		case "arg", "app_name":
			if text := b.label(arg); text != "" {
				if method == "arg" {
					value = "tauriplugin.AutostartArgs(" + text + ")"
				} else {
					value = "tauriplugin.AutostartName(" + text + ")"
				}
			}
		case "args":
			value = b.listOption("AutostartArgs", arg)
		case "macos_launcher":
			switch b.scope.pluginPath(arg) {
			case "tauri_plugin_autostart::MacosLauncher::LaunchAgent":
				return "", true
			case "tauri_plugin_autostart::MacosLauncher::AppleScript":
				value = "tauriplugin.AutostartAppleScript()"
			}
		}
	}
	return value, value != ""
}

func (b *pluginBuilder) listOption(name, arg string) string {
	args, ok := listValues(arg, b.label)
	if !ok {
		return ""
	}
	return "tauriplugin." + name + "(" + strings.Join(args, ", ") + ")"
}

func listValues(arg string, resolve func(string) string) ([]string, bool) {
	list := strings.TrimSpace(strings.TrimPrefix(arg, "&"))
	list = strings.TrimSpace(strings.TrimPrefix(list, "vec!"))
	if !strings.HasPrefix(list, "[") || !strings.HasSuffix(list, "]") {
		return nil, false
	}
	var args []string
	for _, part := range splitTopLevel(list[1:len(list)-1], ',') {
		label := strings.TrimSpace(part)
		if label == "" {
			continue
		}
		value := resolve(label)
		if value == "" {
			return nil, false
		}
		args = append(args, value)
	}
	return args, true
}

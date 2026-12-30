package migrate

import (
	"regexp"
	"strconv"
	"strings"
)

// Keep the configuration indices in source order. Looking up the options
// at runtime also picks up changes to the platform-specific configuration.
type desktopSetup struct {
	manualContext        bool
	contextCode          contextEdits
	channelHandler       string
	channelRegistrations int
	manualChannel        bool

	uriProtocols     bool
	protocols        []string
	startupOptions   []string
	manualStartup    bool
	resourceRequests bool
	setupResources   int
	runHandler       string
	runMode          appRunMode
	manualRun        bool
	pageLoad         string
	processTerminate string
	appPermission    string
	pageCallbacks    bool
	manualPage       bool
	managed          []string
	entryState       string
	manualState      bool
	steps            []*setupStep
	manual           bool
	nativeListeners  bool
	tray             bool
	trayEvents       []string
	setupTrayEvents  bool
	manualTrayEvents bool
	events           []string
	viewEvents       []string
	manualEvents     bool
	menu             string
	setMenu          bool
	manualMenu       bool
	manualMenuEvents bool
	setupMenuEvents  bool
	setupMenu        bool
	menuEvents       []string
}

type setupWindow struct {
	// A negative index selects ::new instead of ::from_config.
	index         int
	constructor   string
	edits         []builderOption
	discard       bool
	fallibleEdits bool
}

var (
	uriRegistration  = regexp.MustCompile(`\.\s*register_(?:asynchronous_)?uri_scheme_protocol\s*\(`)
	resourceRequest  = regexp.MustCompile(`\.\s*on_web_resource_request\s*\(`)
	setupEntry       = regexp.MustCompile(`^\s*(?:main|run)\s*\(\s*\)\s*\{\s*`)
	setupMethod      = regexp.MustCompile(`^\s*\.\s*(\w+)\s*\(`)
	setupClosure     = regexp.MustCompile(`^\s*(?:move\s*)?\|\s*([a-zA-Z_]\w*)\s*\|\s*\{`)
	setupReturn      = regexp.MustCompile(`\bOk\s*\(\s*\(\s*\)\s*\)\s*\}\s*,?\s*$`)
	setupConstructor = regexp.MustCompile(`^\s*([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*::\s*(from_config|new)\s*\(`)
	setupNumber      = regexp.MustCompile(`^-?[0-9][0-9_]*(?:\.[0-9_]*)?(?:[eE][+-]?[0-9][0-9_]*)?(?:f64)?$`)
	setupIndex       = regexp.MustCompile(`^(\w+)(?:\.handle\(\))?,&(\w+)\.config\(\)\.app\.windows\[([0-9]+)\],?$`)
)

// A setup callback can delay creation or choose windows at runtime.
// Only transfer a complete, direct setup on a single app builder. Never
// transfer just one call from a callback with other work or conditions.
func resolveDesktopSetup(modules []*rustModule, project string, records *stateRecords, plugins pluginSetups) desktopSetup {
	var plan desktopSetup
	state := plugins["window-state"]
	var hasWindowState bool
	if len(state.registrations) == 1 && !state.guestOnly && !state.unresolved {
		_, hasWindowState = state.registrations[0].onDesktop()
	}
	store := plugins["store"]
	var hasStore bool
	if len(store.registrations) == 1 && !store.guestOnly && !store.unresolved {
		_, hasStore = store.registrations[0].onDesktop()
	}
	files := plugins["fs"]
	var hasFS bool
	if len(files.registrations) == 1 && !files.guestOnly && !files.unresolved {
		_, hasFS = files.registrations[0].onDesktop()
	}
	shortcuts := plugins["global-shortcut"]
	var hasShortcuts bool
	if len(shortcuts.registrations) == 1 && !shortcuts.guestOnly && !shortcuts.unresolved {
		_, hasShortcuts = shortcuts.registrations[0].onDesktop()
	}
	links := plugins["deep-link"]
	var deepLinks bool
	if len(links.registrations) == 1 && !links.guestOnly {
		_, deepLinks = links.registrations[0].onDesktop()
	}
	builders := 0
	managed := 0
	var pages int
	var needsRun, hasContext, manualContext bool
	var uriProtocols, startupMethods, interceptors int
	var resourceRequests int
	var hasSetup, hasNativeListeners, hasEvents, hasMenu, hasMenuEvents, hasSetMenu, hasTray, hasTrayEvents bool
	for _, m := range modules {
		if m.path != "crate" {
			continue
		}
		for _, fn := range m.pluginFunctions {
			if !entryFunction.MatchString(fn.body) {
				continue
			}
			if anyDesktop, _ := fn.target.onDesktop(); anyDesktop {
				manualContext = manualContext || fn.manualContext
			}
			masked := fn.applicationMask()
			if !appContext.MatchString(masked) {
				continue
			}
			anyDesktop, allDesktops := fn.target.onDesktop()
			if !anyDesktop {
				continue
			}
			ops := fn.setupOperations(masked)
			registrations := len(uriRegistration.FindAllStringIndex(masked, -1))
			uriProtocols += registrations
			channels := len(channelCall.FindAllStringIndex(masked, -1))
			interceptors += channels
			options := len(startupOption.FindAllStringIndex(masked, -1))
			startupMethods += options
			resourceRequests += len(resourceRequest.FindAllStringIndex(ops, -1))
			fn.conditional = !allDesktops
			builders++
			hasContext = hasContext || !fn.contextCode.empty()
			hasSetupCall := strings.Contains(ops, "setup")
			tray := hasSetupCall && mentionsSetupTray(m, masked)
			if cb := fn.callback; cb != nil {
				tray = tray || mentionsSetupTray(cb.scope, ops[len(masked)+1:])
			}
			trayEvents := trayEventCall.MatchString(ops)
			setMenu := hasSetupCall && menuChange.MatchString(ops)
			startup := fn.namedSetup || hasSetupCall && (mentionsSetupWindow(m, ops) || shortcutSetupCall.MatchString(ops) || fsSetupCall.MatchString(ops) || deepLinkSetupCall.MatchString(ops) || removePluginCall.MatchString(ops) || len(store.registrations) > 0 && mentionsSetupStore(m, ops))
			native := hasSetupCall && mentionsSetupListener(ops)
			listeners := windowListener.MatchString(ops)
			menu, menuEvents := appMenuCall.MatchString(ops), appMenuListener.MatchString(ops)
			count := len(manageCall.FindAllStringIndex(ops, -1))
			managed += count
			hooks := len(pageCallback.FindAllStringIndex(ops, -1))
			pages += hooks
			run := runBuildContext.MatchString(masked) && runAfterBuild.MatchString(masked)
			needsRun = needsRun || run
			if fn.contextCode.empty() && channels == 0 && options == 0 && registrations == 0 && len(fn.setupPlugins) == 0 && !run && hooks == 0 && count == 0 && !startup && !native && !tray && !trayEvents && !setMenu && !listeners && !menu && !menuEvents {
				continue
			}
			hasTray = hasTray || tray
			hasTrayEvents = hasTrayEvents || trayEvents
			hasSetMenu = hasSetMenu || setMenu
			hasMenu = hasMenu || menu
			hasMenuEvents = hasMenuEvents || menuEvents
			hasSetup = hasSetup || startup
			hasNativeListeners = hasNativeListeners || native
			hasEvents = hasEvents || listeners
			b := pluginBuilder{scope: m, symbols: defaultSymbols(modules), project: project, file: fn.file, stateRecords: records, deepLinks: deepLinks, hasStore: hasStore, hasFS: hasFS, hasShortcuts: hasShortcuts, hasWindowState: hasWindowState}
			if registrations > 0 {
				b.protocols = protocolFunctions(modules)
			}
			fn, masked = joinAppBuilder(m, fn, masked)
			args, mode, builderStart := b.runCall(fn, masked)
			plan = b.directDesktopSetup(fn, masked, builderStart)
			if allDesktops {
				plan.contextCode = fn.contextCode
			}
			if run {
				plan.runMode = mode
				valid := builderStart != 0
				if valid {
					plan.runHandler, valid = b.desktopRunHandler(modules, masked, builderStart, args)
				}
				plan.manualRun = !valid
			}
		}
	}
	if builders > 1 {
		plan = desktopSetup{manualRun: needsRun}
	}
	plan.manualContext = manualContext || hasContext && plan.contextCode.empty()
	if plan.manualContext {
		plan.contextCode = contextEdits{}
	}
	if interceptors != plan.channelRegistrations {
		plan.channelHandler = ""
	}
	plan.manualChannel = interceptors > 0 && plan.channelHandler == ""
	plan.manualStartup = startupMethods != len(plan.startupOptions)
	if plan.manualStartup {
		plan.startupOptions = nil
	}
	plan.uriProtocols = uriProtocols != len(plan.protocols)
	if plan.uriProtocols {
		plan.protocols = nil
	}
	plan.resourceRequests = resourceRequests > plan.setupResources
	plan.pageCallbacks = pages > 0
	plan.manualPage = plan.manualPage || pages > 0 && plan.pageLoad == "" && plan.processTerminate == "" && plan.appPermission == "" && len(plan.viewEvents) == 0 && len(plan.steps) == 0
	plan.manualState = managed > len(plan.managedValues())
	plan.tray = hasTray
	plan.nativeListeners = hasNativeListeners
	plan.manualTrayEvents = hasTrayEvents && len(plan.trayEvents) == 0 && !plan.setupTrayEvents
	plan.setMenu = hasSetMenu || plan.setupMenu && !hasTray
	plan.manualMenu = plan.manualMenu || hasMenu && plan.menu == "" && !plan.setupMenu
	plan.manualMenuEvents = hasMenuEvents && len(plan.menuEvents) == 0 && !plan.setupMenuEvents
	plan.manual = hasSetup && len(plan.steps) == 0
	if hasEvents && len(plan.events) == 0 && len(plan.steps) == 0 {
		plan.manualEvents = true
	}
	return plan
}

func mentionsSetupWindow(m *rustModule, masked string) bool {
	if appControlCall.MatchString(masked) || strings.Contains(masked, "WindowBuilder") || strings.Contains(masked, "add_child") || strings.Contains(masked, "get_window") || strings.Contains(masked, "get_webview") || strings.Contains(masked, "from_config") {
		return true
	}
	for _, call := range rustPluginCall.FindAllStringSubmatch(masked, -1) {
		switch m.pluginPath(call[1]) {
		case "tauri::WebviewWindowBuilder::new", "tauri::webview::WebviewWindowBuilder::new", "tauri::WindowBuilder::new", "tauri::window::WindowBuilder::new", "tauri::webview::WebviewBuilder::new", "tauri::WebviewBuilder::new":
			return true
		}
	}
	return false
}

func (b *pluginBuilder) appChain(fn pluginFunction, masked string, builderStart int) (*pluginBuilder, int) {
	m := b.scope
	start := setupEntry.FindStringIndex(masked)
	if start == nil || fn.conditional {
		return nil, 0
	}
	pos := start[1]
	if builderStart != 0 {
		pos = builderStart
	} else {
		// Local plugin bindings and use statements often precede a direct
		// app builder. Retain the setup on that builder, without walking
		// into conditionals or closures.
		for pos < len(masked) {
			id, _ := readIdent(masked, pos)
			if id != "let" && id != "use" {
				break
			}
			stop := setupTerminator(masked[pos:])
			if stop < 0 {
				return nil, 0
			}
			pos = skipSpacesAndNewlines(masked, pos+stop+1)
		}
	}
	local := *b
	m = m.withImports(scanBlockImports(masked).at(pos))
	local.scope = m
	b = &local
	builder := rustConstructor.FindStringSubmatch(masked[pos:])
	if builder == nil || !strings.HasPrefix(masked[pos:], builder[0]) || m.pluginPath(builder[1]) != "tauri::Builder" {
		return nil, 0
	}
	pos += len(builder[0])
	return b, pos
}

func (b *pluginBuilder) directDesktopSetup(fn pluginFunction, masked string, builderStart int) desktopSetup {
	b, pos := b.appChain(fn, masked, builderStart)
	if b == nil {
		return desktopSetup{}
	}
	ops := fn.setupOperations(masked)
	entryPrefix := fn.body[:pos]
	var plan desktopSetup
	entry := setupParser{pluginBuilder: b}
	if manageCall.MatchString(ops) {
		entry.arcVars, plan.entryState = b.entryArcs(entryPrefix)
	}
	var setup, menu bool
	threadGuards := fn.threadGuards
	pendingPages := len(pageCallback.FindAllStringIndex(ops, -1))
	remainingTrays := len(trayEventCall.FindAllStringIndex(ops, -1))
	manualViews, manualTerminate, manualPermission := false, false, false
	remaining := len(windowListener.FindAllStringIndex(ops, -1))
	remainingMenus := len(appMenuListener.FindAllStringIndex(ops, -1))
	for {
		method := setupMethod.FindStringSubmatch(masked[pos:])
		if method == nil {
			return desktopSetup{}
		}
		open := pos + len(method[0]) - 1
		end, _ := matchBalanced(masked, open, '(', ')')
		if end <= open+1 || masked[end-1] != ')' {
			return desktopSetup{}
		}
		switch method[1] {
		case "setup":
			if setup {
				return desktopSetup{}
			}
			setup = true
			body := masked[open+1 : end-1]
			if cb := fn.callback; cb != nil {
				body = cb.fn.applicationMask()[cb.open:]
			}
			// A menu supplied to a tray or window inside setup must not
			// trigger advice to install that menu on the whole application.
			plan.setupMenu = appMenuCall.MatchString(body)
			plan.steps = b.setupWindowCalls(fn.body[open+1:end-1], fn, entry.arcVars)
			if len(plan.steps) > 0 {
				plan.setupResources = len(resourceRequest.FindAllStringIndex(body, -1))
				pendingPages -= len(pageCallback.FindAllStringIndex(body, -1))
				remaining -= len(windowListener.FindAllStringIndex(body, -1))
				registered := len(appMenuListener.FindAllStringIndex(body, -1))
				remainingMenus -= registered
				plan.setupMenuEvents = registered > 0
				trays := len(trayEventCall.FindAllStringIndex(body, -1))
				remainingTrays -= trays
				plan.setupTrayEvents = trays > 0
			}
		case "menu":
			if menu {
				return desktopSetup{}
			}
			menu = true
			plan.menu = b.applicationMenu(fn.body[open+1 : end-1])
			plan.manualMenu = plan.menu == ""
		case "on_tray_icon_event":
			if handler := b.trayHandler(fn.body[open+1:end-1], false); handler != "" {
				plan.trayEvents = append(plan.trayEvents, handler)
				remainingTrays--
			}
		case "on_menu_event":
			if handler := b.menuHandler(fn.body[open+1:end-1], false); handler != "" {
				plan.menuEvents = append(plan.menuEvents, handler)
				remainingMenus--
			}
		case "on_page_load":
			// Tauri keeps the last app-level page load handler.
			plan.pageLoad = b.pageHandler(fn.body[open+1:end-1], false, false)
			pendingPages--
			plan.manualPage = plan.pageLoad == ""
		case "on_permission_request":
			plan.appPermission = b.webviewPolicy(method[1], strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(fn.body[open+1:end-1]), ",")))
			pendingPages--
			manualPermission = plan.appPermission == ""
		case "on_web_content_process_terminate":
			plan.processTerminate = b.terminationHandler(fn.body[open+1 : end-1])
			pendingPages--
			manualTerminate = plan.processTerminate == ""
		case "on_webview_event":
			if handler := b.desktopEventHandler(fn.body[open+1:end-1], nil, true); handler != "" {
				plan.viewEvents = append(plan.viewEvents, handler)
				pendingPages--
			} else {
				manualViews = true
			}
		case "on_window_event":
			if handler := b.windowHandler(fn.body[open+1:end-1], nil); handler != "" {
				plan.events = append(plan.events, handler)
				remaining--
			}
		case "run", "build":
			if method[1] == "build" && builderStart == 0 {
				return desktopSetup{}
			}
			if match := appContext.FindStringIndex(masked[pos:end]); match == nil || strings.TrimSpace(masked[pos:pos+match[0]]) != "" {
				return desktopSetup{}
			}
			// Builder handlers share one registration order. Leave the whole
			// group to the caller if any registration cannot be resolved.
			plan.manualPage = plan.manualPage || manualTerminate || manualPermission || pendingPages != 0
			if manualViews {
				plan.viewEvents = nil
			}
			if remainingTrays != 0 {
				plan.trayEvents = nil
				if plan.setupTrayEvents {
					plan.steps = withoutTrayListeners(plan.steps)
					plan.setupTrayEvents = false
				}
			}
			if remainingMenus != 0 {
				plan.menuEvents = nil
				if plan.setupMenuEvents {
					plan.steps = withoutMenuListeners(plan.steps)
					plan.setupMenuEvents = false
				}
			}
			if remaining != 0 {
				plan.manualEvents = true
				plan.events = nil
			}
			return plan
		case "manage":
			arg := fn.body[open+1 : end-1]
			v := entry.arcReference(arg)
			if v == "" {
				_, v = b.managedValue(arg)
			}
			if v != "" {
				plan.managed = append(plan.managed, v)
			}
		case "any_thread":
			if strings.TrimSpace(fn.body[open+1:end-1]) == "" {
				opt := "\nopts=append(opts,gourirt.WithAnyThread())\n"
				if len(threadGuards) != 0 {
					if guard := threadGuards[0]; guard != "" {
						opt = "\nif " + guard + "{" + opt + "}\n"
					}
					threadGuards = threadGuards[1:]
				}
				plan.startupOptions = append(plan.startupOptions, opt)
			}
		case "invoke_system", "append_invoke_initialization_script", "device_event_filter", "enable_macos_default_menu", "activate_ignoring_other_apps":
			if opt := b.startupOption(method[1], fn.body[open+1:end-1], entryPrefix); opt != "" {
				plan.startupOptions = append(plan.startupOptions, opt)
			}
		case "register_uri_scheme_protocol", "register_asynchronous_uri_scheme_protocol":
			b.prefix = masked[:pos]
			if opt := b.protocolOption(fn.body[open+1:end-1], method[1] == "register_asynchronous_uri_scheme_protocol"); opt != "" {
				plan.protocols = append(plan.protocols, opt)
			}
		case "channel_interceptor":
			plan.channelRegistrations++
			plan.channelHandler = b.channelInterceptor(fn.body[open+1 : end-1])
		case "invoke_handler", "plugin", "plugin_boxed":
			// These builder methods preserve the setup callback.
		default:
			return desktopSetup{}
		}
		pos = end
	}
}

// Keep a named builder only across adjacent statements. Moving a deferred
// from_config or parent lookup past another operation could change its result.
type localBuilder struct {
	name   string
	window *setupWindow
}

// creation returns the end of build(), or -1 when the expression ends
// with an unconsumed builder. Only a local binding may keep that builder.
func (p *setupParser) creation(body string, bindings map[string]*setupStep, pending *localBuilder, menus *menuParser, popup *popupContext) (*setupWindow, int) {
	var window *setupWindow
	var pos int
	if pending != nil {
		name, end := readIdent(body, 0)
		if name != pending.name {
			return nil, 0
		}
		window, pos = pending.window, end
	} else {
		call := setupConstructor.FindStringSubmatch(body)
		if call == nil {
			return nil, 0
		}
		var ok bool
		window, pos, ok = p.startWindow(body, call)
		if !ok {
			return nil, 0
		}
	}
	for {
		method := setupMethod.FindStringSubmatch(body[pos:])
		if method == nil {
			if strings.TrimSpace(body[pos:]) == "" {
				return window, -1
			}
			return nil, 0
		}
		open := pos + len(method[0]) - 1
		end, _ := matchBalanced(body, open, '(', ')')
		if end <= open+1 || body[end-1] != ')' {
			return nil, 0
		}
		arg := strings.TrimSpace(body[open+1 : end-1])
		pos = end
		if method[1] == "build" && arg == "" {
			break
		}
		if method[1] == "on_menu_event" {
			handler := p.menuHandler(arg, true)
			if handler == "" {
				return nil, 0
			}
			window.edits = append(window.edits, builderOption{value: ".OnMenuEvent(" + handler + ")"})
			continue
		}
		if method[1] == "menu" {
			if menus == nil {
				menus = &menuParser{pluginBuilder: p.pluginBuilder, app: p.app}
			}
			root := menus.value(strings.TrimSpace(strings.TrimSuffix(arg, ",")))
			if !menus.complete(root) {
				return nil, 0
			}
			clear(menus.locals)
			window.fallibleEdits = true
			window.edits = append(window.edits, builderOption{value: ".Menu(" + root.expression() + ")"})
			continue
		}
		if method[1] == "icon" {
			icon := p.setupIcon(strings.TrimSpace(strings.TrimSuffix(arg, ",")), p.app)
			stop, ok := consumeBuilderResult(body, pos)
			if icon == "" || !ok {
				return nil, 0
			}
			pos = stop
			window.fallibleEdits = true
			window.edits = append(window.edits, builderOption{value: ".Icon(" + icon + ")"})
			continue
		}
		if method[1] == "parent" || method[1] == "owner" || method[1] == "transient_for" {
			name, borrowed := strings.CutPrefix(strings.TrimSpace(strings.TrimSuffix(arg, ",")), "&")
			parent := bindings[strings.TrimSpace(name)]
			if !borrowed || parent == nil {
				return nil, 0
			}
			var ok bool
			pos, ok = consumeBuilderResult(body, pos)
			if !ok {
				return nil, 0
			}
			window.edits = append(window.edits, builderOption{value: "." + rustIdentToGoPascal(method[1]) + "(" + parent.use() + ")"})
			window.fallibleEdits = true
			continue
		}
		option := popup.option(p.pluginBuilder, method[1], arg)
		if option == "" {
			option = p.windowEdit(method[1], arg)
		}
		if option == "" {
			return nil, 0
		}
		window.edits = append(window.edits, builderOption{value: option})
	}
	return window, pos
}

func (p *setupParser) startWindow(body string, call []string) (*setupWindow, int, bool) {
	switch p.scope.pluginPath(call[1]) {
	case "tauri::WebviewWindowBuilder", "tauri::webview::WebviewWindowBuilder":
	default:
		return nil, 0, false
	}
	open := len(call[0]) - 1
	end, _ := matchBalanced(body, open, '(', ')')
	if end <= open+1 || body[end-1] != ')' {
		return nil, 0, false
	}
	window, ok := p.setupWindow(p.app, call[2], body[open+1:end-1])
	if !ok {
		return nil, 0, false
	}
	pos := end
	if window.index >= 0 {
		pos, ok = consumeBuilderResult(body, pos)
		if !ok {
			return nil, 0, false
		}
	}
	return &window, pos, true
}

func (b *pluginBuilder) setupWindow(app, constructor, args string) (setupWindow, bool) {
	if constructor == "from_config" {
		match := setupIndex.FindStringSubmatch(strings.Join(strings.Fields(args), ""))
		if match == nil || match[1] != app || match[2] != app {
			return setupWindow{}, false
		}
		idx, err := strconv.ParseUint(match[3], 10, 31)
		return setupWindow{index: int(idx)}, err == nil
	}
	parts := splitTopLevel(strings.TrimSuffix(strings.TrimSpace(args), ","), ',')
	if len(parts) != 3 {
		return setupWindow{}, false
	}
	owner := strings.Join(strings.Fields(parts[0]), "")
	if owner != app && owner != app+".handle()" {
		return setupWindow{}, false
	}
	init := b.setupWebviewBuilder(parts[1], parts[2], false)
	return setupWindow{index: -1, constructor: init}, init != ""
}

// WebviewUrl in Rust is an enum. In particular External need not be an
// HTTP address, and CustomProtocol can contain an HTTP address.
func (b *pluginBuilder) setupWebviewBuilder(label, raw string, child bool) string {
	label = b.label(label)
	name, arg, ok := b.call(strings.TrimSpace(raw))
	if !ok || label == "" {
		return ""
	}
	builder, args := "gourirt.NewWebviewWindowBuilder", "app,"+label
	if child {
		builder, args = "gourirt.NewWebviewBuilder", label
	}
	variant := lastRustName(name)
	if tauriWindowName(strings.TrimSuffix(name, "::"+variant)) != "WebviewUrl" {
		return ""
	}
	var value string
	switch variant {
	case "default", "App":
		value = b.setupAppPage(variant, arg)
		if value == "" {
			return ""
		}
	case "External", "CustomProtocol":
		literal := b.navigationLiteral(arg)
		if literal == "" {
			return ""
		}
		builder += "WithURL"
		value = "gourirt.WebviewURL{Kind:gourirt.WebviewURL" + variant + ",Value:" + literal + "}"
	default:
		return ""
	}
	return builder + "(" + args + "," + value + ")"
}

func (b *pluginBuilder) setupAppPage(variant, arg string) string {
	var value string
	switch variant {
	case "default":
		if arg != "" {
			return ""
		}
		value = `"index.html"`
	case "App":
		value = b.setupPath(arg)
		// Leave ambiguous app paths to the author instead of implicitly
		// interpreting them as an external URL in configuration mode.
		path, err := strconv.Unquote(value)
		if err != nil || strings.ContainsAny(path, ":\\\r\n\t") || strings.HasPrefix(path, "//") {
			return ""
		}
	}
	return value
}

func (b *pluginBuilder) setupPath(arg string) string {
	for _, suffix := range []string{".into()", ".to_path_buf()", ".to_owned()"} {
		if inner, ok := strings.CutSuffix(arg, suffix); ok {
			arg = strings.TrimSpace(inner)
			break
		}
	}
	if name, path, ok := b.call(arg); ok && (name == "std::path::PathBuf::from" || name == "std::path::Path::new") {
		arg = path
	}
	return b.label(arg)
}

// The method names and values copied to Go must all be known. Keep calls in
// source order, including repeated setters and fractional logical dimensions.
func (b *pluginBuilder) windowEdit(method, arg string) string {
	arg = strings.TrimSpace(strings.TrimSuffix(arg, ","))
	switch method {
	case "center", "prevent_overflow", "disable_drag_drop_handler", "auto_resize", "focus", "enable_clipboard_access":
		if arg != "" {
			return ""
		}
	case "disable_javascript":
		if arg != "" {
			return ""
		}
		return ".DisableJavaScript()"
	case "theme":
		arg = b.setupTheme(arg)
		if arg == "" {
			return ""
		}
	case "prevent_overflow_with_margin", "traffic_light_position":
		kind := "Size"
		if method == "traffic_light_position" {
			kind = "Position"
		}
		arg = b.setupGeometry(arg, kind)
		if arg == "" {
			return ""
		}
	case "profile_identifier", "data_store_identifier":
		arg = b.setupProfile(arg)
		if arg == "" {
			return ""
		}
	case "title_bar_style":
		arg = b.setupTitleBarStyle(arg)
		if arg == "" {
			return ""
		}
	case "background_color":
		channels := b.setupColor(arg)
		if channels == nil {
			return ""
		}
		arg = strings.Join(channels, ", ")
	case "background_throttling":
		path := b.scope.pluginPath(arg)
		ns, variant, ok := strings.Cut(path, "::BackgroundThrottlingPolicy::")
		if !ok || (ns != "tauri::utils::config" && ns != "tauri_utils::config") {
			return ""
		}
		switch variant {
		case "Disabled", "Suspend", "Throttle":
			arg = "gourirt.BackgroundThrottling" + variant
		default:
			return ""
		}
	case "scroll_bar_style":
		switch b.scope.pluginPath(arg) {
		case "tauri::webview::ScrollBarStyle::Default":
			arg = "gourirt.ScrollBarStyleDefault"
		case "tauri::webview::ScrollBarStyle::FluentOverlay":
			arg = "gourirt.ScrollBarStyleFluentOverlay"
		default:
			return ""
		}
	case "on_page_load", "on_document_title_changed":
		arg = b.pageHandler(arg, true, method == "on_document_title_changed")
		if arg == "" {
			return ""
		}
	case "on_new_window", "on_download", "on_permission_request":
		arg = b.webviewPolicy(method, arg)
		if arg == "" {
			return ""
		}
	case "on_web_resource_request":
		arg = b.resourceHandler(arg)
		if arg == "" {
			return ""
		}
	case "on_navigation":
		arg = b.navigationHandler(arg)
		if arg == "" {
			return ""
		}
	case "initialization_script", "initialization_script_for_all_frames":
		arg = b.script(arg, ".js", ".mjs", ".cjs")
		if arg == "" {
			return ""
		}
	case "title", "user_agent", "tabbing_identifier", "window_classname", "additional_browser_args":
		arg = b.label(arg)
		if arg == "" {
			return ""
		}
	case "effects":
		arg = b.setupEffects(arg)
		if arg == "" {
			return ""
		}
	case "inner_size_constraints":
		arg = b.controlRecord(arg, "WindowSizeConstraints")
		if arg == "" {
			return ""
		}
	case "data_directory", "extensions_path":
		arg = b.setupPath(arg)
		if arg == "" {
			return ""
		}
	case "proxy_url":
		arg = b.navigationLiteral(arg)
		if arg == "" {
			return ""
		}
		return ".ProxyURL(" + arg + ")"
	case "position", "inner_size", "min_inner_size", "max_inner_size":
		parts := splitTopLevel(arg, ',')
		if len(parts) != 2 {
			return ""
		}
		for i, part := range parts {
			parts[i] = b.setupFloat(part)
			if parts[i] == "" {
				return ""
			}
		}
		arg = strings.Join(parts, ", ")
	case "resizable", "visible", "focused", "focusable", "closable", "fullscreen",
		"maximized", "maximizable", "minimizable", "decorations", "always_on_top", "always_on_bottom",
		"visible_on_all_workspaces", "skip_taskbar", "shadow", "transparent", "hidden_title",
		"accept_first_mouse", "content_protected", "incognito", "zoom_hotkeys_enabled",
		"browser_accelerator_keys", "browser_extensions_enabled", "general_autofill_enabled", "devtools", "allow_link_preview",
		"drag_and_drop", "no_redirection_bitmap", "use_https_scheme", "limit_navigations_to_app_bound_domains":
		if arg = b.setupLiteral(arg, "bool"); arg == "" {
			return ""
		}
		if method == "use_https_scheme" {
			return ".UseHTTPSScheme(" + arg + ")"
		}
	default:
		return ""
	}
	return "." + rustIdentToGoPascal(method) + "(" + arg + ")"
}

func (b *pluginBuilder) setupTitleBarStyle(arg string) string {
	kind, style, ok := strings.Cut(b.scope.pluginPath(arg), "::TitleBarStyle::")
	if !ok || (kind != "tauri" && kind != "tauri::utils" && kind != "tauri_utils") {
		return ""
	}
	switch style {
	case "Visible", "Transparent", "Overlay":
		return "gourirt.TitleBarStyle" + style
	}
	return ""
}

func (b *pluginBuilder) setupColor(arg string) []string {
	name, components, ok := b.call(arg)
	if !ok {
		return nil
	}
	switch name {
	case "tauri::window::Color", "tauri::webview::Color", "tauri::utils::config::Color", "tauri_utils::config::Color":
	default:
		return nil
	}
	channels := splitTopLevel(components, ',')
	if len(channels) != 4 {
		return nil
	}
	for i, c := range channels {
		v, ok := setupByte(b.setupLiteral(c, "u8"))
		if !ok {
			return nil
		}
		channels[i] = v
	}
	return channels
}

// setupProfile requires a complete literal [u8; 16]. Implicitly filling
// missing bytes with zero could silently open a different store.
func (b *pluginBuilder) setupProfile(arg string) string {
	arg = b.setupLiteral(arg, "[u8;16]")
	if len(arg) < 2 || arg[0] != '[' || arg[len(arg)-1] != ']' {
		return ""
	}
	inner := strings.TrimSpace(arg[1 : len(arg)-1])
	var bytes []string
	if item, count, repeated := strings.Cut(inner, ";"); repeated {
		if strings.TrimSpace(count) != "16" && strings.TrimSpace(count) != "16usize" {
			return ""
		}
		for range 16 {
			bytes = append(bytes, item)
		}
	} else {
		bytes = strings.Split(strings.TrimSuffix(inner, ","), ",")
	}
	if len(bytes) != 16 {
		return ""
	}
	for i, item := range bytes {
		v, ok := setupByte(strings.TrimSpace(item))
		if !ok {
			return ""
		}
		bytes[i] = v
	}
	return "[16]byte{" + strings.Join(bytes, ", ") + "}"
}

// setupByte reads Rust u8 literals. Unlike Go, a leading zero alone
// does not switch a decimal integer to octal.
func setupByte(s string) (string, bool) {
	return setupUnsigned(s, "u8", 8)
}

func setupUnsigned(s, suffix string, bits int) (string, bool) {
	if len(s) == 0 || s[0] < '0' || s[0] > '9' {
		return "", false
	}
	s = strings.ReplaceAll(strings.TrimSuffix(s, suffix), "_", "")
	base := 10
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0b") || strings.HasPrefix(s, "0o") {
		base = 0
	}
	n, err := strconv.ParseUint(s, base, bits)
	return strconv.FormatUint(n, 10), err == nil
}

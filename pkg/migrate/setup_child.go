package migrate

import (
	"fmt"
	"maps"
	"regexp"
	"strings"
)

// A Window does not imply a same-label WebviewWindow. Keep these bindings
// separate so an operation on a Webview always reaches its own dispatcher.
type childSetup struct {
	*setupParser
	handles  map[string]*setupStep
	builders map[string]string
}

var nativeLookup = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*(?:handle\s*\(\s*\)\s*\.\s*)?(get_window|get_webview)\s*\(`)

// setupArguments returns the arguments of a single Rust call and the
// offset immediately after the closing parenthesis. A zero offset means
// the call was incomplete.
func setupArguments(stmt string, open int) (string, int) {
	end, _ := matchBalanced(stmt, open, '(', ')')
	if end <= open+1 || stmt[end-1] != ')' {
		return "", 0
	}
	args := strings.TrimSpace(stmt[open+1 : end-1])
	return strings.TrimSpace(strings.TrimSuffix(args, ",")), end
}

func setupNextMethod(stmt string, pos int) (string, string, int) {
	m := setupMethod.FindStringSubmatch(stmt[pos:])
	if m == nil {
		return "", "", 0
	}
	arg, end := setupArguments(stmt, pos+len(m[0])-1)
	if end == 0 {
		return "", "", 0
	}
	return m[1], arg, end
}

func (s childSetup) eventHandle(name string, windows map[string]*setupStep) *setupStep {
	if handle := s.handles[name]; handle != nil {
		return handle
	}
	if step := windows[name]; step != nil && !step.openedURLs {
		return step
	}
	return nil
}

// An event listener belongs to the exact handle that registered it. The
// callback may capture another window or child whose label is different.
func (s childSetup) eventRegistration(stmt string, windows map[string]*setupStep) (string, bool) {
	name, stop := readIdent(stmt, 0)
	if name == "" || name == "_" {
		return "", false
	}
	target := s.eventHandle(name, windows)
	if target == nil {
		return "", false
	}
	method, arg, end := setupNextMethod(stmt, stop)
	webview := method == "on_webview_event"
	if !webview && method != "on_window_event" {
		return "", false
	}
	if strings.TrimSpace(stmt[end:]) != "" || target.native != "" && webview != target.nativeView {
		return "", true
	}
	captures := make(map[string]*setupStep, len(windows)+len(s.handles))
	maps.Copy(captures, windows)
	maps.Copy(captures, s.handles)
	handler := s.desktopEventHandler(arg, captures, webview)
	if handler == "" {
		return "", true
	}
	call := "OnWindowEvent"
	if webview {
		call = "OnWebviewEvent"
	}
	return fmt.Sprintf("%s.%s(%s)\n", target.use(), call, handler), true
}

func (s childSetup) statement(step *setupStep, binding, stmt string, menus *menuParser, popup *popupContext) (handled, ok bool) {
	bound := binding != "" && binding != "_"
	if bound && s.builders[binding] != "" {
		return true, false
	}
	if m := setupClone.FindStringSubmatch(stmt); m != nil && bound {
		if original, ok := s.handles[m[1]]; ok {
			s.handles[binding] = original
			return true, true
		}
	}
	var view bool
	var expr string
	var fallible bool
	var end int
	if m := nativeLookup.FindStringSubmatch(stmt); m != nil && m[1] == s.app {
		arg, stop := setupArguments(stmt, len(m[0])-1)
		if stop == 0 {
			return true, false
		}
		end = stop
		label := s.label(arg)
		next, ok := consumeBuilderResult(stmt, end)
		if label == "" || !ok || !strings.HasPrefix(strings.TrimSpace(stmt[end:]), ".") {
			return true, false
		}
		view = m[2] == "get_webview"
		step.nativeGet = true
		if tail := strings.TrimSpace(stmt[next:]); tail != "" {
			if view || bound {
				return true, false
			}
			step.statement = s.positionerAction(tail, step)
			if step.statement == "" {
				return true, false
			}
		}
		expr = "gourirt." + rustIdentToGoPascal(m[2]) + "(app," + label + ")"
	} else if call := setupConstructor.FindStringSubmatch(stmt); call != nil {
		switch s.scope.pluginPath(call[1]) {
		case "tauri::webview::WebviewBuilder", "tauri::WebviewBuilder":
			builder := s.webviewBuilder(stmt, popup)
			if !bound || builder == "" {
				return true, false
			}
			s.builders[binding] = builder
			delete(s.handles, binding)
			return true, true
		case "tauri::window::WindowBuilder", "tauri::WindowBuilder":
			expr, end, fallible = s.windowBuilder(stmt, call, menus)
		default:
			return false, false
		}
	} else {
		name, stop := readIdent(stmt, 0)
		target, ok := s.handles[name]
		if !ok {
			return false, false
		}
		tail := stmt[stop:]
		method := setupMethod.FindStringSubmatch(tail)
		if method == nil {
			return true, false
		}
		if method[1] != "add_child" {
			if bound {
				return true, false
			}
			if !target.nativeView {
				if code := s.positionerAction(tail, target); code != "" {
					step.statement = code
					return true, true
				}
			}
			if target.nativeView && method[1] == "reparent" {
				step.call, step.discard = s.reparent(tail)
			} else {
				step.call, step.discard = s.nativeWindowAction(target.nativeView, method[1], tail, s.app)
			}
			step.handle = target.use()
			return true, step.call != ""
		}
		if target.nativeView {
			return true, false
		}
		var args string
		args, end = setupArguments(stmt, stop+len(method[0])-1)
		if end == 0 {
			return true, false
		}
		parts := menuArgs(args)
		if len(parts) != 3 {
			return true, false
		}
		builder := s.builders[parts[0]]
		if builder != "" {
			delete(s.builders, parts[0])
		} else {
			builder = s.webviewBuilder(parts[0], popup)
		}
		pos, size := s.setupGeometry(parts[1], "Position"), s.setupGeometry(parts[2], "Size")
		if builder == "" || pos == "" || size == "" {
			return true, false
		}
		view = true
		expr = builder + ".Build(" + target.use() + "," + pos + "," + size + ")"
	}
	if expr == "" {
		return true, false
	}
	if !step.nativeGet {
		tail, discard, ok := setupResult(stmt, end)
		if !ok || tail != "" || discard && bound {
			return true, false
		}
		if !view {
			// An ignored build result still propagates errors from
			// constructing the builder, menu or parent.
			if discard && fallible {
				expr += ".BuildOptional()"
				discard = false
			} else {
				expr += ".Build()"
			}
		}
		step.discard = discard
	}
	step.native = expr
	if bound {
		step.nativeView = view
		s.handles[binding] = step
	}
	return true, true
}

func (s childSetup) windowBuilder(stmt string, call []string, menus *menuParser) (string, int, bool) {
	fallible := call[2] == "from_config"
	args, pos := setupArguments(stmt, len(call[0])-1)
	if pos == 0 {
		return "", 0, false
	}
	var expr string
	if call[2] == "from_config" {
		w, ok := s.setupWindow(s.app, "from_config", args)
		if !ok {
			return "", 0, false
		}
		pos, ok = consumeBuilderResult(stmt, pos)
		if !ok {
			return "", 0, false
		}
		if w.local != "" {
			expr = "gourirt.WindowBuilderFromOptions(app," + w.local + ")"
		} else {
			expr = fmt.Sprintf("gourirt.WindowBuilderFromConfig(app,%s)", w.index)
		}
	} else {
		parts := menuArgs(args)
		if len(parts) != 2 {
			return "", 0, false
		}
		owner := strings.Join(strings.Fields(parts[0]), "")
		label := s.label(parts[1])
		if (owner != s.app && owner != s.app+".handle()") || label == "" {
			return "", 0, false
		}
		expr = "gourirt.NewWindowBuilder(app," + label + ")"
	}
	for {
		method, arg, end := setupNextMethod(stmt, pos)
		pos = end
		switch method {
		case "build":
			if arg != "" {
				return "", 0, false
			}
			return expr, pos, fallible
		case "icon":
			icon := s.setupIcon(arg, s.app)
			stop, ok := consumeBuilderResult(stmt, pos)
			if icon == "" || !ok {
				return "", 0, false
			}
			pos = stop
			fallible = true
			expr += ".Icon(" + icon + ")"
		case "menu":
			root := menus.value(arg)
			if !menus.complete(root) {
				return "", 0, false
			}
			clear(menus.locals)
			fallible = true
			expr += ".Menu(" + root.expression() + ")"
		case "on_menu_event":
			handler := s.menuHandler(arg, true)
			if handler == "" {
				return "", 0, false
			}
			expr += ".OnMenuEvent(" + handler + ")"
		case "parent", "owner", "transient_for":
			fallible = true
			name, borrowed := strings.CutPrefix(arg, "&")
			parent, found := s.handles[strings.TrimSpace(name)]
			var ok bool
			pos, ok = consumeBuilderResult(stmt, pos)
			if !ok || !borrowed || !found || parent.nativeView {
				return "", 0, false
			}
			expr += "." + rustIdentToGoPascal(method) + "(" + parent.use() + ")"
		case "center", "prevent_overflow", "prevent_overflow_with_margin", "focus", "theme", "title_bar_style", "title", "tabbing_identifier", "window_classname",
			"position", "inner_size", "min_inner_size", "max_inner_size", "inner_size_constraints", "effects", "resizable", "visible", "focused", "focusable", "closable", "fullscreen", "maximized", "maximizable", "minimizable",
			"decorations", "always_on_top", "always_on_bottom", "visible_on_all_workspaces", "skip_taskbar", "shadow", "transparent", "hidden_title", "content_protected", "drag_and_drop", "no_redirection_bitmap", "background_color":
			edit := s.nativeEdit(method, arg)
			if edit == "" {
				return "", 0, false
			}
			expr += edit
		default:
			return "", 0, false
		}
	}
}

func (s childSetup) webviewBuilder(stmt string, popup *popupContext) string {
	call := setupConstructor.FindStringSubmatch(stmt)
	if call == nil {
		return ""
	}
	switch s.scope.pluginPath(call[1]) {
	case "tauri::webview::WebviewBuilder", "tauri::WebviewBuilder":
	default:
		return ""
	}
	args, pos := setupArguments(stmt, len(call[0])-1)
	if pos == 0 {
		return ""
	}
	var expr string
	if call[2] == "from_config" {
		w, ok := s.setupWindow(s.app, "from_config", s.app+","+args)
		if !ok {
			return ""
		}
		if w.local != "" {
			expr = "gourirt.WebviewBuilderFromOptions(" + w.local + ")"
		} else {
			expr = fmt.Sprintf("gourirt.WebviewBuilderFromConfig(%s)", w.index)
		}
	} else {
		parts := menuArgs(args)
		if len(parts) != 2 {
			return ""
		}
		expr = s.setupWebviewBuilder(parts[0], parts[1], true)
		if expr == "" {
			return ""
		}
	}
	for strings.TrimSpace(stmt[pos:]) != "" {
		method, arg, end := setupNextMethod(stmt, pos)
		pos = end
		switch method {
		case "on_page_load", "on_document_title_changed":
			handler := s.pageHandler(arg, false, method == "on_document_title_changed")
			if handler == "" {
				return ""
			}
			expr += "." + rustIdentToGoPascal(method) + "(" + handler + ")"
		case "auto_resize", "disable_drag_drop_handler", "enable_clipboard_access", "disable_javascript", "background_color",
			"background_throttling", "scroll_bar_style", "on_new_window", "on_download", "on_permission_request", "on_navigation", "on_web_resource_request", "initialization_script", "initialization_script_for_all_frames",
			"user_agent", "additional_browser_args", "data_directory", "extensions_path", "proxy_url", "limit_navigations_to_app_bound_domains", "profile_identifier", "data_store_identifier", "focused", "transparent", "accept_first_mouse", "incognito",
			"zoom_hotkeys_enabled", "browser_accelerator_keys", "browser_extensions_enabled", "general_autofill_enabled", "devtools", "allow_link_preview", "use_https_scheme":
			edit := popup.option(s.pluginBuilder, method, arg)
			if edit == "" {
				edit = s.nativeEdit(method, arg)
			}
			if edit == "" {
				return ""
			}
			expr += edit
		default:
			return ""
		}
	}
	return expr
}

func (s childSetup) nativeEdit(method, arg string) string {
	if method == "background_color" {
		c := s.setupColor(arg)
		if c == nil {
			return ""
		}
		return fmt.Sprintf(".BackgroundColor(gourirt.WindowColor{R:%s,G:%s,B:%s,A:%s})", c[0], c[1], c[2], c[3])
	}
	return s.windowEdit(method, arg)
}

// Resolve the actual captured Window, including a clone of one. A
// WebviewWindow or another child is not a native Window argument.
func (s childSetup) reparent(tail string) (string, bool) {
	_, arg, end := setupNextMethod(tail, 0)
	name, borrowed := strings.CutPrefix(arg, "&")
	parent := s.handles[strings.TrimSpace(name)]
	if end == 0 || !borrowed || parent == nil || parent.nativeView {
		return "", false
	}
	rest, discard, ok := setupResult(tail, end)
	if !ok || rest != "" {
		return "", false
	}
	return "Reparent(" + parent.use() + ")", discard
}

func (s *pluginBuilder) nativeAction(view bool, method, tail string) (string, bool) {
	return s.nativeWindowAction(view, method, tail, "")
}

func (s *pluginBuilder) nativeWindowAction(view bool, method, tail, app string) (string, bool) {
	if view {
		switch method {
		case "set_auto_resize", "set_bounds":
			_, arg, end := setupNextMethod(tail, 0)
			if end == 0 {
				return "", false
			}
			rest, discard, ok := setupResult(tail, end)
			if !ok || rest != "" {
				return "", false
			}
			if method == "set_auto_resize" {
				if arg != "true" && arg != "false" {
					return "", false
				}
				return "SetAutoResize(" + arg + ")", discard
			}
			rect := s.setupWebviewBounds(arg)
			if rect == "" {
				return "", false
			}
			return "SetBounds(" + rect + ")", discard
		case "show", "hide", "set_focus", "close", "reload", "eval", "navigate", "print", "clear_all_browsing_data", "open_devtools", "close_devtools", "set_zoom", "set_size", "set_position", "set_background_color":
		default:
			return "", false
		}
	} else {
		switch method {
		case "reload", "eval", "navigate", "print", "clear_all_browsing_data", "open_devtools", "close_devtools", "set_zoom", "on_window_event":
			return "", false
		case "set_theme":
			_, arg, end := setupNextMethod(tail, 0)
			if end == 0 {
				return "", false
			}
			rest, discard, ok := setupResult(tail, end)
			theme := s.setupTheme(arg)
			if !ok || rest != "" || theme == "" {
				return "", false
			}
			if theme == "gourirt.ThemeSystem" {
				return "SetTheme(nil)", discard
			}
			return "SetTheme(gourirt.Some(" + theme + "))", discard
		}
	}
	return s.windowAction(tail, nil, app)
}

func (step *setupStep) writeNative(code *strings.Builder) {
	if step.discard {
		fmt.Fprintf(code, "_,_=%s\n", step.native)
		return
	}
	name := step.handle
	if name == "" {
		name = "_"
	}
	if step.nativeGet {
		if name == "_" {
			fmt.Fprintf(code, "if _,ok:=%s; !ok{return fmt.Errorf(\"missing native handle in setup\")}\n", step.native)
		} else {
			fmt.Fprintf(code, "%s,ok:=%s\nif !ok{return fmt.Errorf(\"missing native handle in setup\")}\n", name, step.native)
		}
	} else if name == "_" {
		fmt.Fprintf(code, "if _,err:=%s; err!=nil{return fmt.Errorf(\"create native window or webview in setup: %%w\",err)}\n", step.native)
	} else {
		fmt.Fprintf(code, "%s,err:=%s\nif err!=nil{return fmt.Errorf(\"create native window or webview in setup: %%w\",err)}\n", name, step.native)
	}
}

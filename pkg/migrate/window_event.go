package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	windowListener = regexp.MustCompile(`\.\s*on_window_event\s*\(`)
	eventClosure   = regexp.MustCompile(`^(?:move\s+)?\|\s*([a-zA-Z_]\w*)\s*(?:,\s*([a-zA-Z_]\w*)\s*)?\|\s*`)
	eventVariant   = regexp.MustCompile(`^([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*`)
	closeField     = regexp.MustCompile(`^api(?:\s*:\s*([a-zA-Z_]\w*))?(?:\s*,\s*\.\.)?\s*,?$`)
	eventIfLet     = regexp.MustCompile(`^if\s+let\s+`)
	eventSource    = regexp.MustCompile(`^=\s*([a-zA-Z_]\w*)\s*`)
	eventMatch     = regexp.MustCompile(`^match\s+([a-zA-Z_]\w*)\s*`)
	emptyMatchArm  = regexp.MustCompile(`^_\s*=>\s*(?:\{\s*\}|\(\s*\))\s*,?$`)
	labelGuard     = regexp.MustCompile(`^if\s+([a-zA-Z_]\w*)\s*\.\s*label\s*\(\s*\)\s*(==|!=)\s*`)
	preventClose   = regexp.MustCompile(`^\.\s*prevent_close\s*\(\s*\)$`)
)

// eventBlock consumes exactly one block, retaining the rest for match arms.
func eventBlock(src string) (inside, rest string, ok bool) {
	if !strings.HasPrefix(src, "{") {
		return "", "", false
	}
	end, _ := matchBalanced(src, 0, '{', '}')
	if end < 2 || src[end-1] != '}' {
		return "", "", false
	}
	return strings.TrimSpace(src[1 : end-1]), strings.TrimSpace(src[end:]), true
}

func (b *pluginBuilder) labelCondition(body string, resolve func(string) string) (condition, inner string, ok bool) {
	m := labelGuard.FindStringSubmatch(body)
	if m == nil {
		return "", body, true
	}
	window := resolve(m[1])
	if window == "" {
		return "", "", false
	}
	tail := body[len(m[0]):]
	pos := strings.IndexByte(maskRustLiterals(tail), '{')
	if pos < 0 {
		return "", "", false
	}
	label := b.label(strings.TrimSpace(tail[:pos]))
	inner, rest, ok := eventBlock(tail[pos:])
	if label == "" || !ok || rest != "" {
		return "", "", false
	}
	return " && " + window + ".Label()" + m[2] + label, inner, true
}

// An event handler can contain more than one match arm. The entire match
// must be understood, including its fallback. A skipped arm could change
// the outcome of a close request.
type eventPattern struct {
	variant, fields, body string
	form                  byte
	cfg, guard            string // target and match guard on a RunEvent arm
}

func parseEventVariant(expr string) (eventPattern, string, bool) {
	m := eventVariant.FindStringSubmatch(expr)
	if m == nil {
		return eventPattern{}, "", false
	}
	v := eventPattern{variant: m[1]}
	tail := expr[len(m[0]):]
	if len(tail) > 0 && (tail[0] == '{' || tail[0] == '(') {
		v.form = tail[0]
		right := byte(')')
		if v.form == '{' {
			right = '}'
		}
		end, _ := matchBalanced(tail, 0, v.form, right)
		if end < 2 || tail[end-1] != right {
			return eventPattern{}, "", false
		}
		v.fields = strings.TrimSpace(tail[1 : end-1])
		tail = strings.TrimSpace(tail[end:])
	}
	return v, tail, true
}

func eventArms(body, event string) []eventPattern {
	return parseEventArms(body, event, nil)
}

func parseEventArms(body, event string, features *rustFeatures) []eventPattern {
	if event == "_" || event == "" {
		return nil
	}
	if prefix := eventIfLet.FindStringIndex(body); prefix != nil {
		v, tail, ok := parseEventVariant(body[prefix[1]:])
		source := eventSource.FindStringSubmatch(tail)
		if !ok || source == nil || source[1] != event {
			return nil
		}
		inner, rest, ok := eventBlock(tail[len(source[0]):])
		if !ok || rest != "" {
			return nil
		}
		v.body = inner
		return []eventPattern{v}
	}
	match := eventMatch.FindStringSubmatch(body)
	if match == nil || match[1] != event {
		return nil
	}
	arms, rest, ok := eventBlock(body[len(match[0]):])
	if !ok || rest != "" {
		return nil
	}
	var result []eventPattern
	for !emptyMatchArm.MatchString(arms) {
		var cfg string
		if features != nil {
			var ok bool
			cfg, arms, ok = features.builderCondition(arms)
			if !ok {
				return nil
			}
		}
		v, tail, ok := parseEventVariant(arms)
		v.cfg = cfg
		if features != nil && ok {
			if at := runIf.FindStringIndex(tail); at != nil {
				arrow := strings.Index(maskRustLiterals(tail), "=>")
				if arrow <= at[1] {
					return nil
				}
				v.guard = strings.TrimSpace(tail[at[1]:arrow])
				tail = tail[arrow:]
			}
		}
		if !ok || !strings.HasPrefix(tail, "=>") {
			return nil
		}
		v.body, arms, ok = eventBlock(strings.TrimSpace(tail[2:]))
		if !ok {
			return nil
		}
		result = append(result, v)
		arms = strings.TrimSpace(strings.TrimPrefix(arms, ","))
	}
	return result
}

// Tray callbacks support a single struct variant.
func singleEventPattern(body, event string) (eventPattern, bool) {
	arms := eventArms(body, event)
	if len(arms) != 1 || arms[0].form != '{' {
		return eventPattern{}, false
	}
	return arms[0], true
}

// Keep the names bound by a particular Rust pattern local to its arm.
// An identifier in one arm must never resolve to a capture in another.
type desktopEventArm struct {
	kind, drag, api, guard string
	values                 map[string]string
	used                   bool
}

var eventBinding = regexp.MustCompile(`^[a-z_]\w*$`)

func (a *desktopEventArm) bind(name, value string) bool {
	if name == "_" {
		return true
	}
	if !eventBinding.MatchString(name) || a.values[name] != "" {
		return false
	}
	a.values[name] = value
	return true
}

func (a *desktopEventArm) fields(p eventPattern, allowed map[string]string) bool {
	if p.form != '{' {
		return false
	}
	args := menuArgs(strings.TrimSuffix(p.fields, ","))
	for i, field := range args {
		if field == ".." && i == len(args)-1 {
			return true
		}
		key, name, renamed := strings.Cut(field, ":")
		key = strings.TrimSpace(key)
		if !renamed {
			name = key
		}
		value := allowed[key]
		if value == "" || !a.bind(strings.TrimSpace(name), value) {
			return false
		}
		delete(allowed, key)
	}
	return len(allowed) == 0
}

func (b *pluginBuilder) desktopPattern(p eventPattern, webview bool) (*desktopEventArm, bool) {
	source := "WindowEvent"
	if webview {
		source = "WebviewEvent"
	}
	name, ok := strings.CutPrefix(b.scope.pluginPath(p.variant), "tauri::"+source+"::")
	if !ok || webview && name != "DragDrop" {
		return nil, false
	}
	a := &desktopEventArm{kind: "gourirt." + source + name, values: map[string]string{}}
	switch name {
	case "Destroyed", "Suspended", "Resumed":
		return a, p.form == 0
	case "CloseRequested":
		if p.form != '{' {
			return nil, false
		}
		if p.fields != ".." {
			m := closeField.FindStringSubmatch(p.fields)
			if m == nil {
				return nil, false
			}
			a.api = m[1]
			if a.api == "" {
				a.api = "api"
			}
		}
		return a, true
	case "ScaleFactorChanged":
		return a, a.fields(p, map[string]string{"scale_factor": "request.ScaleFactor", "new_inner_size": "request.NewInnerSize"})
	case "Focused", "Resized", "Moved", "ThemeChanged":
		if p.form != '(' {
			return nil, false
		}
		arg := strings.TrimSpace(strings.TrimSuffix(p.fields, ","))
		if name == "Focused" && menuBool(arg) {
			a.guard = " && request.Focused==" + arg
			a.used = true
			return a, true
		}
		field := map[string]string{"Focused": "Focused", "Resized": "Size", "Moved": "Position", "ThemeChanged": "Theme"}[name]
		return a, a.bind(arg, "request."+field)
	case "DragDrop":
		if p.form != '(' {
			return nil, false
		}
		if p.fields == "_" {
			return a, true
		}
		inner, tail, ok := parseEventVariant(p.fields)
		if !ok || tail != "" {
			return nil, false
		}
		drag, ok := strings.CutPrefix(b.scope.pluginPath(inner.variant), "tauri::DragDropEvent::")
		if !ok {
			return nil, false
		}
		a.drag = "gourirt.DragDropEvent" + drag
		switch drag {
		case "Enter", "Drop":
			return a, a.fields(inner, map[string]string{"paths": "drop.Paths", "position": "drop.Position"})
		case "Over":
			return a, a.fields(inner, map[string]string{"position": "drop.Position"})
		case "Leave":
			return a, inner.form == 0
		}
	}
	return nil, false
}

// A builder receives its own Window or Webview. A window-local listener
// receives only the event and must capture its handles from setup.
func (b *pluginBuilder) windowHandler(expr string, bindings map[string]*setupStep) string {
	return b.desktopEventHandler(expr, bindings, false)
}

func (b *pluginBuilder) desktopEventHandler(expr string, bindings map[string]*setupStep, webview bool) string {
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	closure := eventClosure.FindStringSubmatch(expr)
	if closure == nil || (bindings == nil) != (closure[2] != "") {
		return ""
	}
	window, event := closure[1], closure[2]
	args := "window gourirt.EventWindow, event gourirt.WindowEvent"
	if webview {
		args = "window gourirt.Webview, event gourirt.WebviewEvent"
	}
	if bindings != nil {
		window, event = "", window
		args = "event gourirt.WindowEvent"
		if webview {
			args = "event gourirt.WebviewEvent"
		}
	}
	if event == "_" || window == event {
		return ""
	}
	body := strings.TrimSpace(expr[len(closure[0]):])
	if strings.HasPrefix(body, "{") {
		inner, tail, ok := eventBlock(body)
		if !ok || tail != "" {
			return ""
		}
		body = strings.TrimSpace(strings.TrimSuffix(inner, ";"))
	}
	var arm *desktopEventArm
	resolve := func(name string) string {
		if name == "" || name == "_" || name == event || arm != nil && (name == arm.api || arm.values[name] != "") {
			return ""
		}
		if name == window {
			return "window"
		}
		if handle := bindings[name]; handle != nil {
			return handle.use()
		}
		return ""
	}
	outer, branch, ok := b.labelCondition(body, resolve)
	if !ok {
		return ""
	}
	arms := eventArms(branch, event)
	if len(arms) == 0 {
		return ""
	}
	var code strings.Builder
	fmt.Fprintf(&code, "func(%s){\n", args)
	for _, p := range arms {
		arm, ok = b.desktopPattern(p, webview)
		if !ok || arm.api != "" && arm.api == window {
			return ""
		}
		inner, statements, ok := b.labelCondition(p.body, resolve)
		if !ok {
			return ""
		}
		actions := b.eventStatements(arm, statements, resolve, func(name string) bool {
			if bindings == nil {
				return webview
			}
			return bindings[name] != nil && bindings[name].nativeView
		})
		if actions == "" {
			return ""
		}
		arm.writeMatch(&code, "event", outer, inner, actions, len(arms) > 1)
	}
	return code.String() + "}"
}

// Builder callbacks and application run callbacks share the same event
// variants and guard semantics, including nested drag-and-drop patterns.
func (arm *desktopEventArm) writeMatch(code *strings.Builder, source, outer, inner, actions string, stop bool) {
	request := "_"
	if arm.used || arm.drag != "" {
		request = "request"
	}
	fmt.Fprintf(code, "if %s,ok:=%s.(%s);ok%s%s{\n", request, source, arm.kind, outer, arm.guard)
	if arm.drag != "" {
		drop := "_"
		if arm.used {
			drop = "drop"
		}
		fmt.Fprintf(code, "if %s,ok:=request.Event.(%s);ok{\n", drop, arm.drag)
	}
	if inner != "" {
		actions = "if " + strings.TrimPrefix(inner, " && ") + "{\n" + actions + "}\n"
	}
	code.WriteString(actions)
	// Once a pattern matches, a failed label check in its body
	// must not fall through into another Rust match arm.
	if stop {
		code.WriteString("return\n")
	}
	if arm.drag != "" {
		code.WriteString("}\n")
	}
	code.WriteString("}\n")
}

func (b *pluginBuilder) eventStatements(arm *desktopEventArm, statements string, resolve func(string) string, isWebview func(string) bool) string {
	var actions strings.Builder
	for _, stmt := range splitTopLevel(statements, ';') {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if decl := setupLet.FindStringSubmatch(stmt); decl != nil {
			if decl[1] != "_" {
				return ""
			}
			stmt = strings.TrimSpace(stmt[len(decl[0]):])
		}
		name, end := readIdent(stmt, 0)
		if name == "" || name == "_" {
			return ""
		}
		tail := strings.TrimSpace(stmt[end:])
		if name == arm.api && preventClose.MatchString(tail) {
			arm.used = true
			actions.WriteString("if err:=request.PreventClose();err!=nil{panic(err)}\n")
			continue
		}
		target := resolve(name)
		if target == "" {
			return ""
		}
		method := setupMethod.FindStringSubmatch(tail)
		if method == nil {
			return ""
		}
		emit := method[1] == "emit" || method[1] == "emit_to"
		var call string
		var discard bool
		if emit {
			// EventWindow has a deliberately small public method set.
			// Resolve its original Tauri registry only at the point of use.
			h := desktopListener{pluginBuilder: b, app: name, event: "_", boundValue: arm.payload, boundLabel: target + ".Label()"}
			call, discard = h.receiverCall("events", tail)
			if call == "" {
				return ""
			}
			fmt.Fprintf(&actions, "{\nevents,err:=gourirt.EventsFor(%s)\nif err!=nil{panic(err)}\n", target)
		} else {
			if isWebview(name) {
				if at := pageParent.FindStringIndex(tail); at != nil {
					call, discard = b.eventWindowAction(tail[at[1]:])
					target += ".Window()"
				} else {
					call, discard = b.nativeAction(true, method[1], tail)
				}
			} else {
				call, discard = b.eventWindowAction(tail)
			}
			if call == "" {
				return ""
			}
			call = target + "." + call
		}
		if discard {
			writeDiscardedCall(&actions, call)
		} else {
			fmt.Fprintf(&actions, "if err:=%s;err!=nil{panic(err)}\n", call)
		}
		if emit {
			actions.WriteString("}\n")
		}
	}
	return actions.String()
}

func (a *desktopEventArm) payload(expr string) string {
	s := strings.Join(strings.Fields(expr), "")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "&"), "*")
	s = strings.TrimSuffix(s, ".clone()")
	if value := a.values[s]; value != "" {
		a.used = true
		return value
	}
	return ""
}

// A builder-level event has a Window, which may own several webviews.
// Do not infer a webview for methods such as reload or eval.
func (b *pluginBuilder) eventWindowAction(expr string) (string, bool) {
	method := setupMethod.FindStringSubmatch(expr)
	if method == nil {
		return "", false
	}
	switch method[1] {
	case "set_title", "show", "hide", "center", "set_focus", "maximize", "unmaximize", "minimize", "unminimize", "destroy",
		"set_resizable", "set_enabled", "set_decorations", "set_maximizable", "set_minimizable", "set_closable", "set_shadow",
		"set_always_on_top", "set_always_on_bottom", "set_visible_on_all_workspaces", "set_fullscreen", "set_skip_taskbar",
		"set_content_protected", "set_focusable", "set_ignore_cursor_events", "set_cursor_visible":
		return b.setupAction(expr, nil)
	}
	return "", false
}

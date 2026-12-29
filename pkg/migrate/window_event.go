package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

// Only carry over a complete close-request handler. In particular, skipping
// another match arm or an arbitrary condition could make a window impossible
// to close, or let it close without saving the user's work.
var (
	windowListener = regexp.MustCompile(`\.\s*on_window_event\s*\(`)
	eventClosure   = regexp.MustCompile(`^(?:move\s+)?\|\s*([a-zA-Z_]\w*)\s*(?:,\s*([a-zA-Z_]\w*)\s*)?\|\s*`)
	eventVariant   = regexp.MustCompile(`^([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*\{\s*([^{}]*)\}\s*`)
	closeField     = regexp.MustCompile(`^api(?:\s*:\s*([a-zA-Z_]\w*))?(?:\s*,\s*\.\.)?\s*,?$`)
	eventIfLet     = regexp.MustCompile(`^if\s+let\s+`)
	eventSource    = regexp.MustCompile(`^=\s*([a-zA-Z_]\w*)\s*`)
	eventMatch     = regexp.MustCompile(`^match\s+([a-zA-Z_]\w*)\s*`)
	emptyMatchArm  = regexp.MustCompile(`^,?\s*_\s*=>\s*\{\s*\}\s*,?$`)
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

// A single if-let or a match with an empty wildcard arm. Preserve the
// event source so a nested pattern cannot bind to an unrelated variable.
type eventPattern struct{ variant, fields, body string }

func singleEventPattern(body, event string) (eventPattern, bool) {
	match := eventMatch.FindStringSubmatch(body)
	if match != nil {
		if match[1] != event {
			return eventPattern{}, false
		}
		arms, tail, ok := eventBlock(body[len(match[0]):])
		if !ok || tail != "" {
			return eventPattern{}, false
		}
		body = arms
	} else if prefix := eventIfLet.FindStringIndex(body); prefix != nil {
		body = body[prefix[1]:]
	} else {
		return eventPattern{}, false
	}
	pat := eventVariant.FindStringSubmatch(body)
	if pat == nil {
		return eventPattern{}, false
	}
	v := eventPattern{variant: pat[1], fields: strings.TrimSpace(pat[2])}
	tail := body[len(pat[0]):]
	if match != nil {
		arm, found := strings.CutPrefix(tail, "=>")
		if !found {
			return eventPattern{}, false
		}
		inner, rest, ok := eventBlock(strings.TrimSpace(arm))
		v.body = inner
		return v, ok && emptyMatchArm.MatchString(rest)
	}
	source := eventSource.FindStringSubmatch(tail)
	if source == nil || source[1] != event {
		return eventPattern{}, false
	}
	inner, rest, ok := eventBlock(tail[len(source[0]):])
	v.body = inner
	return v, ok && rest == ""
}

// A close handler must use the sender supplied by this event.
func (b *pluginBuilder) closeBranch(body, event string) (api, inner string, ok bool) {
	pat, ok := singleEventPattern(body, event)
	if !ok || b.scope.pluginPath(pat.variant) != "tauri::WindowEvent::CloseRequested" {
		return "", "", false
	}
	field := pat.fields
	if field != ".." {
		f := closeField.FindStringSubmatch(field)
		if f == nil {
			return "", "", false
		}
		api = f[1]
		if api == "" {
			api = "api"
		}
	}
	return api, pat.body, true
}

// A builder receives its own Window. A window-local listener gets only
// the event and must capture any window it uses from the setup block.
func (b *pluginBuilder) windowHandler(expr string, bindings map[string]*setupStep) string {
	global := bindings == nil
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	closure := eventClosure.FindStringSubmatch(expr)
	if closure == nil || global != (closure[2] != "") {
		return ""
	}
	window, event := closure[1], closure[2]
	args := "window gourirt.EventWindow, event gourirt.WindowEvent"
	if !global {
		window, event = "", window
		args = "event gourirt.WindowEvent"
	}
	if event == "_" || window == event {
		return ""
	}
	body := strings.TrimSpace(expr[len(closure[0]):])
	if strings.HasPrefix(body, "{") {
		var tail string
		var ok bool
		body, tail, ok = eventBlock(body)
		if !ok || tail != "" {
			return ""
		}
		body = strings.TrimSpace(strings.TrimSuffix(body, ";"))
	}
	var api string
	resolve := func(name string) string {
		if name == "" || name == "_" || name == event || name == api {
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
	api, statements, ok := b.closeBranch(branch, event)
	if !ok || api != "" && api == window {
		return ""
	}
	inner, statements, ok := b.labelCondition(statements, resolve)
	if !ok {
		return ""
	}
	var actions strings.Builder
	request := "_"
	for _, stmt := range splitTopLevel(statements, ';') {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if decl := setupLet.FindStringSubmatch(stmt); decl != nil {
			if decl[1] != "_" {
				return ""
			}
			stmt = stmt[len(decl[0]):]
		}
		name, end := readIdent(stmt, 0)
		if name == "" || name == "_" {
			return ""
		}
		tail := strings.TrimSpace(stmt[end:])
		if name == api && preventClose.MatchString(tail) {
			request = "request"
			actions.WriteString("if err:=request.PreventClose();err!=nil{panic(err)}\n")
			continue
		}
		target := resolve(name)
		if target == "" {
			return ""
		}
		method, discard := b.eventWindowAction(tail)
		if method == "" {
			return ""
		}
		if discard {
			fmt.Fprintf(&actions, "_ = %s.%s\n", target, method)
		} else {
			fmt.Fprintf(&actions, "if err:=%s.%s;err!=nil{panic(err)}\n", target, method)
		}
	}
	if actions.Len() == 0 {
		return ""
	}
	return fmt.Sprintf("func(%s){\nif %s,ok:=event.(gourirt.WindowEventCloseRequested);ok%s%s{\n%s}\n}", args, request, outer, inner, actions.String())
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

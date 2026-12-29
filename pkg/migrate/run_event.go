package migrate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	runStatusBinding = regexp.MustCompile(`^let\s+(?:mut\s+)?([a-zA-Z_]\w*)\s*(?::\s*i32\s*)?=\s*`)
	runAfterBuild    = regexp.MustCompile(`\.\s*run(?:_return)?\s*\(`)
	runBuildContext  = regexp.MustCompile(`\.\s*build\s*\(\s*(?:::)?\s*(?:tauri\s*::\s*)?generate_context\s*!`)
	runField         = regexp.MustCompile(`^(api|code)(?:\s*:\s*([a-zA-Z_]\w*))?$`)
	runIf            = regexp.MustCompile(`^if\s+`)
)

type appRunMode uint8

const (
	runApp appRunMode = iota
	runReturn
	runReturnExit
)

// The exit call may enclose the whole run or consume a status binding.
// Only std::process::exit on the unchanged result is a direct exit.
func exitPrefix(scope *rustModule, preceding, text string) int {
	open := strings.IndexByte(text, '(')
	if open < 1 {
		return 0
	}
	name := strings.TrimSpace(text[:open])
	if strings.TrimPrefix(scope.importedPath(name), "::") != "std::process::exit" {
		return 0
	}
	if !strings.Contains(name, "::") && regexp.MustCompile(`\b(?:let\s+(?:mut\s+)?|fn\s+)`+regexp.QuoteMeta(name)+`\b`).MatchString(preceding) {
		return 0
	}
	return skipSpacesAndNewlines(text, open+1)
}

func runPrefix(scope *rustModule, preceding, text string) (binding string, exit bool, offset int) {
	if let := runStatusBinding.FindStringSubmatch(text); let != nil {
		return let[1], false, len(let[0])
	}
	pos := exitPrefix(scope, preceding, text)
	return "", pos != 0, pos
}

func runEnd(text string) bool {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), ";")) == "}"
}

func runTail(scope *rustModule, preceding, tail, binding string, exit bool) (string, appRunMode, bool) {
	if strings.HasPrefix(tail, ";") {
		if exit || binding == "" || binding == "_" {
			return "", 0, false
		}
		tail = strings.TrimSpace(tail[1:])
		app := binding
		var n int
		binding, exit, n = runPrefix(scope, preceding, tail)
		tail = tail[n:]
		name, stop := readIdent(tail, 0)
		if name != app {
			return "", 0, false
		}
		tail = tail[stop:]
	}
	method, args, end := setupNextMethod(tail, 0)
	rest := strings.TrimSpace(tail[end:])
	if method == "run" && binding == "" && !exit && runEnd(rest) {
		return args, runApp, true
	}
	if method != "run_return" {
		return "", 0, false
	}
	if exit {
		rest = strings.TrimSpace(strings.TrimPrefix(rest, ","))
		if !strings.HasPrefix(rest, ")") || !runEnd(rest[1:]) {
			return "", 0, false
		}
		return args, runReturnExit, true
	}
	if runEnd(rest) {
		return args, runReturn, true
	}
	if binding == "" || binding == "_" || !strings.HasPrefix(rest, ";") {
		return "", 0, false
	}
	last := strings.TrimSpace(rest[1:])
	start := exitPrefix(scope, preceding, last)
	if start == 0 {
		return "", 0, false
	}
	status, stop := setupArguments(last, strings.IndexByte(last, '('))
	if stop == 0 || status != binding || !runEnd(last[stop:]) {
		return "", 0, false
	}
	return args, runReturnExit, true
}

// Locate the builder and its own run call. A callback may be attached
// directly to a built app or to the binding in the next statement.
// Earlier statements do not become part of setup.
func (b *pluginBuilder) runCall(fn pluginFunction, masked string) (args string, mode appRunMode, builderStart int) {
	start := setupEntry.FindStringIndex(masked)
	calls := runBuildContext.FindAllStringIndex(masked, -1)
	if start == nil || fn.conditional || len(calls) != 1 {
		return "", 0, 0
	}
	pos := start[1]
	for pos < calls[0][0] {
		stop := setupTerminator(masked[pos:])
		if stop < 0 || pos+stop >= calls[0][0] {
			break
		}
		pos += stop + 1
	}
	pos = skipSpacesAndNewlines(masked, pos)
	local := b.scope.withImports(scanBlockImports(masked).at(pos))
	preceding := masked[:pos]
	binding, exit, offset := runPrefix(local, preceding, masked[pos:])
	pos += offset
	builder := rustConstructor.FindStringSubmatch(masked[pos:])
	if builder == nil || !strings.HasPrefix(masked[pos:], builder[0]) || local.pluginPath(builder[1]) != "tauri::Builder" {
		return "", 0, 0
	}
	builderStart = pos
	pos += len(builder[0])
	for pos < len(masked) {
		method, _, end := setupNextMethod(masked, pos)
		if end == 0 {
			return "", 0, 0
		}
		if end > calls[0][0] {
			if pos > calls[0][0] || method != "build" || strings.TrimSpace(masked[pos:calls[0][0]]) != "" {
				return "", 0, 0
			}
			pos = end
			break
		}
		pos = end
	}
	pos, ok := consumeBuilderResult(fn.body, pos)
	if !ok {
		return "", 0, 0
	}
	args, mode, ok = runTail(local, preceding, strings.TrimSpace(fn.body[pos:]), binding, exit)
	if !ok {
		return "", 0, 0
	}
	return args, mode, builderStart
}

type runPattern struct {
	app, api, code       string
	guard, visible, urls string
}

func parseExitPattern(app, fields string) (runPattern, bool) {
	p := runPattern{app: app}
	var hasCode, hasAPI bool
	args := menuArgs(strings.TrimSuffix(fields, ","))
	for i, field := range args {
		if field == ".." && i == len(args)-1 {
			continue
		}
		m := runField.FindStringSubmatch(field)
		if m == nil {
			return p, false
		}
		name := m[2]
		if name == "" {
			name = m[1]
		}
		switch m[1] {
		case "api":
			if hasAPI {
				return p, false
			}
			hasAPI = true
			p.api = name
		case "code":
			if hasCode {
				return p, false
			}
			hasCode = true
			if name == "None" {
				p.guard = "request.Code==nil"
			} else {
				p.code = name
			}
		}
	}
	if p.api != "" && (p.api == "_" || p.api == p.code) {
		return p, false
	}
	if app == p.api || app == p.code {
		p.app = "_"
	}
	return p, true
}

// Translate only complete handlers. Dropping a condition before
// prevent_exit can keep the app alive even when the user explicitly quits.
func (b *pluginBuilder) runHandler(args string) (string, bool) {
	closure := eventClosure.FindStringSubmatch(args)
	if closure == nil || closure[2] == "" {
		return "", false
	}
	return b.runCallbackBody(closure[1], closure[2], strings.TrimSpace(args[len(closure[0]):]))
}

func (b pluginBuilder) runCallbackBody(app, event, body string) (string, bool) {
	if inner, rest, ok := eventBlock(body); ok && rest == "" {
		for strings.HasPrefix(inner, "use") && len(inner) > 3 && isSpace(inner[3]) {
			end, _ := skipRustSemicolonItem(inner, 3)
			if end <= 3 || inner[end-1] != ';' {
				return "", false
			}
			b.scope = b.scope.withImports([]string{inner[3:end]})
			inner = strings.TrimSpace(inner[end:])
		}
		body = strings.TrimSpace(strings.TrimSuffix(inner, ";"))
		if body == "" {
			return "", true
		}
	}
	if event == "_" || event == app {
		return "", false
	}
	arms := parseEventArms(body, event, &b.scope.commandTarget.features)
	if len(arms) == 0 {
		return "", false
	}
	var code strings.Builder
	code.WriteString("func(app gourirt.AppHandle,event gourirt.RunEvent){\n")
	for _, pattern := range arms {
		kind, ok := strings.CutPrefix(b.scope.pluginPath(pattern.variant), "tauri::RunEvent::")
		if !ok {
			return "", false
		}
		if kind == "MenuEvent" || kind == "TrayIconEvent" {
			actions := b.runMenuEvent(kind, pattern, app)
			if actions == "" {
				return "", false
			}
			code.WriteString(actions)
			continue
		}
		if kind == "WindowEvent" || kind == "WebviewEvent" {
			actions := b.runDesktopEvent(kind, pattern, app)
			if actions == "" {
				return "", false
			}
			code.WriteString(actions)
			continue
		}
		fields, ok := parseRunPattern(app, kind, pattern)
		if !ok {
			return "", false
		}
		var guard string
		for _, test := range []string{pattern.cfg, fields.guard} {
			if test != "" {
				guard += " && " + test
			}
		}
		if pattern.guard != "" {
			test := b.runCondition(pattern.guard, fields)
			if test == "" {
				return "", false
			}
			guard += " && " + test
		}
		actions := b.runActions(pattern.body, fields)
		if actions == "" && pattern.body != "" {
			return "", false
		}
		request := "_"
		if strings.Contains(guard+maskRustLiterals(actions), "request.") {
			request = "request"
		}
		fmt.Fprintf(&code, "if %s,ok:=event.(gourirt.RunEvent%s);ok%s{\n%s", request, kind, guard, actions)
		// Rust selects only the first matching arm. An if inside the
		// selected body does not enable a later fallback for that variant.
		if len(arms) > 1 {
			code.WriteString("return\n")
		}
		code.WriteString("}\n")
	}
	return code.String() + "}", true
}

func parseRunPattern(app, kind string, arm eventPattern) (runPattern, bool) {
	p := runPattern{app: app}
	switch kind {
	case "Ready", "Resumed", "MainEventsCleared", "Exit":
		return p, arm.form == 0
	case "ExitRequested":
		if arm.form == '{' {
			return parseExitPattern(app, arm.fields)
		}
	case "Reopen", "Opened":
		if arm.form != '{' {
			return p, false
		}
		key := "has_visible_windows"
		if kind == "Opened" {
			key = "urls"
		}
		fields := menuArgs(strings.TrimSuffix(arm.fields, ","))
		if len(fields) > 0 && fields[len(fields)-1] == ".." {
			fields = fields[:len(fields)-1]
		}
		if len(fields) == 0 {
			return p, strings.TrimSpace(arm.fields) == ".."
		}
		if len(fields) != 1 {
			return p, false
		}
		field, name, renamed := strings.Cut(fields[0], ":")
		if strings.TrimSpace(field) != key {
			return p, false
		}
		name = strings.TrimSpace(name)
		if !renamed {
			name = key
		}
		if name == "_" {
			return p, true
		}
		if kind == "Reopen" && menuBool(name) {
			p.guard = "request.HasVisibleWindows"
			if name == "false" {
				p.guard = "!" + p.guard
			}
			return p, true
		}
		if !eventBinding.MatchString(name) || name == app {
			return p, false
		}
		if kind == "Opened" {
			p.urls = name
		} else {
			p.visible = name
		}
		return p, true
	}
	return p, false
}

func (b *pluginBuilder) runCondition(cond string, p runPattern) string {
	if raw, cfg := strings.CutPrefix(cond, "cfg!"); cfg && matchesOuterDelim(strings.TrimSpace(raw), '(', ')') {
		raw = strings.TrimSpace(raw)
		if guard, ok := b.scope.commandTarget.features.cfgExpr(raw[1:len(raw)-1], true); ok {
			return guard
		}
		return ""
	}
	s := strings.Join(strings.Fields(cond), "")
	if p.visible != "" {
		switch s {
		case p.visible:
			return "request.HasVisibleWindows"
		case "!" + p.visible:
			return "!request.HasVisibleWindows"
		}
	}
	if p.code != "" && p.code != "_" {
		switch s {
		case p.code + ".is_none()":
			return "request.Code==nil"
		case p.code + ".is_some()":
			return "request.Code!=nil"
		}
	}
	return ""
}

func (b *pluginBuilder) runActions(body string, p runPattern) string {
	var code strings.Builder
	for body = strings.TrimSpace(body); body != ""; {
		if loc := runIf.FindStringIndex(body); loc != nil && !setupIfLet.MatchString(body) {
			rest := body[loc[1]:]
			at := strings.IndexByte(maskRustLiterals(rest), '{')
			if at < 0 {
				return ""
			}
			cond := strings.TrimSpace(rest[:at])
			inner, tail, ok := eventBlock(rest[at:])
			if !ok {
				return ""
			}
			guard := b.runCondition(cond, p)
			if guard == "" {
				return ""
			}
			actions := b.runActions(inner, p)
			if actions == "" {
				return ""
			}
			fmt.Fprintf(&code, "if %s{\n%s}\n", guard, actions)
			body = strings.TrimSpace(strings.TrimPrefix(tail, ";"))
			continue
		}
		name, pos := readIdent(body, 0)
		if name == "" || name == "_" {
			return ""
		}
		method, arg, end := setupNextMethod(body, pos)
		switch {
		case name == p.api && method == "prevent_exit" && arg == "":
			code.WriteString("_=request.PreventExit()\n")
		case name == p.app && (method == "request_restart" || method == "restart") && arg == "":
			fmt.Fprintf(&code, "if err:=app.%s();err!=nil{panic(err)}\n", rustIdentToGoPascal(method))
		case name == p.app && method == "exit":
			n, err := strconv.ParseInt(strings.TrimSuffix(arg, "i32"), 10, 32)
			if err != nil {
				return ""
			}
			fmt.Fprintf(&code, "if err:=app.Exit(%d);err!=nil{panic(err)}\n", n)
		default:
			if p.app == "_" || p.app == "" {
				return ""
			}
			// Resolve windows when the event arrives, with the same
			// supported actions and payloads as a second launch.
			h := launchListener{pluginBuilder: b, app: p.app, args: "_", cwd: "_", urls: p.urls}
			actions := h.block(body, "")
			if actions == "" {
				return ""
			}
			code.WriteString(actions)
			return code.String()
		}
		body = strings.TrimSpace(body[end:])
		if body != "" && !strings.HasPrefix(body, ";") {
			return ""
		}
		body = strings.TrimSpace(strings.TrimPrefix(body, ";"))
	}
	return code.String()
}

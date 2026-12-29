package migrate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	runAfterBuild   = regexp.MustCompile(`\.\s*run(?:_return)?\s*\(`)
	runBuildContext = regexp.MustCompile(`\.\s*build\s*\(\s*(?:::)?\s*(?:tauri\s*::\s*)?generate_context\s*!`)
	runField        = regexp.MustCompile(`^(api|code)(?:\s*:\s*([a-zA-Z_]\w*))?$`)
	exitIf          = regexp.MustCompile(`^if\s+`)
)

// Locate the builder and its own run call. A callback may be attached
// directly to a built app or to the binding in the next statement.
// Earlier statements do not become part of setup.
func (b *pluginBuilder) runCall(fn pluginFunction, masked string) (args string, returning bool, builderStart int) {
	start := setupEntry.FindStringIndex(masked)
	calls := runBuildContext.FindAllStringIndex(masked, -1)
	if start == nil || fn.conditional || len(calls) != 1 {
		return "", false, 0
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
	binding := ""
	if let := setupLet.FindStringSubmatch(masked[pos:]); let != nil {
		binding = let[1]
		pos += len(let[0])
	}
	builder := rustConstructor.FindStringSubmatch(masked[pos:])
	if builder == nil || !strings.HasPrefix(masked[pos:], builder[0]) || b.scope.withImports(scanBlockImports(masked).at(pos)).pluginPath(builder[1]) != "tauri::Builder" {
		return "", false, 0
	}
	builderStart = pos
	pos += len(builder[0])
	for pos < len(masked) {
		method, _, end := setupNextMethod(masked, pos)
		if end == 0 {
			return "", false, 0
		}
		if end > calls[0][0] {
			if pos > calls[0][0] || method != "build" || strings.TrimSpace(masked[pos:calls[0][0]]) != "" {
				return "", false, 0
			}
			pos = end
			break
		}
		pos = end
	}
	pos, ok := consumeBuilderResult(fn.body, pos)
	if !ok {
		return "", false, 0
	}
	tail := strings.TrimSpace(fn.body[pos:])
	if binding != "" {
		if !strings.HasPrefix(tail, ";") || binding == "_" {
			return "", false, 0
		}
		tail = strings.TrimSpace(tail[1:])
		name, n := readIdent(tail, 0)
		if name != binding {
			return "", false, 0
		}
		tail = tail[n:]
	}
	method, args, end := setupNextMethod(tail, 0)
	if method != "run" && method != "run_return" {
		return "", false, 0
	}
	rest := strings.TrimSpace(tail[end:])
	if strings.TrimSpace(strings.TrimPrefix(rest, ";")) != "}" {
		return "", false, 0
	}
	return args, method == "run_return", builderStart
}

type exitPattern struct {
	app, api, code string
	guard          string
}

func parseExitPattern(app, fields string) (exitPattern, bool) {
	p := exitPattern{app: app}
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
	app, event := closure[1], closure[2]
	body := strings.TrimSpace(args[len(closure[0]):])
	if inner, rest, ok := eventBlock(body); ok && rest == "" {
		body = strings.TrimSpace(strings.TrimSuffix(inner, ";"))
		if body == "" {
			return "", true
		}
	}
	if event == "_" || event == app {
		return "", false
	}
	pattern, ok := singleEventPattern(body, event)
	if !ok || b.scope.pluginPath(pattern.variant) != "tauri::RunEvent::ExitRequested" {
		return "", false
	}
	fields, ok := parseExitPattern(app, pattern.fields)
	if !ok {
		return "", false
	}
	actions := b.exitActions(pattern.body, fields)
	if actions == "" {
		return "", false
	}
	guard := ""
	if fields.guard != "" {
		guard = " && " + fields.guard
	}
	request := "request"
	if guard == "" && !strings.Contains(actions, "request.") {
		request = "_"
	}
	return "func(handle gourirt.AppHandle,event gourirt.RunEvent){\nif " + request + ",ok:=event.(gourirt.RunEventExitRequested);ok" + guard + "{\n" + actions + "}\n}", true
}

func (b *pluginBuilder) exitActions(body string, p exitPattern) string {
	var code strings.Builder
	for body = strings.TrimSpace(body); body != ""; {
		if loc := exitIf.FindStringIndex(body); loc != nil {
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
			guard := ""
			if raw, cfg := strings.CutPrefix(cond, "cfg!"); cfg && matchesOuterDelim(strings.TrimSpace(raw), '(', ')') {
				raw = strings.TrimSpace(raw)
				guard, ok = b.scope.commandTarget.features.cfgExpr(raw[1:len(raw)-1], true)
				if !ok {
					return ""
				}
			} else if p.code != "" && p.code != "_" {
				switch strings.Join(strings.Fields(cond), "") {
				case p.code + ".is_none()":
					guard = "request.Code==nil"
				case p.code + ".is_some()":
					guard = "request.Code!=nil"
				}
			}
			if guard == "" {
				return ""
			}
			actions := b.exitActions(inner, p)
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
		case name == p.app && method == "exit":
			n, err := strconv.ParseInt(strings.TrimSuffix(arg, "i32"), 10, 32)
			if err != nil {
				return ""
			}
			fmt.Fprintf(&code, "if err:=handle.Exit(%d);err!=nil{panic(err)}\n", n)
		default:
			return ""
		}
		body = strings.TrimSpace(body[end:])
		if body != "" && !strings.HasPrefix(body, ";") {
			return ""
		}
		body = strings.TrimSpace(strings.TrimPrefix(body, ";"))
	}
	return code.String()
}

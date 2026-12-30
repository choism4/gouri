package migrate

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var instanceClosure = regexp.MustCompile(`^(?:move\s*)?\|\s*([a-zA-Z_]\w*)\s*,\s*([a-zA-Z_]\w*)\s*,\s*([a-zA-Z_]\w*)\s*,?\s*\|\s*`)

func (b *pluginBuilder) instanceInit(body, masked string, start, open int) pluginSetup {
	end, _ := matchBalanced(body, open, '(', ')')
	if end <= open+1 || body[end-1] != ')' || !b.startupRegistration(masked, start, end) {
		return pluginSetup{}
	}
	b.instanceCall = b.instanceHandler(body[open+1 : end-1])
	return b.source()
}

type launchListener struct {
	*pluginBuilder
	app, args, cwd string
	links          string // OpenUrlEvent, instead of single-instance arguments
	urls           string // URL list bound by RunEvent::Opened
	sourceLabel    string // window or webview label from the run event
	desktop        *desktopEventArm
	shortcut       *shortcutListener
}

// A second launch runs on the original process. In particular, the
// window lookup belongs here, not in setup before the first window exists.
func (b *pluginBuilder) instanceHandler(expr string) string {
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	m := instanceClosure.FindStringSubmatch(expr)
	if m == nil {
		return ""
	}
	h := launchListener{pluginBuilder: b, app: m[1], args: m[2], cwd: m[3]}
	body := strings.TrimSpace(expr[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
		if body == "" {
			return "tauriplugin.SingleInstance(nil)"
		}
	}
	if h.app == "_" || h.app == h.args || h.app == h.cwd || h.args == h.cwd && h.args != "_" {
		return ""
	}
	code := h.block(body, "")
	if code == "" {
		return ""
	}
	return `tauriplugin.SingleInstanceWithApp(func(manager tauriplugin.Manager, args []string, cwd string){
		app,err:=gourirt.AppHandleFor(manager)
		if err!=nil{panic(err)}
		` + code + "})"
}

func (h launchListener) windowName(name string) bool {
	if h.shortcut != nil && (name == h.shortcut.key || name == h.shortcut.event || h.hasShortcutBinding(name)) {
		return false
	}
	if h.desktop != nil && (name == h.desktop.api || h.desktop.values[name] != "") {
		return false
	}
	return name != "" && name != "_" && name != h.app && name != h.args && name != h.cwd && name != h.links && name != h.urls && name != h.sourceLabel
}

// Resolve either kind of window on delivery. An event label is a local
// Rust binding and takes precedence over a module constant.
func (h launchListener) windowLookup(expr string) (method, label string, end int) {
	method = "GetWebviewWindow"
	m := setupLookup.FindStringSubmatch(expr)
	if m == nil {
		m = nativeLookup.FindStringSubmatch(expr)
		if m == nil || m[2] != "get_window" {
			return "", "", 0
		}
		method = "GetWindow"
	}
	if m[1] != h.app || h.app == "_" {
		return "", "", 0
	}
	arg, end := setupArguments(expr, len(m[0])-1)
	if end == 0 {
		return "", "", 0
	}
	if runLabel(arg, h.sourceLabel) {
		return method, "delivery.Label", end
	}
	return method, h.label(arg), end
}

func (h launchListener) block(body, window string) string {
	var code strings.Builder
	for body != "" {
		if guard := setupIfLet.FindStringSubmatch(body); guard != nil {
			if guard[1] != "Some" || !h.windowName(guard[2]) || window != "" {
				return ""
			}
			expr := body[len(guard[0]):]
			lookup, label, end := h.windowLookup(expr)
			block, tail, ok := eventBlock(strings.TrimSpace(expr[end:]))
			if label == "" || !ok {
				return ""
			}
			actions := h.block(block, guard[2])
			if actions == "" {
				return ""
			}
			fmt.Fprintf(&code, "if window,ok:=app.%s(%s);ok{\n_ = window\n%s}\n", lookup, label, actions)
			body = strings.TrimSpace(strings.TrimPrefix(tail, ";"))
			continue
		}
		if h.shortcut != nil && (strings.HasPrefix(body, "if ") || strings.HasPrefix(body, "match ")) {
			var branch, rest string
			if strings.HasPrefix(body, "match ") {
				branch, rest = h.shortcutMatch(body, window)
			} else {
				branch, rest = h.shortcutBranch(body, window)
			}
			if branch == "" {
				return ""
			}
			code.WriteString(branch)
			body = rest
			continue
		}
		stmt := body
		body = ""
		if end := setupTerminator(maskRustLiterals(stmt)); end >= 0 {
			body = strings.TrimSpace(stmt[end+1:])
			stmt = strings.TrimSpace(stmt[:end])
		}
		if decl := setupLet.FindStringSubmatch(stmt); decl != nil {
			stmt = strings.TrimSpace(stmt[len(decl[0]):])
			if decl[1] != "_" {
				if window != "" || !h.windowName(decl[1]) {
					return ""
				}
				lookup, label, end := h.windowLookup(stmt)
				stop, ok := consumeBuilderResult(stmt, end)
				if label == "" || !ok || stop != len(stmt) || stmt[stop-1] == '?' {
					return ""
				}
				window = decl[1]
				fmt.Fprintf(&code, "window,ok:=app.%s(%s)\nif !ok{panic(%q)}\n_ = window\n", lookup, label, "missing launch window")
				continue
			}
		}
		receiver, end := readIdent(stmt, 0)
		tail := strings.TrimSpace(stmt[end:])
		if h.desktop != nil && receiver != "" && receiver != "_" && receiver == h.desktop.api && preventClose.MatchString(tail) {
			h.desktop.used = true
			code.WriteString("if err:=request.PreventClose();err!=nil{panic(err)}\n")
			continue
		}
		if receiver == "" || receiver == "_" || receiver != h.app && receiver != window {
			return ""
		}
		if h.links != "" && h.links != "_" && strings.Join(strings.Fields(tail), "") == ".unlisten("+h.links+".id())" {
			code.WriteString("app.Unlisten(link.ID)\n")
			continue
		}
		target := "app"
		var call string
		var discard bool
		// A chained lookup must happen at this call, even when a
		// previous statement also looked up a window of the same label.
		direct := false
		if lookup, label, pos := h.windowLookup(stmt); label != "" {
			stop, ok := consumeBuilderResult(stmt, pos)
			if !ok || stmt[stop-1] == '?' {
				return ""
			}
			fmt.Fprintf(&code, "{\nwindow,ok:=app.%s(%s)\nif !ok{panic(%q)}\n", lookup, label, "missing launch window")
			direct = true
			tail = strings.TrimSpace(stmt[stop:])
		}
		if receiver == window || direct {
			target = "window"
			if method, ignore := h.eventWindowAction(tail); method != "" {
				call, discard = "window."+method, ignore
			} else {
				call, discard = h.positionerCall(tail, nil)
			}
		}
		if call == "" {
			listener := desktopListener{pluginBuilder: h.pluginBuilder, app: receiver, event: "_", boundValue: h.payload, sourceLabel: h.sourceLabel}
			if target == "window" && !direct {
				listener.boundLabel = "window.Label()"
			}
			call, discard = listener.receiverCall(target, tail)
			if call == "" {
				return ""
			}
		}
		if discard {
			fmt.Fprintf(&code, "_ = %s\n", call)
		} else {
			fmt.Fprintf(&code, "if err:=%s;err!=nil{panic(err)}\n", call)
		}
		if direct {
			code.WriteString("}\n")
		}
	}
	return code.String()
}

// An argument vector, a working directory, and a tuple of those values
// have different wire shapes. Never concatenate the arguments as text.
func (h launchListener) payload(expr string) string {
	expr = strings.TrimSpace(strings.TrimPrefix(expr, "&"))
	if matchesOuterDelim(expr, '(', ')') {
		parts := menuArgs(strings.TrimSuffix(strings.TrimSpace(expr[1:len(expr)-1]), ","))
		if len(parts) < 2 || h.shortcut == nil && len(parts) != 2 {
			return ""
		}
		for i, part := range parts {
			parts[i] = h.value(part)
			if parts[i] == "" {
				return ""
			}
		}
		return "[]any{" + strings.Join(parts, ",") + "}"
	}
	if h.shortcut != nil {
		if value := h.shortcutTest(expr); value != "" {
			return value
		}
	}
	if strings.Contains(expr, "!") {
		return h.jsonPayload(expr)
	}
	if strings.Contains(expr, "{") {
		return h.record(expr)
	}
	return h.value(expr)
}

func (h launchListener) value(expr string) string {
	if h.shortcut != nil {
		return h.shortcutValue(strings.TrimSpace(expr))
	}
	if runLabel(expr, h.sourceLabel) {
		return "delivery.Label"
	}
	if h.desktop != nil {
		if v := h.desktop.payload(expr); v != "" {
			return v
		}
	}
	s := strings.TrimPrefix(strings.Join(strings.Fields(expr), ""), "&")
	s = strings.TrimSuffix(s, ".clone()")
	if h.urls != "" && h.urls != "_" && s == h.urls {
		return "request.URLs"
	}
	if h.links != "" {
		if h.links != "_" {
			switch s {
			case h.links + ".urls()":
				return "link.URLs"
			case h.links + ".id()":
				return "link.ID"
			}
		}
		return ""
	}
	if s == h.args && h.args != "_" {
		return "args"
	}
	if h.cwd != "_" && (s == h.cwd || s == h.cwd+".as_str()") {
		return "cwd"
	}
	return ""
}

// Resolve the declaration before accepting a struct literal. Its wire
// keys are the Serialize names, which can differ from the Rust fields
// and from the keys accepted by Deserialize.
func (h launchListener) record(expr string) string {
	i := strings.IndexByte(expr, '{')
	if i <= 0 || h.stateRecords == nil {
		return ""
	}
	rec := h.stateRecords.lookup(h.scope, pathSeparator.ReplaceAllString(strings.TrimSpace(expr[:i]), "::"))
	if rec == nil || rec.managed || rec.Shape != "" || rec.customOutput || !slices.ContainsFunc(rec.Derives, func(s string) bool { return lastRustName(s) == "Serialize" }) {
		return ""
	}
	fields, rest, ok := eventBlock(expr[i:])
	if !ok || rest != "" {
		return ""
	}
	values := map[string]string{}
	for _, pair := range menuArgs(strings.TrimSuffix(fields, ",")) {
		name, value, assigned := strings.Cut(pair, ":")
		name = strings.TrimSpace(name)
		if !assigned {
			value = name
		}
		v := h.value(value)
		if v == "" || values[name] != "" {
			return ""
		}
		values[name] = v
	}
	if len(values) != len(rec.Fields) {
		return ""
	}
	var fieldsGo, valuesGo []string
	keys := map[string]bool{}
	for i, f := range rec.Fields {
		v := values[f.RustName]
		if v == "" || len(f.Cfg) > 0 || f.customOutput || f.Flatten || f.SkipSerializingIf != "" || f.SkipSerializing || f.Skipped {
			return ""
		}
		typ := strings.Join(strings.Fields(f.RustType), "")
		if v == "args" && typ != "Vec<String>" || v == "cwd" && typ != "String" ||
			v == "link.URLs" && typ != "Vec<Url>" && typ != "Vec<url::Url>" && typ != "Vec<tauri::Url>" ||
			v == "link.ID" && typ != "u32" && typ != "EventId" && typ != "tauri::EventId" {
			return ""
		}
		if !eventKey.MatchString(f.JSONName) || keys[f.JSONName] {
			return ""
		}
		keys[f.JSONName] = true
		fieldsGo = append(fieldsGo, fmt.Sprintf("Value%d any `json:%q`", i, f.JSONName))
		valuesGo = append(valuesGo, v)
	}
	return "struct{" + strings.Join(fieldsGo, ";") + "}{" + strings.Join(valuesGo, ",") + "}"
}

var eventKey = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)

// json! with string keys and the unmodified launch values.
func (h launchListener) jsonPayload(expr string) string {
	name, raw, ok := strings.Cut(expr, "!")
	if !ok || h.scope.pluginPath(strings.TrimSpace(name)) != "serde_json::json" {
		return ""
	}
	raw = strings.TrimSpace(raw)
	if !matchesOuterDelim(raw, '(', ')') {
		return ""
	}
	fields, rest, ok := eventBlock(strings.TrimSpace(raw[1 : len(raw)-1]))
	if !ok || rest != "" {
		return ""
	}
	var items []string
	keys := map[string]bool{}
	for _, pair := range menuArgs(strings.TrimSuffix(fields, ",")) {
		k, expr, has := strings.Cut(pair, ":")
		key, ok := extractRustStringLiteral(strings.TrimSpace(k))
		value := h.value(expr)
		if !has || !ok || keys[key] || value == "" {
			return ""
		}
		keys[key] = true
		items = append(items, fmt.Sprintf("%q:%s", key, value))
	}
	return "map[string]any{" + strings.Join(items, ",") + "}"
}

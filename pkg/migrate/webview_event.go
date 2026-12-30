package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	callbackCompare = regexp.MustCompile(`(?s)^([a-zA-Z_]\w*)\s*(?:\.\s*(0|label\s*\(\s*\))\s*)?(==|!=|<=|>=|<|>)\s*(.+)$`)
	pageParent      = regexp.MustCompile(`^\.\s*window\s*\(\s*\)\s*`)
	pageCallback    = regexp.MustCompile(`\.\s*(?:on_page_load|on_web_content_process_terminate|on_document_title_changed|on_navigation|on_webview_event|on_new_window|on_permission_request|on_download)\s*\(`)
	pageIfLet       = regexp.MustCompile(`^if\s+let\s+([\w:]+)\s*=\s*(\w+)\s*\.\s*event\s*\(\s*\)\s*`)
	pageIfEvent     = regexp.MustCompile(`^if\s+(\w+)\s*\.\s*event\s*\(\s*\)\s*==\s*([\w:]+)\s*`)
	navigationPart  = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*(path|scheme|host_str|as_str)\s*\(\s*\)\s*`)
)

// Return the parameter names and body of a complete two-argument observer.
// Arbitrary captured state and additional statements need a manual port.
func observer(expr string) (receiver, argument, body string) {
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	m := eventClosure.FindStringSubmatch(expr)
	if m == nil || m[1] == "_" || m[2] == "" || m[1] == m[2] {
		return "", "", ""
	}
	body = strings.TrimSpace(expr[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	return m[1], m[2], strings.TrimSpace(strings.TrimSuffix(body, ";"))
}

// Keep callbacks complete. In particular the copy of a page-load hook
// must run in the same phase and on the same webview as the Rust code.
func (b *pluginBuilder) pageHandler(expr string, window, title bool) string {
	receiver, arg, body := observer(expr)
	if body == "" {
		return ""
	}
	typ := "gourirt.Webview"
	if window {
		typ = "*gourirt.ManagedWebviewWindow"
	}
	payload := "page gourirt.PageLoadEvent"
	if title {
		payload = "title string"
	}
	return b.viewObserver(receiver, arg, body, typ, ","+payload, window, title)
}

// Even an empty termination handler overrides the default WebKit reload.
func (b *pluginBuilder) terminationHandler(expr string) string {
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	if m := eventClosure.FindStringSubmatch(expr); m != nil && m[2] == "" {
		body := strings.TrimSpace(expr[len(m[0]):])
		if matchesOuterDelim(body, '{', '}') {
			body = strings.TrimSpace(body[1 : len(body)-1])
			if body == "" {
				return "func(gourirt.Webview){}"
			}
		}
		if body == "()" {
			return "func(gourirt.Webview){}"
		}
	}
	return b.readyHandler(expr, false)
}

// Plugin ready callbacks and termination handlers have no payload. A native Window has a
// different set of actions from a Webview or a combined WebviewWindow.
func (b *pluginBuilder) readyHandler(expr string, window bool) string {
	m := eventClosure.FindStringSubmatch(expr)
	if m == nil || m[1] == "_" || m[2] != "" {
		return ""
	}
	body := strings.TrimSpace(expr[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	typ := "gourirt.Webview"
	if window {
		typ = "gourirt.Window"
	}
	return b.viewObserver(m[1], "_", body, typ, "", window, false)
}

func (b *pluginBuilder) viewObserver(receiver, arg, body, typ, payload string, window, title bool) string {
	var guards []string
	for {
		if label, inner, ok := b.labelCondition(body, func(name string) string {
			if name == receiver {
				return "view"
			}
			return ""
		}); !ok {
			return ""
		} else if label != "" {
			guards = append(guards, strings.TrimPrefix(label, " && "))
			body = inner
			continue
		}
		if title || payload == "" {
			break
		}
		var variant, source string
		var end int
		if m := pageIfLet.FindStringSubmatch(body); m != nil {
			end, variant, source = len(m[0]), m[1], m[2]
		} else if m := pageIfEvent.FindStringSubmatch(body); m != nil {
			end, variant, source = len(m[0]), m[2], m[1]
		} else {
			break
		}
		if arg == "_" || source != arg {
			return ""
		}
		phase := b.scope.pluginPath(variant)
		switch phase {
		case "tauri::webview::PageLoadEvent::Started", "tauri::webview::PageLoadEvent::Finished":
			guards = append(guards, "page.Event==gourirt.PageLoad"+lastRustName(phase))
		default:
			return ""
		}
		inner, tail, ok := eventBlock(body[end:])
		if !ok || tail != "" {
			return ""
		}
		body = inner
	}
	var code strings.Builder
	for _, stmt := range splitTopLevel(body, ';') {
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
		target, n := readIdent(stmt, 0)
		if target != receiver {
			return ""
		}
		call := strings.TrimSpace(stmt[n:])
		parent := false
		if !window {
			if at := pageParent.FindStringIndex(call); at != nil {
				parent = true
				call = call[at[1]:]
			}
		}
		m := setupMethod.FindStringSubmatch(call)
		if m == nil {
			return ""
		}
		open := len(m[0]) - 1
		end, _ := matchBalanced(call, open, '(', ')')
		if end <= open+1 || call[end-1] != ')' {
			return ""
		}
		tail, discard, ok := setupResult(call, end)
		if !ok || tail != "" {
			return ""
		}
		params := menuArgs(call[open+1 : end-1])
		compact := func(x string) string { return strings.Join(strings.Fields(x), "") }
		var action string
		switch {
		case (window || parent) && title && m[1] == "set_title" && arg != "_" && len(params) == 1 && (compact(params[0]) == "&"+arg || compact(params[0]) == arg+".as_str()"):
			action = "view.SetTitle(title)"
			if parent {
				action = "view.Window().SetTitle(title)"
			}
		case parent:
			// Resolve the parent at callback time. A child can be reparented.
			if method, drop := b.nativeAction(false, m[1], call); method != "" {
				action, discard = "view.Window()."+method, drop
			}
		case desktopEmission(m[1]):
			// Keep page and title values available to targeted sends as well
			// as broadcasts. The payload comes from the observed document.
			listener := desktopListener{pluginBuilder: b, app: receiver, event: "_", window: window, boundLabel: "view.Label()"}
			listener.boundValue = func(expr string) string {
				if arg == "_" || arg == "" || arg == receiver {
					return ""
				}
				data := compact(expr)
				if title {
					switch data {
					case arg, "&" + arg, arg + ".clone()", arg + ".as_str()":
						return "title"
					}
				} else if payload != "" {
					switch data {
					case arg + ".url().as_str()", arg + ".url().to_string()", arg + ".url().as_str().to_owned()":
						return "page.URL"
					}
				}
				return ""
			}
			action, discard = listener.receiverCall("view", call)
		case payload == "":
			if method, drop := b.nativeAction(!window, m[1], call); method != "" {
				action, discard = "view."+method, drop
			}
		case m[1] == "eval" || m[1] == "open_devtools" || m[1] == "close_devtools" || window && m[1] != "on_window_event":
			if method, drop := b.setupAction(call, nil); method != "" {
				action, discard = "view."+method, drop
			}
		}
		if action == "" {
			return ""
		}
		if discard {
			writeDiscardedCall(&code, action)
		} else {
			fmt.Fprintf(&code, "if err:=%s;err!=nil{panic(err)}\n", action)
		}
	}
	if code.Len() == 0 {
		return ""
	}
	result := code.String()
	if len(guards) > 0 {
		result = "if " + strings.Join(guards, "&&") + "{\n" + result + "}\n"
	}
	return "func(view " + typ + payload + "){\n" + result + "}"
}

func (b *pluginBuilder) navigationHandler(expr string) string {
	return b.navigationCallback(expr, false)
}

func (b *pluginBuilder) navigationCallback(expr string, plugin bool) string {
	m := eventClosure.FindStringSubmatch(expr)
	if m == nil || plugin != (m[2] != "") {
		return ""
	}
	name, args := m[1], "u gourirt.NavigationURL"
	if plugin {
		if m[1] == m[2] && m[1] != "_" {
			return ""
		}
		name, args = m[2], "_ gourirt.Webview,"+args
	}
	body := strings.TrimSpace(expr[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	if condition := b.navigationCondition(name, body); condition != "" {
		return "func(" + args + ")bool{return " + condition + "}"
	}
	return ""
}

// Do not keep part of an allow/deny expression. A dropped term could
// grant navigation the source explicitly rejected.
func (b *pluginBuilder) navigationCondition(name, expr string) string {
	return predicateExpression(name, expr, b.navigationTerm)
}

// Preserve precedence, negation and complete terms in both navigation
// and window-state filters. A single unknown leaf invalidates the expression.
func predicateExpression(name, expr string, term func(string, string) string) string {
	expr = strings.TrimSpace(expr)
	if expr == "true" || expr == "false" {
		return expr
	}
	if expr == "" || name == "_" {
		return ""
	}
	if matchesOuterDelim(expr, '(', ')') {
		return predicateExpression(name, expr[1:len(expr)-1], term)
	}
	masked := maskRustLiterals(expr)
	for _, op := range []string{"||", "&&"} {
		depth := 0
		for i := 0; i+1 < len(masked); i++ {
			switch masked[i] {
			case '(':
				depth++
			case ')':
				depth--
			}
			if depth == 0 && masked[i:i+2] == op {
				left := predicateExpression(name, expr[:i], term)
				right := predicateExpression(name, expr[i+2:], term)
				if left == "" || right == "" {
					return ""
				}
				return "(" + left + op + right + ")"
			}
		}
	}
	if strings.HasPrefix(expr, "!") {
		if inner := predicateExpression(name, expr[1:], term); inner != "" {
			return "!(" + inner + ")"
		}
		return ""
	}
	return term(name, expr)
}

func (b *pluginBuilder) navigationTerm(name, expr string) string {
	m := navigationPart.FindStringSubmatch(expr)
	if m == nil || m[1] != name {
		return ""
	}
	field := "u." + rustIdentToGoPascal(m[2]) + "()"
	rest := strings.TrimSpace(expr[len(m[0]):])
	if strings.HasPrefix(rest, "==") || strings.HasPrefix(rest, "!=") {
		op, arg := rest[:2], strings.TrimSpace(rest[2:])
		if m[2] == "host_str" {
			if val, ok := b.someValue(arg); ok && b.label(val) != "" {
				test := "(u.HasHost()&&u.HostStr()==" + b.label(val) + ")"
				if op == "!=" {
					return "!" + test
				}
				return test
			}
			if arg == "None" {
				if op == "==" {
					return "!u.HasHost()"
				}
				return "u.HasHost()"
			}
		} else if v := b.label(arg); v != "" {
			return field + op + v
		}
		return ""
	}
	if m[2] == "host_str" || !strings.HasPrefix(rest, ".") {
		return ""
	}
	return b.stringPredicate(field, rest[1:])
}

func (b *pluginBuilder) stringPredicate(field, expr string) string {
	method, arg, ok := b.call(strings.TrimSpace(expr))
	if !ok || b.label(arg) == "" {
		return ""
	}
	goFunc := map[string]string{"starts_with": "HasPrefix", "ends_with": "HasSuffix", "contains": "Contains"}[method]
	if goFunc == "" {
		return ""
	}
	return "strings." + goFunc + "(" + field + "," + b.label(arg) + ")"
}

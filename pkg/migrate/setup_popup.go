package migrate

import "strings"

// A setup callback may capture a cloned AppHandle to create a managed
// window later. Restrict it to the immediately following registration.
// An unrecognized body must keep the entire setup manual.
type popupContext struct {
	owner         string
	url, features string // populated only while parsing the popup builder
	used          bool
}

func (p *setupParser) popupCapture(stmt, rest, masked string, lookup func(string) *setupStep) (*popupContext, string, int) {
	decl := setupLet.FindStringSubmatch(stmt)
	if decl == nil || decl[1] == "_" || decl[1] == p.app || lookup(decl[1]) != nil || strings.Join(strings.Fields(stmt[len(decl[0]):]), "") != p.app+".handle().clone()" {
		return nil, stmt, 0
	}
	end := setupTerminator(masked)
	if end < 0 || !strings.Contains(masked[:end], "on_new_window") {
		return nil, stmt, 0
	}
	next := strings.TrimSpace(rest[:end])
	expr := next
	if m := setupLet.FindStringSubmatch(next); m != nil {
		expr = next[len(m[0]):]
	}
	if !setupConstructor.MatchString(expr) {
		// An inline WebviewBuilder is passed as the first argument to
		// add_child on an existing, unpaired Window.
		name, stop := readIdent(expr, 0)
		frame := lookup(name)
		method := setupMethod.FindStringSubmatch(expr[stop:])
		if frame == nil || frame.native == "" || frame.nativeView || method == nil || method[1] != "add_child" {
			return nil, stmt, 0
		}
	}
	return &popupContext{owner: decl[1]}, next, end + 1
}

func (c *popupContext) option(b *pluginBuilder, method, arg string) string {
	if c == nil {
		return ""
	}
	if c.url == "" {
		if method != "on_new_window" {
			return ""
		}
		return c.handler(b, arg)
	}
	compact := strings.Join(strings.Fields(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(arg), ","))), "")
	switch method {
	case "with_related_view", "with_environment", "with_webview_configuration":
		field := map[string]string{"with_related_view": "webview", "with_environment": "environment", "with_webview_configuration": "target_configuration"}[method]
		if c.features != "_" && compact == c.features+".opener()."+field+".clone()" {
			return ".WithOpener(features.Opener())"
		}
	case "window_features":
		if c.features != "_" && compact == c.features {
			return ".WindowFeatures(features)"
		}
	case "title":
		if c.url != "_" && (compact == c.url+".as_str()" || compact == c.url+".to_string()") {
			return ".Title(u.AsStr())"
		}
	}
	return ""
}

func (c *popupContext) handler(b *pluginBuilder, expr string) string {
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	m := eventClosure.FindStringSubmatch(expr)
	if m == nil || m[2] == "" || m[1] == c.owner || m[2] == c.owner || m[1] != "_" && m[1] == m[2] {
		return ""
	}
	body := strings.TrimSpace(expr[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	nested := popupContext{owner: c.owner, url: m[1], features: m[2]}
	result := callbackDecision(m[1], body, b.navigationCondition, func(branch string) string {
		if decision := b.newWindowResult(branch); decision != "" {
			return decision
		}
		code := nested.create(b, branch)
		if code != "" {
			c.used = true
		}
		return code
	})
	if result == "" {
		return ""
	}
	return ".OnNewWindow(func(u gourirt.NavigationURL,features gourirt.NewWindowFeatures)gourirt.NewWindowResponse{" + result + "})"
}

// Parse a complete Create { window } expression. A local builder can be
// extended before build(), but no statements may be dropped along the way.
func (c *popupContext) create(b *pluginBuilder, branch string) string {
	p := setupParser{pluginBuilder: b, app: "&" + c.owner}
	var pending *localBuilder
	var window *setupWindow
	var target string
	for {
		end := setupTerminator(maskRustLiterals(branch))
		if end < 0 {
			break
		}
		stmt := strings.TrimSpace(branch[:end])
		branch = strings.TrimSpace(branch[end+1:])
		decl := setupLet.FindStringSubmatch(stmt)
		if decl == nil || decl[1] == "_" || target != "" || decl[1] == c.owner || decl[1] == c.url || decl[1] == c.features {
			return ""
		}
		expr := strings.TrimSpace(stmt[len(decl[0]):])
		w, n := p.creation(expr, nil, pending, nil, c)
		if w == nil || w.index != "" {
			return ""
		}
		if n < 0 {
			pending = &localBuilder{name: decl[1], window: w}
			continue
		}
		if tail, discard, ok := setupResult(expr, n); !ok || discard || tail != "" {
			return ""
		}
		window, target = w, decl[1]
		pending = nil
	}
	at := strings.IndexByte(branch, '{')
	if at < 0 || b.scope.pluginPath(strings.TrimSpace(branch[:at])) != "tauri::webview::NewWindowResponse::Create" || !matchesOuterDelim(branch[at:], '{', '}') {
		return ""
	}
	field := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(branch[at+1:len(branch)-1]), ","))
	value := "window"
	if field != "window" {
		key, v, ok := strings.Cut(field, ":")
		if !ok || strings.TrimSpace(key) != "window" {
			return ""
		}
		value = strings.TrimSpace(v)
	}
	if target != "" {
		if value != target {
			return ""
		}
	} else {
		w, n := p.creation(value, nil, pending, nil, c)
		if w == nil || w.index != "" || n < 0 {
			return ""
		}
		if tail, discard, ok := setupResult(value, n); !ok || discard || tail != "" {
			return ""
		}
		window = w
	}
	var code strings.Builder
	expr := window.expression(&code, window.constructor, 0)
	return code.String() + "popup,err:=" + expr + ".BuildManaged()\nif err!=nil{return gourirt.NewWindowDeny{}}\nreturn gourirt.NewWindowCreate{Window:popup}"
}

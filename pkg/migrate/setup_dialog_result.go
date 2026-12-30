package migrate

import "strings"

// A custom button can have the same label as a built-in variant. Branch
// on the result kind and expose the string only inside its pattern.
func (c dialogCallback) pattern(expr string) (string, string) {
	if c.isFile() {
		return c.filePattern(expr)
	}
	var tests []string
	var bound string
	parts := splitTopLevel(expr, '|')
	for _, part := range parts {
		v, tail, ok := parseEventVariant(strings.TrimSpace(part))
		if !ok || tail != "" {
			return "", ""
		}
		const prefix = "tauri_plugin_dialog::MessageDialogResult::"
		kind := ""
		switch c.scope.pluginPath(v.variant) {
		case prefix + "Ok":
			kind = "OK"
		case prefix + "Yes":
			kind = "Yes"
		case prefix + "No":
			kind = "No"
		case prefix + "Cancel":
			kind = "Cancel"
		case prefix + "Custom":
			name, end := readIdent(v.fields, 0)
			if v.form != '(' || name == "" || end != len(v.fields) {
				return "", ""
			}
			if name != "_" {
				if len(parts) != 1 {
					return "", ""
				}
				bound = name
			}
			kind = "Custom"
		default:
			return "", ""
		}
		if kind != "Custom" && v.form != 0 {
			return "", ""
		}
		tests = append(tests, "answer.Kind==tauriplugin.DialogResult"+kind)
	}
	return strings.Join(tests, "||"), bound
}

func (c dialogCallback) condition(expr string) (string, string) {
	if c.param == "_" {
		return "", ""
	}
	expr = strings.TrimSpace(expr)
	if c.kind == "bool" {
		switch strings.Join(strings.Fields(expr), "") {
		case c.param:
			return "answer", ""
		case "!" + c.param:
			return "!answer", ""
		}
		return "", ""
	}
	if c.isFile() && strings.HasPrefix(expr, c.param) {
		method, arg, end := setupNextMethod(expr, len(c.param))
		if arg == "" && end == len(expr) {
			switch method {
			case "is_some":
				return "answer!=nil", ""
			case "is_none":
				return "answer==nil", ""
			}
		}
	}
	if word, pos := readIdent(expr, 0); word == "let" {
		pattern, value, ok := strings.Cut(expr[pos:], "=")
		if ok && strings.TrimSpace(value) == c.param {
			return c.pattern(pattern)
		}
		return "", ""
	}
	if value, variant, ok := strings.Cut(expr, "=="); ok && strings.TrimSpace(value) == c.param {
		cond, bound := c.pattern(variant)
		if bound == "" && !strings.Contains(variant, "|") {
			return cond, ""
		}
	}
	if name, args, ok := c.call(expr); ok && name == "matches!" {
		parts := menuArgs(args)
		if len(parts) == 2 && parts[0] == c.param {
			cond, _ := c.pattern(parts[1])
			return cond, ""
		}
	}
	return "", ""
}

func (c dialogCallback) match(expr string) (string, bool) {
	m := eventMatch.FindStringSubmatch(expr)
	if m == nil || c.kind == "bool" || c.param == "_" || m[1] != c.param {
		return "", false
	}
	arms, tail, ok := eventBlock(expr[len(m[0]):])
	if !ok || tail != "" && tail != ";" || arms == "" {
		return "", false
	}
	var out strings.Builder
	out.WriteString("switch{\n")
	for arms != "" {
		pattern, body, ok := strings.Cut(arms, "=>")
		if !ok {
			return "", false
		}
		body = strings.TrimSpace(body)
		if strings.HasPrefix(body, "{") {
			body, arms, ok = eventBlock(body)
			if !ok {
				return "", false
			}
			arms = strings.TrimSpace(strings.TrimPrefix(arms, ","))
		} else {
			parts := splitTopLevel(body, ',')
			if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
				return "", false
			}
			body = parts[0]
			arms = strings.TrimSpace(strings.Join(parts[1:], ","))
		}
		branch := c
		if strings.TrimSpace(pattern) == "_" {
			if arms != "" {
				return "", false
			}
			out.WriteString("default:\n")
		} else {
			test, bound := c.pattern(pattern)
			if test == "" {
				return "", false
			}
			branch.bound = bound
			out.WriteString("case " + test + ":\n")
		}
		code, ok := branch.actions(body)
		if !ok {
			return "", false
		}
		out.WriteString(code)
	}
	return out.String() + "}\n", true
}

func (c dialogCallback) value(arg string) string {
	value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(arg), "&"))
	if c.bound != "" && c.isFile() && (value == c.bound || c.kind == "*string" && value == c.bound+".to_string()") {
		return "*answer"
	}
	if c.bound != "" && value == c.bound {
		return "answer.Label"
	}
	if value == c.param && c.param != "_" {
		return "answer"
	}
	return ""
}

func (c dialogCallback) action(expr string) (string, bool) {
	method, arg, end := setupNextMethod(expr, 0)
	if method != "set_title" && method != "emit" {
		return c.eventWindowAction(expr)
	}
	tail, discard, ok := setupResult(expr, end)
	if !ok || tail != "" {
		return "", false
	}
	if method == "set_title" {
		if c.kind == "*string" && c.value(arg) == "*answer" {
			return "SetTitle(*answer)", discard
		}
		if c.value(arg) == "answer.Label" {
			return "SetTitle(answer.Label)", discard
		}
		return c.eventWindowAction(expr)
	}
	pair := menuArgs(arg)
	if len(pair) != 2 {
		return "", false
	}
	event, payload := c.label(pair[0]), c.value(pair[1])
	if event == "" || payload == "" {
		return "", false
	}
	return "Emit(" + event + "," + payload + ")", discard
}

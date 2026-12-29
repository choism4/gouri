package migrate

import "strings"

func (b *pluginBuilder) windowOption(method, arg string) string {
	switch method {
	case "with_filename", "skip_initial_state":
		text := b.label(arg)
		if text != "" {
			if method == "with_filename" {
				return "tauriplugin.StateFilename(" + text + ")"
			}
			return "tauriplugin.SkipInitialState(" + text + ")"
		}
	case "map_label", "with_filter":
		return b.windowLabelHandler(method, arg)
	case "with_denylist":
		return b.listOption("WithoutWindows", arg)
	case "with_state_flags":
		if mask := b.flags(arg); mask != "" {
			return "tauriplugin.SaveOnly(" + mask + ")"
		}
	}
	return ""
}

func (b *pluginBuilder) flags(expr string) string {
	if direct := stateMask(b.scope, expr, ""); direct != "" {
		return direct
	}
	name, call := strings.CutSuffix(expr, "()")
	if !call {
		return ""
	}
	item := b.symbols.lookup(b.scope, strings.TrimSpace(name))
	if item == nil || item.flags == "" {
		return ""
	}
	parts := splitTopLevel(item.flags, ';')
	if len(parts) == 1 {
		return stateMask(item.scope, parts[0], "")
	}
	var binding string
	var mask strings.Builder
	mask.WriteString("func() tauriplugin.StateFlags {\n")
	for _, stmt := range parts[:len(parts)-1] {
		condition, text, ok := item.scope.commandTarget.features.builderCondition(stmt)
		if !ok {
			return ""
		}
		assign := rustLetFlags.FindStringSubmatch(text)
		if assign == nil {
			return ""
		}
		value := stateMask(item.scope, assign[2], binding)
		if value == "" {
			return ""
		}
		if binding == "" {
			if condition != "" {
				return ""
			}
			binding = assign[1]
			mask.WriteString("mask:=" + value + "\n")
			continue
		}
		if assign[1] != binding {
			return ""
		}
		if condition != "" {
			mask.WriteString("if " + condition + " {")
		}
		mask.WriteString("mask=" + value + "\n")
		if condition != "" {
			mask.WriteString("}\n")
		}
	}
	result := stateMask(item.scope, parts[len(parts)-1], binding)
	if result != "mask" {
		return ""
	}
	mask.WriteString("return mask\n}()")
	return mask.String()
}

var flagNames = map[string]string{
	"SIZE": "StateSize", "POSITION": "StatePosition", "MAXIMIZED": "StateMaximized",
	"VISIBLE": "StateVisible", "DECORATIONS": "StateDecorations", "FULLSCREEN": "StateFullscreen",
	"all()": "StateAll", "default()": "StateAll",
}

// Rust bitflags complements operate on known bits only. Keep the Rust
// precedence even though Go gives | and ^ the same precedence.
func stateMask(scope *rustModule, expr, binding string) string {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return ""
	}
	if expr == binding {
		return "mask"
	}
	for _, op := range []byte{'|', '^', '&', '-'} {
		parts := splitTopLevel(expr, op)
		if len(parts) < 2 {
			continue
		}
		result := stateMask(scope, parts[0], binding)
		if result == "" {
			return ""
		}
		for _, part := range parts[1:] {
			value := stateMask(scope, part, binding)
			if value == "" {
				return ""
			}
			switch op {
			case '-':
				result = "(" + result + " &^ " + value + ")"
			default:
				result = "(" + result + " " + string(op) + " " + value + ")"
			}
		}
		return result
	}
	if expr[0] == '(' && expr[len(expr)-1] == ')' {
		if end, _ := matchBalanced(expr, 0, '(', ')'); end == len(expr) {
			return stateMask(scope, expr[1:len(expr)-1], binding)
		}
	}
	if strings.HasPrefix(expr, "!") {
		if value := stateMask(scope, expr[1:], binding); value != "" {
			return "(tauriplugin.StateAll ^ " + value + ")"
		}
		return ""
	}
	path := scope.pluginPath(expr)
	key, ok := strings.CutPrefix(path, "tauri_plugin_window_state::StateFlags::")
	if !ok {
		return ""
	}
	if key == "empty()" {
		return "tauriplugin.StateFlags(0)"
	}
	if name := flagNames[key]; name != "" {
		return "tauriplugin." + name
	}
	return ""
}

// Both closures receive a label. The plugin applies the mapping before
// the filter and before consulting the denylist or saved-state cache.
func (b *pluginBuilder) windowLabelHandler(method, expr string) string {
	m := eventClosure.FindStringSubmatch(expr)
	if m == nil || m[2] != "" {
		return ""
	}
	name := m[1]
	body := strings.TrimSpace(expr[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	test := func(name, expr string) string { return predicateExpression(name, expr, b.labelTerm) }
	if method == "with_filter" {
		if cond := test(name, body); cond != "" {
			return "tauriplugin.FilterWindows(func(label string)bool{return " + cond + "})"
		}
		return ""
	}
	code := callbackDecision(name, body, test, func(value string) string {
		if name != "_" && value == name {
			return "return label"
		}
		if s := b.label(value); s != "" {
			return "return " + s
		}
		return ""
	})
	if code == "" {
		return ""
	}
	return "tauriplugin.MapLabel(func(label string)string{" + code + "})"
}

func (b *pluginBuilder) labelTerm(name, expr string) string {
	receiver, end := readIdent(expr, 0)
	if receiver != name {
		return ""
	}
	rest := strings.TrimSpace(expr[end:])
	if strings.HasPrefix(rest, "==") || strings.HasPrefix(rest, "!=") {
		if s := b.label(rest[2:]); s != "" {
			return "label" + rest[:2] + s
		}
	}
	if call, ok := strings.CutPrefix(rest, "."); ok {
		return b.stringPredicate("label", call)
	}
	return ""
}

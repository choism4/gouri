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

// Both closures receive a label. The plugin applies the mapping before
// the filter and before consulting the denylist or saved-state cache.
func (b *pluginBuilder) windowLabelHandler(method, expr string) string {
	m := stateLabelClosure.FindStringSubmatch(expr)
	if m == nil {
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
		return b.stateLabelResult(name, value)
	})
	if code == "" {
		return ""
	}
	return "tauriplugin.MapLabel(func(label string)string{" + code + "})"
}

func (b *pluginBuilder) labelTerm(name, expr string) string {
	if test := b.labelMembership(name, expr); test != "" {
		return test
	}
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

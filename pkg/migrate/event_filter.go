package migrate

import (
	"regexp"
	"strings"
)

var (
	eventFilterClosure = regexp.MustCompile(`^(?:move\s*)?\|\s*([a-zA-Z_]\w*)\s*(?::\s*&\s*([a-zA-Z_]\w*(?:::\w+)*)\s*)?,?\s*\|\s*`)
	filterEqual        = regexp.MustCompile(`^\*?\s*([a-zA-Z_]\w*)\s*(==|!=)\s*&?\s*`)
	filterLabelField   = regexp.MustCompile(`^label(?:\s*:\s*([a-zA-Z_]\w*))?(?:\s*,\s*\.\.)?\s*,?$`)
	filterLabelTest    = regexp.MustCompile(`^\*?\s*([a-zA-Z_]\w*)\s*(?:\.\s*as_str\s*\(\s*\)\s*)?(==|!=)\s*`)
	filterGuard        = regexp.MustCompile(`\s+if\s+`)
)

// A filter chooses subscriptions by the target they registered, not by
// emit_to's wildcard rules. Only translate a whole, side-effect-free
// predicate. Unknown captures or match arms keep the callback manual.
func (b *pluginBuilder) eventFilter(expr string) string {
	m := eventFilterClosure.FindStringSubmatch(expr)
	if m == nil || m[2] != "" && b.scope.pluginPath(m[2]) != "tauri::EventTarget" {
		return ""
	}
	body := filterBody(expr[len(m[0]):])
	arg := m[1]
	const start = "func(target gourirt.EventTarget)bool{"
	if menuBool(body) {
		return start + "return " + body + "}"
	}
	if arg == "_" {
		return ""
	}
	if eq := filterEqual.FindStringSubmatch(body); eq != nil && eq[1] == arg {
		target := b.eventTarget(body[len(eq[0]):])
		if target == "" {
			return ""
		}
		if strings.HasPrefix(target, `"`) {
			target = "gourirt.EventTarget{Kind:gourirt.TargetAnyLabel,Label:" + target + "}"
		}
		return start + "return target" + eq[2] + "(" + target + ")}"
	}
	if head := eventMatch.FindStringSubmatch(body); head != nil && head[1] == arg {
		inside, tail, ok := eventBlock(body[len(head[0]):])
		if !ok || tail != "" {
			return ""
		}
		var code strings.Builder
		code.WriteString(start)
		arms := menuArgs(inside)
		for i, arm := range arms {
			pattern, result, ok := strings.Cut(arm, "=>")
			if !ok {
				return ""
			}
			pattern, result = strings.TrimSpace(pattern), filterBody(result)
			if pattern == "_" {
				if i != len(arms)-1 || !menuBool(result) {
					return ""
				}
				return code.String() + "return " + result + "}"
			}
			cond, binding := b.targetPattern(pattern)
			if cond == "" {
				return ""
			}
			if !menuBool(result) {
				result = b.filterLabel(result, binding)
				if result == "" {
					return ""
				}
			}
			code.WriteString("if " + cond + "{return " + result + "}\n")
		}
		return ""
	}
	expr, negate := strings.CutPrefix(body, "!")
	name, args, ok := b.call(strings.TrimSpace(expr))
	if !ok || name != "matches!" {
		return ""
	}
	parts := menuArgs(args)
	if len(parts) != 2 || parts[0] != arg {
		return ""
	}
	cond, _ := b.targetPattern(parts[1])
	if cond == "" {
		return ""
	}
	if negate {
		cond = "!(" + cond + ")"
	}
	return start + "return " + cond + "}"
}

func filterBody(expr string) string {
	expr = strings.TrimSpace(expr)
	if inner, tail, ok := eventBlock(expr); ok && tail == "" {
		return inner
	}
	return expr
}

// The alternatives of an or-pattern must bind the same label. A guard
// applies to every alternative and can fall through to the next arm.
func (b *pluginBuilder) targetPattern(pattern string) (string, string) {
	guard := ""
	if i := filterGuard.FindStringIndex(maskRustLiterals(pattern)); i != nil {
		guard = pattern[i[1]:]
		pattern = pattern[:i[0]]
	}
	var alternatives []string
	var binding string
	for i, part := range splitTopLevel(pattern, '|') {
		part = strings.TrimSpace(part)
		v := eventVariant.FindString(part)
		if v == "" {
			return "", ""
		}
		kind, ok := strings.CutPrefix(b.scope.pluginPath(strings.Join(strings.Fields(v), "")), "tauri::EventTarget::")
		if !ok {
			return "", ""
		}
		rest := part[len(v):]
		label := ""
		switch kind {
		case "Any", "App":
			if rest != "" {
				return "", ""
			}
		case "Window", "Webview", "WebviewWindow", "AnyLabel":
			field, tail, ok := eventBlock(rest)
			if !ok || tail != "" {
				return "", ""
			}
			if field != ".." {
				m := filterLabelField.FindStringSubmatch(field)
				if m == nil {
					return "", ""
				}
				label = m[1]
				if label == "" {
					label = "label"
				}
				if label == "_" {
					label = ""
				}
			}
		default:
			return "", ""
		}
		if i > 0 && binding != label {
			return "", ""
		}
		binding = label
		alternatives = append(alternatives, "target.Kind==gourirt.Target"+kind)
	}
	cond := strings.Join(alternatives, "||")
	if guard != "" {
		test := b.filterLabel(guard, binding)
		if test == "" || cond == "" {
			return "", ""
		}
		cond = "(" + cond + ")&&" + test
	}
	return cond, binding
}

func (b *pluginBuilder) filterLabel(expr, binding string) string {
	m := filterLabelTest.FindStringSubmatch(expr)
	if m == nil || binding == "" || m[1] != binding {
		return ""
	}
	label := b.label(expr[len(m[0]):])
	if label == "" {
		return ""
	}
	return "target.Label" + m[2] + label
}

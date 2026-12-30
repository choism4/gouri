package migrate

import (
	"regexp"
	"strings"
)

const stateFlagType = "tauri_plugin_window_state::StateFlags"

var (
	flagNames = map[string]string{
		"SIZE": "StateSize", "POSITION": "StatePosition", "MAXIMIZED": "StateMaximized",
		"VISIBLE": "StateVisible", "DECORATIONS": "StateDecorations", "FULLSCREEN": "StateFullscreen",
		"all()": "StateAll", "default()": "StateAll",
	}
	stateFlagLet = regexp.MustCompile(`(?s)^let\s+(?:mut\s+)?([a-zA-Z_]\w*)\s*(?::\s*([\w:]+)\s*)?=\s*(.+)$`)
)

type stateFlagParser struct {
	symbols *rustSymbols[defaultItem]
	stack   map[*defaultItem]bool
}

func (b *pluginBuilder) flags(expr string) string {
	p := stateFlagParser{symbols: &b.symbols, stack: make(map[*defaultItem]bool)}
	expr = strings.TrimSpace(expr)
	if b.prefix != "" && isCleanRustIdent(expr) {
		if value, found := p.local(b.scope, b.prefix, expr); found {
			return value
		}
	}
	return p.parse(b.scope, expr, "")
}

// Rust's bitwise operators bind less tightly than subtraction and more
// tightly than comparisons. In Go | and ^ have the same precedence.
func (p *stateFlagParser) parse(scope *rustModule, expr, binding string) string {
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
		left := p.parse(scope, parts[0], binding)
		operator := string(op)
		if op == '-' {
			operator = "&^"
		}
		for _, part := range parts[1:] {
			right := p.parse(scope, part, binding)
			if left == "" || right == "" {
				return ""
			}
			left = "(" + left + " " + operator + " " + right + ")"
		}
		return left
	}
	if matchesOuterDelim(expr, '(', ')') {
		return p.parse(scope, expr[1:len(expr)-1], binding)
	}
	if expr[0] == '!' {
		return complementStateFlags(p.parse(scope, expr[1:], binding))
	}
	if parts := splitTopLevel(expr, '.'); len(parts) > 1 {
		first := strings.TrimSpace(parts[0])
		value := p.parse(scope, first, binding)
		for pos := len(first); pos < len(expr); {
			name, arg, end := setupNextMethod(expr, pos)
			if end <= pos || value == "" {
				return ""
			}
			switch name {
			case "complement":
				if arg != "" {
					return ""
				}
				value = complementStateFlags(value)
			case "union", "difference", "intersection", "symmetric_difference":
				op := map[string]string{"union": "|", "difference": "&^", "intersection": "&", "symmetric_difference": "^"}[name]
				operand := p.parse(scope, arg, binding)
				if operand == "" {
					return ""
				}
				value = "(" + value + " " + op + " " + operand + ")"
			default:
				return ""
			}
			pos = end
		}
		return value
	}
	if key, ok := strings.CutPrefix(scope.pluginPath(expr), stateFlagType+"::"); ok {
		if key == "empty()" {
			return "tauriplugin.StateFlags(0)"
		}
		if name := flagNames[key]; name != "" {
			return "tauriplugin." + name
		}
		if open := strings.IndexByte(key, '('); open > 0 {
			arg, end := setupArguments(key, open)
			bits, ok := setupUnsigned(arg, "u32", 32)
			if !ok || end != len(key) {
				return ""
			}
			value := "tauriplugin.StateFlags(" + bits + ")"
			switch strings.TrimSpace(key[:open]) {
			case "from_bits_truncate":
				return "(" + value + " & tauriplugin.StateAll)"
			case "from_bits_retain":
				return value
			}
		}
		return ""
	}
	path, call := strings.CutSuffix(expr, "()")
	path = strings.TrimSpace(path)
	if rustTypePath.FindString(path) != path || path == "" {
		return ""
	}
	item := p.symbols.lookup(scope, path)
	if item == nil || item.constant == call || p.stack[item] {
		return ""
	}
	p.stack[item] = true
	defer delete(p.stack, item)
	if call && item.flags != "" {
		return p.body(item.scope, item.flags)
	}
	if !call && item.scope.pluginPath(item.kind) == stateFlagType {
		return p.parse(item.scope, item.expr, "")
	}
	return ""
}

// bitflags discards unknown bits on complement, even when the operand
// intentionally retained bits outside the current version's flags.
func complementStateFlags(value string) string {
	if value == "" {
		return ""
	}
	return "(tauriplugin.StateAll &^ " + value + ")"
}

// Accept one local mask with optional per-target updates. Never keep
// only part of a sequence whose final value cannot be reconstructed.
func (p *stateFlagParser) body(scope *rustModule, body string) string {
	parts := splitTopLevel(body, ';')
	if len(parts) == 0 {
		return ""
	}
	if len(parts) == 1 {
		return p.parse(scope, parts[0], "")
	}
	var binding string
	var mask strings.Builder
	mask.WriteString("func() tauriplugin.StateFlags {\n")
	for _, stmt := range parts[:len(parts)-1] {
		condition, text, ok := scope.commandTarget.features.builderCondition(stmt)
		if !ok {
			return ""
		}
		var rhs, op string
		if assign := stateFlagLet.FindStringSubmatch(text); assign != nil {
			if assign[2] != "" && scope.pluginPath(assign[2]) != stateFlagType {
				return ""
			}
			if binding == "" {
				initial := p.parse(scope, assign[3], "")
				if initial == "" || condition != "" || assign[1] == "_" {
					return ""
				}
				binding = assign[1]
				mask.WriteString("mask:=" + initial + "\n")
				continue
			}
			if assign[1] != binding {
				return ""
			}
			rhs, op = assign[3], "="
		} else {
			id, pos := readIdent(text, 0)
			if binding == "" || id != binding {
				return ""
			}
			op, rhs = stateFlagUpdate(text, pos)
			if op == "" {
				return ""
			}
		}
		value := p.parse(scope, rhs, binding)
		if value == "" {
			return ""
		}
		if condition != "" {
			mask.WriteString("if " + condition + " {")
		}
		mask.WriteString("mask" + op + value + "\n")
		if condition != "" {
			mask.WriteString("}\n")
		}
	}
	if strings.TrimSpace(parts[len(parts)-1]) != binding || binding == "" {
		return ""
	}
	mask.WriteString("return mask\n}()")
	return mask.String()
}

// A local mask may be edited before the plugin builder is passed into
// Builder::plugin. Keep each use in order, including cfg-gated shadowing.
// The final, unfinished statement contains the start of the builder.
func (p *stateFlagParser) local(scope *rustModule, prefix, name string) (string, bool) {
	// The scanned function includes its signature and opening brace.
	// Restrict local assignments to the current enclosing block.
	masked := maskRustLiterals(prefix)
	depth := 0
	for i := len(masked) - 1; i >= 0; i-- {
		switch masked[i] {
		case '}':
			depth++
		case '{':
			depth--
		}
		if depth < 0 {
			masked = masked[i+1:]
			prefix = prefix[i+1:]
			break
		}
	}
	parts := splitTopLevel(masked, ';')
	if len(parts) < 2 {
		return "", false
	}
	uses := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`)
	var body []string
	offset := 0
	for _, scan := range parts[:len(parts)-1] {
		// Inspect identifiers outside literals but parse the original cfg
		// attribute, which may contain a quoted operating system or feature.
		stmt := prefix[offset : offset+len(scan)]
		offset += len(scan) + 1
		if !uses.MatchString(scan) {
			continue
		}
		if len(body) == 0 {
			_, text, ok := scope.commandTarget.features.builderCondition(stmt)
			if !ok {
				return "", true
			}
			binding := stateFlagLet.FindStringSubmatch(text)
			if binding == nil || binding[1] != name {
				continue
			}
		}
		body = append(body, stmt)
	}
	if len(body) == 0 {
		return "", false
	}
	if uses.MatchString(parts[len(parts)-1]) {
		return "", true
	}
	return p.body(scope, strings.Join(append(body, name), ";")), true
}

var flagAssignment = regexp.MustCompile(`(?s)^\s*(\|=|\^=|&=|-=|=)\s*(.+)$`)

func stateFlagUpdate(text string, pos int) (op, rhs string) {
	if m := flagAssignment.FindStringSubmatch(text[pos:]); m != nil {
		if m[1] == "-=" {
			return "&^=", m[2]
		}
		return m[1], m[2]
	}
	method, arg, end := setupNextMethod(text, pos)
	if end != len(text) {
		return "", ""
	}
	switch method {
	case "insert":
		return "|=", arg
	case "remove":
		return "&^=", arg
	case "toggle":
		return "^=", arg
	case "set":
		args := splitTopLevel(arg, ',')
		if len(args) == 2 {
			switch strings.TrimSpace(args[1]) {
			case "true":
				return "|=", args[0]
			case "false":
				return "&^=", args[0]
			}
		}
	}
	return "", ""
}

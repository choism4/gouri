package migrate

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// A plugin with no constructor in the scanned functions keeps its default
// registration. An unresolved constructor also needs a migration warning.
type pluginSetup struct {
	before, call string
	unresolved   bool
}

var (
	consumeBuilder  = regexp.MustCompile(`^\s*\.\s*build\s*\(\s*\)`)
	rustConstructor = regexp.MustCompile(`\b([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*::\s*(?:new|default)\s*\(\s*\)`)
	rustLetBefore   = regexp.MustCompile(`\blet\s+(?:mut\s+)?([a-zA-Z_]\w*)\s*=\s*$`)
	rustLetFlags    = regexp.MustCompile(`(?s)^let\s+([a-zA-Z_]\w*)\s*=\s*(.+)$`)
)

// Function bodies have already had their comments removed by the scanner.
// Preserve byte positions so that literal arguments can still be read.
func maskRustLiterals(body string) string {
	data := []byte(body)
	for i := 0; i < len(body); {
		end := i
		switch body[i] {
		case '"':
			end, _ = skipRustString(body, i)
		case 'r':
			if isRawStringStart(body, i) {
				end, _ = skipRustString(body, i)
			}
		case '\'':
			if stop, ok := skipCharLiteral(body, i); ok {
				end = stop
			}
		}
		if end <= i {
			i++
			continue
		}
		for ; i < end; i++ {
			data[i] = ' '
		}
	}
	return string(data)
}

func (m *rustModule) pluginPath(s string) string {
	path := pathSeparator.ReplaceAllString(s, "::")
	name, _, _ := strings.Cut(path, "::")
	if target, ok := m.imports[name]; ok {
		return strings.TrimPrefix(target, m.path+"::") + path[len(name):]
	}
	return path
}

type stateBuilder struct {
	scope   *rustModule
	symbols rustSymbols[defaultItem]
	opts    []stateOption
}
type stateOption struct{ condition, value string }

func windowStateSetup(modules []*rustModule) pluginSetup {
	var result pluginSetup
	for _, scope := range modules {
		for _, body := range scope.pluginFunctions {
			masked := maskRustLiterals(body)
			for _, match := range rustConstructor.FindAllStringSubmatchIndex(masked, -1) {
				if scope.pluginPath(body[match[2]:match[3]]) != "tauri_plugin_window_state::Builder" {
					continue
				}
				b := stateBuilder{scope: scope, symbols: defaultSymbols(modules)}
				if result.call != "" || !b.chain(body, masked, match[0], match[1]) {
					return pluginSetup{unresolved: true}
				}
				result = b.source()
			}
		}
	}
	return result
}

// Accept a directly chained builder or a named builder with adjacent
// shadowing statements. Don't guess how an arbitrary function transforms it.
func (b *stateBuilder) chain(body, masked string, start, pos int) bool {
	binding := rustLetBefore.FindStringSubmatch(masked[:start])
	var condition string
	seen := map[string]bool{}
	for {
		pos = skipSpacesAndNewlines(body, pos)
		if pos >= len(body) {
			return false
		}
		if body[pos] == ';' && binding != nil {
			tail := strings.TrimSpace(body[pos+1:])
			name := binding[1]
			cond, rest, ok := stateCondition(tail)
			if !ok {
				return false
			}
			if assignment := rustLetFlags.FindStringSubmatch(rest); assignment != nil && assignment[1] == name {
				rhs := strings.TrimSpace(assignment[2])
				if id, end := readIdent(rhs, 0); id == name {
					pos = len(body) - len(rhs) + end
					condition = cond
					continue
				}
			}
			// A builder may be consumed later in the app's plugin list.
			// Any intervening use, including passing it through a helper,
			// makes the final options ambiguous.
			suffix := masked[pos+1:]
			use := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).FindStringIndex(suffix)
			return use != nil && consumeBuilder.MatchString(suffix[use[1]:])
		}
		if body[pos] != '.' {
			return false
		}
		method, end := readIdent(body, skipSpacesAndNewlines(body, pos+1))
		open := skipSpacesAndNewlines(body, end)
		if open >= len(body) || body[open] != '(' {
			return false
		}
		stop, _ := matchBalanced(body, open, '(', ')')
		if stop <= open+1 || body[stop-1] != ')' {
			return false
		}
		arg := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body[open+1:stop-1]), ","))
		if method == "build" {
			return arg == "" && condition == ""
		}
		if method != "skip_initial_state" && seen[method] {
			return false
		}
		seen[method] = true
		value := b.option(method, arg)
		if value == "" {
			return false
		}
		b.opts = append(b.opts, stateOption{condition, value})
		pos = stop
	}
}

func stateCondition(text string) (condition, rest string, ok bool) {
	rest = strings.TrimSpace(text)
	if !strings.HasPrefix(rest, "#[") {
		return "", rest, true
	}
	end, _ := matchBalanced(rest, 1, '[', ']')
	if end < 3 || rest[end-1] != ']' {
		return "", "", false
	}
	name, arg, found := strings.Cut(strings.TrimSpace(rest[2:end-1]), "(")
	if !found || strings.TrimSpace(name) != "cfg" || !strings.HasSuffix(arg, ")") {
		return "", "", false
	}
	condition, ok = platformExpr(arg[:len(arg)-1])
	return condition, strings.TrimSpace(rest[end:]), ok
}

func (b *stateBuilder) source() pluginSetup {
	var direct []string
	var extra strings.Builder
	for _, o := range b.opts {
		if o.condition == "" {
			direct = append(direct, o.value)
		} else {
			fmt.Fprintf(&extra, "if %s {layoutOpts=append(layoutOpts,%s)}\n", o.condition, o.value)
		}
	}
	args := strings.Join(direct, ", ")
	if extra.Len() == 0 {
		return pluginSetup{call: "tauriplugin.WindowState(" + args + ")"}
	}
	return pluginSetup{before: "\nlayoutOpts:=[]tauriplugin.WindowStateOption{" + args + "}\n" + extra.String(), call: "tauriplugin.WindowState(layoutOpts...)"}
}

// Return quoted Go strings only. A Rust identifier must resolve to a
// literal string constant in the correct source module.
func (b *stateBuilder) label(expr string) string {
	if value, ok := extractRustStringLiteral(expr); ok {
		return strconv.Quote(value)
	}
	item := b.symbols.lookup(b.scope, expr)
	var value string
	if item == nil || !item.constant || json.Unmarshal([]byte(item.literal), &value) != nil {
		return ""
	}
	return strconv.Quote(value)
}

func (b *stateBuilder) option(method, arg string) string {
	switch method {
	case "with_filename", "skip_initial_state":
		text := b.label(arg)
		if text != "" {
			if method == "with_filename" {
				return "tauriplugin.StateFilename(" + text + ")"
			}
			return "tauriplugin.SkipInitialState(" + text + ")"
		}
	case "with_denylist":
		list := strings.TrimSpace(strings.TrimPrefix(arg, "&"))
		if !strings.HasPrefix(list, "[") || !strings.HasSuffix(list, "]") {
			return ""
		}
		var names []string
		for _, part := range splitTopLevel(list[1:len(list)-1], ',') {
			label := strings.TrimSpace(part)
			if label == "" {
				continue
			}
			value := b.label(label)
			if value == "" {
				return ""
			}
			names = append(names, value)
		}
		return "tauriplugin.WithoutWindows(" + strings.Join(names, ", ") + ")"
	case "with_state_flags":
		if mask := b.flags(arg); mask != "" {
			return "tauriplugin.SaveOnly(" + mask + ")"
		}
	}
	return ""
}

func (b *stateBuilder) flags(expr string) string {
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
		condition, text, ok := stateCondition(stmt)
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

package migrate

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	logFormatter   = regexp.MustCompile(`^(?:move\s+)?\|\s*([a-zA-Z_]\w*)\s*,\s*([a-zA-Z_]\w*)\s*,\s*([a-zA-Z_]\w*)\s*,?\s*\|\s*`)
	logFinish      = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*finish\s*\(`)
	logSourceField = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*(file|line|module_path|key_values)\s*\(\s*\)\s*\.\s*`)
	logRecordField = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*(level|target|args)\s*\(\s*\)$`)
	logNamedArg    = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*=\s*`)
)

// Only lower a complete, unconditional finish(format_args!(...)).
// The destination sees the message already formatted by its parent.
func (b *pluginBuilder) logFormat(expr string) string {
	names := logFormatter.FindStringSubmatch(expr)
	if names == nil || names[1] == "_" {
		return ""
	}
	body := strings.TrimSpace(expr[len(names[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body[1:len(body)-1]), ";"))
	}
	finish := logFinish.FindStringSubmatch(body)
	if finish == nil || finish[1] != names[1] {
		return ""
	}
	_, args, ok := b.call(body)
	if !ok {
		return ""
	}
	macro, params, ok := b.call(args)
	if !ok || macro != "format_args!" {
		return ""
	}
	parts := splitTopLevel(params, ',')
	if len(parts) == 0 {
		return ""
	}
	pattern, ok := decodeRustString(strings.TrimSpace(parts[0]))
	if !ok {
		return ""
	}
	named := map[string]string{}
	source := false
	var positional []string
	for _, arg := range parts[1:] {
		arg = strings.TrimSpace(arg)
		name := logNamedArg.FindStringSubmatch(arg)
		if name != nil {
			arg = arg[len(name[0]):]
		}
		var field string
		if arg == names[2] && arg != "_" {
			field = "r.Message"
		} else if m := logRecordField.FindStringSubmatch(arg); m != nil && m[1] == names[3] && m[1] != "_" {
			switch m[2] {
			case "level":
				field = "r.LevelName()"
			case "target":
				field = "r.Target"
			case "args":
				field = "r.Message"
			}
		} else if field = b.logSourceArg(names[3], arg); field != "" {
			source = true
		} else {
			return ""
		}
		if name != nil {
			if named[name[1]] != "" {
				return ""
			}
			named[name[1]] = field
		} else {
			if len(named) != 0 {
				return ""
			}
			positional = append(positional, field)
		}
	}
	if names[2] != "_" && named[names[2]] == "" {
		named[names[2]] = "r.Message"
	}
	result := logDisplay(pattern, positional, named)
	if result == "" {
		return ""
	}
	if source {
		return "FormatWithSource(func(r tauriplugin.LogRecord, source tauriplugin.LogSource)string{return " + result + "})"
	}
	return "Format(func(r tauriplugin.LogRecord)string{return " + result + "})"
}

// The file, line and module in a Record are Option values. A supplied
// empty string or zero is different from None.
func (b *pluginBuilder) logSourceArg(record, arg string) string {
	m := logSourceField.FindStringSubmatch(arg)
	if m == nil || m[1] != record || record == "_" {
		return ""
	}
	if m[2] == "key_values" {
		return b.logKeyArg("." + arg[len(m[0]):])
	}
	method, value, ok := b.call(arg[len(m[0]):])
	if !ok {
		return ""
	}
	switch method {
	case "unwrap_or_default":
		if value != "" {
			return ""
		}
		value = `""`
		if m[2] == "line" {
			value = "0"
		}
	case "unwrap_or":
		if m[2] == "line" {
			n, err := strconv.ParseUint(logNumber(value, "u32"), 10, 32)
			if err != nil {
				return ""
			}
			value = strconv.FormatUint(n, 10)
		} else {
			s, ok := decodeRustString(value)
			if !ok {
				return ""
			}
			value = strconv.Quote(s)
		}
	default:
		return ""
	}
	switch m[2] {
	case "line":
		return "fmt.Sprint(source.LineOr(" + value + "))"
	case "file":
		return "source.FileOr(" + value + ")"
	default:
		return "source.ModulePathOr(" + value + ")"
	}
}

// takeLogMethod separates one method call without splitting strings or
// nested closure arguments that happen to include dots or commas.
func takeLogMethod(s string) (method, arg, rest string) {
	m := setupMethod.FindStringSubmatch(s)
	if m == nil {
		return "", "", ""
	}
	open := len(m[0]) - 1
	end, _ := matchBalanced(s, open, '(', ')')
	if end <= open+1 || s[end-1] != ')' {
		return "", "", ""
	}
	return m[1], strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s[open+1:end-1]), ",")), strings.TrimSpace(s[end:])
}

func (b *pluginBuilder) logKeyArg(s string) string {
	method, arg, rest := takeLogMethod(s)
	if method == "count" && arg == "" && rest == "" {
		return "fmt.Sprint(source.KeyCount())"
	}
	if method != "get" {
		return ""
	}
	path, key, ok := b.call(arg)
	if !ok || (path != "log::kv::Key::from" && path != "log::kv::Key::from_str") {
		return ""
	}
	literal, ok := decodeRustString(key)
	if !ok {
		return ""
	}
	method, arg, rest = takeLogMethod(rest)
	closure := eventClosure.FindStringSubmatch(arg)
	if closure == nil || closure[2] != "" || closure[1] == "_" {
		return ""
	}
	variable, call, ok := strings.Cut(strings.TrimSpace(arg[len(closure[0]):]), ".")
	if !ok || strings.TrimSpace(variable) != closure[1] {
		return ""
	}
	op, params, ok := b.call(strings.TrimSpace(call))
	if !ok || params != "" {
		return ""
	}
	switch method {
	case "and_then":
		if op != "to_borrowed_str" {
			return ""
		}
	case "map":
		if op != "to_string" {
			return ""
		}
	default:
		return ""
	}
	last, fallback, rest := takeLogMethod(rest)
	if rest != "" {
		return ""
	}
	switch last {
	case "unwrap_or_default":
		if fallback != "" {
			return ""
		}
		fallback = `""`
	case "unwrap_or":
		fallback = b.label(fallback)
		if fallback == "" {
			return ""
		}
	default:
		return ""
	}
	return "source.KeyValueOr(" + strconv.Quote(literal) + "," + fallback + ")"
}

// Rust's implicit index advances on {} only. Explicit indexes and named
// captures can repeat. Reject unsupported format traits and width specs.
func logDisplay(pattern string, positional []string, named map[string]string) string {
	var chunks []string
	var literal strings.Builder
	flush := func() {
		if literal.Len() != 0 {
			chunks = append(chunks, strconv.Quote(literal.String()))
			literal.Reset()
		}
	}
	next := 0
	for len(pattern) > 0 {
		i := strings.IndexAny(pattern, "{}")
		if i < 0 {
			literal.WriteString(pattern)
			break
		}
		literal.WriteString(pattern[:i])
		pattern = pattern[i:]
		if len(pattern) > 1 && pattern[0] == pattern[1] {
			literal.WriteByte(pattern[0])
			pattern = pattern[2:]
			continue
		}
		if pattern[0] != '{' {
			return ""
		}
		key, rest, ok := strings.Cut(pattern[1:], "}")
		if !ok {
			return ""
		}
		pattern = rest
		field := named[key]
		if field == "" {
			index := next
			if key == "" {
				next++
			} else {
				n, err := strconv.Atoi(key)
				if err != nil || n < 0 {
					return ""
				}
				index = n
			}
			if index >= len(positional) {
				return ""
			}
			field = positional[index]
		}
		flush()
		chunks = append(chunks, field)
	}
	flush()
	if len(chunks) == 0 {
		return `""`
	}
	return strings.Join(chunks, "+")
}

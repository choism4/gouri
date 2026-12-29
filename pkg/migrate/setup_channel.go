package migrate

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	channelCall    = regexp.MustCompile(`\.\s*channel_interceptor\s*\(`)
	channelClosure = regexp.MustCompile(`^(?:move\s+)?\|\s*([a-zA-Z_]\w*)\s*,\s*([a-zA-Z_]\w*)\s*,\s*([a-zA-Z_]\w*)\s*,\s*([a-zA-Z_]\w*)\s*,?\s*\|\s*(?:->\s*bool\s*)?`)
	channelCompare = regexp.MustCompile(`(?s)^([a-zA-Z_]\w*)\s*(?:\.\s*(0|label\s*\(\s*\))\s*)?(==|!=|<=|>=|<|>)\s*(.+)$`)
)

// The last app-level interceptor replaces any previous one. Only transfer
// a complete predicate. Accidentally transferring part of a transport can
// swallow messages or send the same index twice.
func (b *pluginBuilder) channelInterceptor(source string) string {
	source = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(source), ","))
	m := channelClosure.FindStringSubmatch(source)
	if m == nil {
		return ""
	}
	body := strings.TrimSpace(source[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
		if id, n := readIdent(body, 0); id == "return" {
			body = strings.TrimSpace(strings.TrimSuffix(body[n:], ";"))
		}
	}
	guard := b.channelDecision(m, body)
	if guard == "" {
		return ""
	}
	return "func(view gourirt.Webview,callback uint32,index int,body gourirt.InvokeResponseBody)bool{return " + guard + "}"
}

func (b *pluginBuilder) channelDecision(params []string, expr string) string {
	if cond := b.setupLiteral(expr, "bool"); cond != "" {
		return cond
	}
	if raw, ok := strings.CutPrefix(expr, "matches!"); ok {
		raw = strings.TrimSpace(raw)
		if !matchesOuterDelim(raw, '(', ')') {
			return ""
		}
		parts := menuArgs(raw[1 : len(raw)-1])
		if len(parts) != 2 || params[4] == "_" || parts[0] != params[4] {
			return ""
		}
		name, payload, ok := b.call(parts[1])
		if !ok || payload != "_" {
			return ""
		}
		switch name {
		case "tauri::ipc::InvokeResponseBody::Raw":
			return "body.Kind==gourirt.InvokeResponseBodyRaw"
		case "tauri::ipc::InvokeResponseBody::Json":
			return "body.Kind==gourirt.InvokeResponseBodyJSON"
		}
		return ""
	}
	m := channelCompare.FindStringSubmatch(expr)
	if m == nil || m[1] == "_" {
		return ""
	}
	target, field, op, value := m[1], m[2], m[3], strings.TrimSpace(m[4])
	var arg string
	bits := 31
	switch {
	case target == params[1] && strings.HasPrefix(field, "label") && (op == "==" || op == "!="):
		if label := b.label(value); label != "" {
			return "view.Label()" + op + label
		}
		return ""
	case target == params[2] && field == "0":
		arg, bits = "callback", 32
		value = strings.TrimSuffix(value, "u32")
	case target == params[3] && field == "":
		arg = "index"
		value = strings.TrimSuffix(value, "usize")
	default:
		return ""
	}
	if !decimalDefault.MatchString(value) {
		return ""
	}
	n, err := strconv.ParseUint(strings.ReplaceAll(value, "_", ""), 10, bits)
	if err != nil {
		return ""
	}
	return arg + op + strconv.FormatUint(n, 10)
}

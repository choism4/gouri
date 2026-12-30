package migrate

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/http"
)

var (
	protocolName    = regexp.MustCompile(`^[a-z][a-z0-9+.\-]*$`)
	protocolClosure = regexp.MustCompile(`^(?:move\s*)?\|\s*([a-zA-Z_]\w*)\s*,\s*([a-zA-Z_]\w*)\s*(?:,\s*([a-zA-Z_]\w*)\s*)?\|\s*`)
)

type protocolCallback struct {
	resourceClosure
	owner, reply, borrow string
}

// Only translate a complete response built from known values. An unknown
// response still allows unrelated setup and managed state to be ported.
func (b *pluginBuilder) protocolOption(raw string, async bool) string {
	call := b.protocolCall(raw, async)
	if call == "" {
		return ""
	}
	return "\nopts=append(opts,gourirt.With" + call + ")\n"
}

// App and plugin handlers get the same context, request and responder.
// The caller chooses which builder owns the registration.
func (b *pluginBuilder) protocolCall(raw string, async bool) string {
	split := strings.IndexByte(maskRustLiterals(raw), ',')
	if split < 0 {
		return ""
	}
	scheme := b.label(raw[:split])
	value, err := strconv.Unquote(scheme)
	if err != nil || !protocolName.MatchString(value) {
		return ""
	}
	callback := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw[split+1:]), ","))
	c := protocolCallback{resourceClosure: resourceClosure{pluginBuilder: b}}
	var body string
	if m := protocolClosure.FindStringSubmatch(callback); m != nil {
		if async != (m[3] != "") || m[3] == "_" {
			return ""
		}
		c.owner, c.request, c.reply = m[1], m[2], m[3]
		if c.owner != "_" && c.owner == c.request || async && (c.owner == c.reply || c.request == c.reply) {
			return ""
		}
		body = strings.TrimSpace(callback[len(m[0]):])
		if matchesOuterDelim(body, '{', '}') {
			body = strings.TrimSpace(body[1 : len(body)-1])
		}
	} else if async {
		return ""
	}
	method := "URISchemeProtocol"
	params := "(owner gourirt.URISchemeContext,request gourirt.URIRequest)gourirt.URIResponse"
	var code string
	if async {
		method = "AsynchronousURISchemeProtocol"
		params = "(owner gourirt.URISchemeContext,request gourirt.URIRequest,reply gourirt.URISchemeResponder)"
		code = c.asyncResponse(body)
	} else if c.owner == "" {
		code = c.named(callback, "return response")
	} else {
		code = c.complete(body, "return response")
	}
	if code == "" {
		return ""
	}
	return method + "(" + scheme + ",func" + params + "{\n" + code + "\n})"
}

var protocolBorrow = regexp.MustCompile(`^let\s+Some\s*\(\s*([a-zA-Z_]\w*)\s*\)\s*=\s*`)

// Walk the early returns before accepting the final expression. A builder
// bound once before the tests can supply common headers for all outcomes.
func (c protocolCallback) response(body, finish string) string {
	var local, builder string
	if decl := setupLet.FindStringSubmatch(body); decl != nil {
		local = decl[1]
		end := setupTerminator(maskRustLiterals(body))
		if end < len(decl[0]) || local == "_" || local == c.owner || local == c.request {
			return ""
		}
		builder = strings.TrimSpace(body[len(decl[0]):end])
		body = strings.TrimSpace(body[end+1:])
	}
	var out strings.Builder
	masked := maskRustLiterals(body)
	for {
		first, stop := readIdent(body, 0)
		if first != "if" {
			break
		}
		open := strings.IndexByte(masked, '{')
		if open < 0 {
			return ""
		}
		branch := c
		condition := branch.condition(strings.TrimSpace(body[stop:open]))
		end, _ := matchBalanced(masked, open, '{', '}')
		if end <= open+1 || masked[end-1] != '}' || condition == "" || local != "" && branch.borrow == local {
			return ""
		}
		inner := strings.TrimSpace(body[open+1 : end-1])
		if id, _ := readIdent(inner, 0); id != "return" {
			return ""
		}
		code := branch.responseExpr(inner, local, builder)
		if code == "" {
			return ""
		}
		out.WriteString("if " + condition + "{\n" + code + finish + "\n}\n")
		start := skipSpacesAndNewlines(body, end)
		body = body[start:]
		masked = masked[start:]
	}
	code := c.responseExpr(body, local, builder)
	if code == "" {
		return ""
	}
	return out.String() + code + finish
}

func (c *protocolCallback) condition(test string) string {
	if c.request == "_" {
		return ""
	}
	if match := protocolBorrow.FindStringSubmatch(test); match != nil {
		name := match[1]
		if name == c.owner || name == c.request {
			return ""
		}
		expr := test[len(match[0]):]
		id, pos := readIdent(expr, 0)
		method, arg, pos := setupNextMethod(expr, pos)
		if id != c.request || method != "headers" || arg != "" {
			return ""
		}
		method, arg, end := setupNextMethod(expr, pos)
		if method != "get" || end != len(expr) {
			return ""
		}
		header := c.headerName(arg)
		if header == "" {
			return ""
		}
		c.borrow = name
		return "values:=request.Headers.Values(" + header + ");len(values)>0"
	}
	return predicateExpression(c.request, test, c.term)
}

func (c protocolCallback) responseExpr(expr, local, builder string) string {
	if id, stop := readIdent(expr, 0); id == "return" {
		expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr[stop:]), ";"))
	}
	if local != "" {
		id, pos := readIdent(expr, 0)
		if id != local {
			return ""
		}
		expr = builder + expr[pos:]
	}
	return c.buildResponse(expr)
}

func (c protocolCallback) complete(expr, finish string) string {
	if open := strings.IndexByte(expr, '('); open > 0 && c.request != "_" && c.owner != "_" {
		name := strings.TrimSpace(expr[:open])
		raw, pos := setupArguments(expr, open)
		args := menuArgs(raw)
		if pos == len(expr) && len(args) == 2 && args[0] == c.owner && args[1] == c.request {
			return c.named(name, finish)
		}
	}
	return c.response(expr, finish)
}

func (c protocolCallback) asyncResponse(body string) string {
	var local, expr string
	if decl := setupLet.FindStringSubmatch(body); decl != nil {
		local = decl[1]
		if local == "_" || local == c.owner || local == c.reply || local == c.request {
			return ""
		}
		end := setupTerminator(maskRustLiterals(body))
		if end < len(decl[0]) {
			return ""
		}
		expr = strings.TrimSpace(body[len(decl[0]):end])
		body = strings.TrimSpace(body[end+1:])
	}
	body = strings.TrimSpace(strings.TrimSuffix(body, ";"))
	send := "_=reply.Respond(response)"
	if name, arg, ok := c.call(body); ok && (name == "std::thread::spawn" || name == "thread::spawn") {
		closure, ok := strings.CutPrefix(arg, "move")
		if !ok {
			return ""
		}
		rest, ok := strings.CutPrefix(strings.TrimSpace(closure), "||")
		if !ok || local == "" {
			return ""
		}
		body = strings.TrimSpace(rest)
		if matchesOuterDelim(body, '{', '}') {
			body = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body[1:len(body)-1]), ";"))
		}
		send = "go reply.Respond(response)"
	}
	id, at := readIdent(body, 0)
	method, value, end := setupNextMethod(body, at)
	if id != c.reply || method != "respond" || end != len(body) {
		return ""
	}
	if local != "" {
		if value != local {
			return ""
		}
	} else {
		expr = value
	}
	return c.complete(expr, send+"\nreturn")
}

// Construct the response in the same order as http::Response::builder.
// Header calls append, including repeated names. No implicit CORS headers.
func (c protocolCallback) buildResponse(expr string) string {
	open := strings.IndexByte(expr, '(')
	if open < 1 {
		return ""
	}
	kind := strings.TrimPrefix(c.scope.pluginPath(strings.TrimSpace(expr[:open])), "tauri::")
	arg, pos := setupArguments(expr, open)
	if pos == 0 {
		return ""
	}
	var code strings.Builder
	code.WriteString("response:=gourirt.URIResponse{Headers:make(map[string][]string)}\n")
	if kind == "http::Response::new" {
		data := c.data(arg)
		if data == "" || pos != len(expr) {
			return ""
		}
		return code.String() + "response.Body=" + data + "\n"
	}
	if kind != "http::Response::builder" || arg != "" {
		return ""
	}
	for {
		method, raw, end := setupNextMethod(expr, pos)
		if end == 0 {
			return ""
		}
		switch method {
		case "header":
			args := menuArgs(raw)
			if len(args) != 2 {
				return ""
			}
			name := c.headerName(args[0])
			value := c.stringValue(args[1])
			if value == "" {
				value = c.headerValue(args[1])
			}
			if name == "" || value == "" {
				return ""
			}
			code.WriteString("response.Headers.Add(" + name + "," + value + ")\n")
		case "status":
			status := c.status(raw)
			if status == "" {
				value, err := strconv.ParseUint(strings.TrimSuffix(raw, "u16"), 10, 16)
				if err != nil || value < 100 || value > 999 {
					return ""
				}
				status = strconv.FormatUint(value, 10)
			}
			code.WriteString("response.Status=" + status + "\n")
		case "body":
			data := c.data(raw)
			stop, ok := consumeBuilderResult(expr, end)
			if !ok || data == "" || strings.TrimSpace(expr[stop:]) != "" {
				return ""
			}
			return code.String() + "response.Body=" + data + "\n"
		default:
			return ""
		}
		pos = end
	}
}

func (c protocolCallback) stringValue(raw string) string {
	if c.borrow != "" && c.borrow != "_" && raw == c.borrow {
		return "values[0]"
	}
	if s, ok := c.text(raw); ok {
		if _, err := http.ParseHeaderValue(s); err != nil {
			return ""
		}
		return strconv.Quote(s)
	}
	value := strings.Join(strings.Fields(strings.TrimPrefix(strings.TrimSpace(raw), "&")), "")
	if c.owner != "_" {
		switch value {
		case c.owner + ".webview_label()":
			return "owner.WebviewLabel()"
		case c.owner + ".app_handle().package_info().name":
			return "owner.AppHandle().PackageInfo().Name"
		}
	}
	if c.request != "_" {
		switch value {
		case c.request + ".method().as_str()", c.request + ".method().to_string()":
			return "request.Method"
		case c.request + ".uri().to_string()":
			return "request.URI"
		case c.request + ".uri().path()":
			return "request.Path()"
		}
	}
	return ""
}

func (c protocolCallback) data(raw string) string {
	flat := strings.Join(strings.Fields(raw), "")
	if c.request != "_" && (flat == c.request+".into_body()" || flat == c.request+".body().clone()" || flat == c.request+".body().to_vec()") {
		return "request.Body"
	}
	if flat == "Vec::new()" || flat == "std::vec::Vec::new()" {
		return "[]byte{}"
	}
	if strings.HasPrefix(raw, "vec![") && strings.HasSuffix(raw, "]") {
		var bytes []string
		for _, elem := range menuArgs(raw[5 : len(raw)-1]) {
			value, ok := setupByte(elem)
			if !ok {
				return ""
			}
			bytes = append(bytes, value)
		}
		return "[]byte{" + strings.Join(bytes, ",") + "}"
	}
	if value := c.body(raw + ".into()"); value != "" {
		return "[]byte(" + value + ")"
	}
	for _, suffix := range []string{".as_bytes().to_vec()", ".into_bytes()"} {
		if expr, ok := strings.CutSuffix(raw, suffix); ok {
			if s := c.stringValue(expr); s != "" {
				return "[]byte(" + s + ")"
			}
		}
	}
	return ""
}

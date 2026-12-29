package migrate

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/http"
)

// Keep the entire hook on its original builder. Dropping a condition or
// copying only some of the response changes could alter what a page reads.
func (b *pluginBuilder) resourceHandler(expr string) string {
	m := eventClosure.FindStringSubmatch(expr)
	if m == nil || m[2] == "" || m[2] == "_" || m[1] == m[2] {
		return ""
	}
	block := strings.TrimSpace(expr[len(m[0]):])
	if !matchesOuterDelim(block, '{', '}') {
		return ""
	}
	cb := resourceClosure{pluginBuilder: b, request: m[1], response: m[2]}
	body, ok := cb.statements(block[1 : len(block)-1])
	if !ok {
		return ""
	}
	return "func(request gourirt.URIRequest,response *gourirt.URIResponse){\n" + body + "}"
}

type resourceClosure struct {
	*pluginBuilder
	request, response, headers string
}

func (c resourceClosure) statements(body string) (string, bool) {
	masked := maskRustLiterals(body)
	var code strings.Builder
	for pos := 0; ; {
		pos = skipSpacesAndNewlines(body, pos)
		if pos == len(body) {
			return code.String(), true
		}
		if id, _ := readIdent(body, pos); id == "if" {
			branch, end := c.branch(body, masked, pos)
			if end == 0 {
				return "", false
			}
			code.WriteString(branch)
			pos = end
			continue
		}
		n := setupTerminator(masked[pos:])
		if n < 0 {
			return "", false
		}
		statement := strings.TrimSpace(body[pos : pos+n])
		pos += n + 1
		if statement == "" {
			continue
		}
		if alias := c.headerBorrow(statement); alias != "" {
			c.headers = alias
			continue
		}
		edit := c.edit(statement)
		if edit == "" {
			return "", false
		}
		code.WriteString(edit + "\n")
	}
}

// Parse a whole if/else chain before emitting it. Each block can borrow
// the response headers under its own local name.
func (c resourceClosure) branch(body, masked string, pos int) (string, int) {
	var code strings.Builder
	for {
		open := pos
		conditional := false
		if id, stop := readIdent(body, pos); id == "if" {
			conditional = true
			i := strings.IndexByte(masked[stop:], '{')
			if i < 0 {
				return "", 0
			}
			open = stop + i
			cond := predicateExpression(c.request, body[stop:open], c.term)
			if cond == "" {
				return "", 0
			}
			code.WriteString("if " + cond)
		}
		if open >= len(masked) || masked[open] != '{' {
			return "", 0
		}
		end, _ := matchBalanced(masked, open, '{', '}')
		if end <= open+1 || masked[end-1] != '}' {
			return "", 0
		}
		inner, ok := c.statements(body[open+1 : end-1])
		if !ok {
			return "", 0
		}
		code.WriteString("{\n" + inner + "}")
		rest := setupElse.FindStringIndex(body[end:])
		if !conditional || rest == nil {
			return code.String() + "\n", end
		}
		code.WriteString(" else ")
		pos = skipSpacesAndNewlines(body, end+rest[1])
		if pos >= len(body) {
			return "", 0
		}
	}
}

func (c resourceClosure) headerBorrow(stmt string) string {
	decl := setupLet.FindStringSubmatch(stmt)
	if decl == nil || decl[1] == "_" || decl[1] == c.request || decl[1] == c.response {
		return ""
	}
	rest := strings.TrimSpace(stmt[len(decl[0]):])
	owner, stop := readIdent(rest, 0)
	method, arg, end := setupNextMethod(rest, stop)
	if owner == c.response && method == "headers_mut" && arg == "" && end == len(rest) {
		return decl[1]
	}
	return ""
}

func (c resourceClosure) term(name, expr string) string {
	id, pos := readIdent(expr, 0)
	if id != name {
		return ""
	}
	method, arg, end := setupNextMethod(expr, pos)
	if arg != "" {
		return ""
	}
	var field string
	switch method {
	case "uri":
		method, arg, end = setupNextMethod(expr, end)
		if method != "path" || arg != "" {
			return ""
		}
		field = "request.Path()"
	case "method":
		field = "request.Method"
		if method, arg, next := setupNextMethod(expr, end); method == "as_str" && arg == "" {
			end = next
		}
	default:
		return ""
	}
	rest := strings.TrimSpace(expr[end:])
	if strings.HasPrefix(rest, "==") || strings.HasPrefix(rest, "!=") {
		if literal := c.label(rest[2:]); literal != "" {
			return field + rest[:2] + literal
		}
		if field == "request.Method" {
			path := strings.TrimPrefix(c.scope.pluginPath(strings.TrimSpace(rest[2:])), "tauri::")
			if method, ok := strings.CutPrefix(path, "http::Method::"); ok {
				switch method {
				case "GET", "HEAD", "POST", "PUT", "DELETE", "CONNECT", "OPTIONS", "TRACE", "PATCH":
					return field + rest[:2] + strconv.Quote(method)
				}
			}
		}
	} else if strings.HasPrefix(rest, ".") {
		return c.stringPredicate(field, rest[1:])
	}
	return ""
}

func (c resourceClosure) edit(s string) string {
	if decl := setupLet.FindStringSubmatch(s); decl != nil && decl[1] == "_" {
		s = strings.TrimSpace(s[len(decl[0]):])
	}
	assign := strings.HasPrefix(s, "*")
	if assign {
		s = strings.TrimSpace(s[1:])
	}
	name, at := readIdent(s, 0)
	if name == "" || name != c.response && (assign || name != c.headers) {
		return ""
	}
	method, arg, end := setupNextMethod(s, at)
	if end == 0 || name == c.response && arg != "" {
		return ""
	}
	if assign {
		value, ok := strings.CutPrefix(strings.TrimSpace(s[end:]), "=")
		if !ok {
			return ""
		}
		value = strings.TrimSpace(value)
		switch method {
		case "status_mut":
			if status := c.status(value); status != "" {
				return "response.Status=" + status
			}
		case "body_mut":
			if val := c.body(value); val != "" {
				return "response.Body=[]byte(" + val + ")"
			}
		}
		return ""
	}
	if name == c.response {
		if method != "headers_mut" {
			return ""
		}
		method, arg, end = setupNextMethod(s, end)
	}
	if end == 0 || strings.TrimSpace(s[end:]) != "" {
		return ""
	}
	args := menuArgs(arg)
	if len(args) == 0 {
		return ""
	}
	key := c.headerName(args[0])
	if key == "" {
		return ""
	}
	if method == "remove" && len(args) == 1 {
		return "response.Headers.Del(" + key + ")"
	}
	if len(args) != 2 || method != "insert" && method != "append" {
		return ""
	}
	val := c.headerValue(args[1])
	if val == "" {
		return ""
	}
	op := "Set"
	if method == "append" {
		op = "Add"
	}
	return "response.Headers." + op + "(" + key + "," + val + ")"
}

// Accept literals and imported constants only. Resolve names with the
// source module's imports before matching methods on the http crate.
func (c resourceClosure) text(raw string) (string, bool) {
	quoted := c.label(raw)
	if quoted == "" {
		return "", false
	}
	val, err := strconv.Unquote(quoted)
	return val, err == nil
}

func (c resourceClosure) headerName(raw string) string {
	if fn, arg, ok := c.call(raw); ok {
		switch strings.TrimPrefix(fn, "tauri::") {
		case "http::HeaderName::from_static", "http::header::HeaderName::from_static":
			raw = arg
		default:
			return ""
		}
	}
	name, ok := c.text(raw)
	if !ok {
		p := strings.TrimPrefix(c.scope.pluginPath(raw), "tauri::")
		switch p {
		case "http::header::CONTENT_TYPE", "http::header::CONTENT_LANGUAGE", "http::header::CONTENT_LENGTH",
			"http::header::CONTENT_DISPOSITION", "http::header::CONTENT_ENCODING", "http::header::CACHE_CONTROL",
			"http::header::ETAG", "http::header::EXPIRES", "http::header::LAST_MODIFIED", "http::header::VARY",
			"http::header::LOCATION", "http::header::ACCEPT_RANGES", "http::header::CONTENT_RANGE",
			"http::header::RANGE", "http::header::IF_RANGE", "http::header::IF_NONE_MATCH", "http::header::ORIGIN",
			"http::header::ACCESS_CONTROL_ALLOW_HEADERS", "http::header::ACCESS_CONTROL_ALLOW_METHODS",
			"http::header::ACCESS_CONTROL_ALLOW_ORIGIN", "http::header::ACCESS_CONTROL_ALLOW_CREDENTIALS",
			"http::header::ACCESS_CONTROL_MAX_AGE", "http::header::ACCESS_CONTROL_EXPOSE_HEADERS":
			name = strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(p, "http::header::")), "_", "-")
		default:
			return ""
		}
	}
	parsed, err := http.ParseHeaderName(name)
	if err != nil {
		return ""
	}
	return strconv.Quote(parsed.String())
}

var (
	parsedHeaderValue = regexp.MustCompile(`\.\s*parse\s*(?:::\s*<\s*([a-zA-Z_]\w*(?:::\w+)*)\s*>)?\s*\(\s*\)\s*\.\s*unwrap\s*\(\s*\)$`)
	headerUnwrap      = regexp.MustCompile(`\.\s*unwrap\s*\(\s*\)$`)
)

func (c resourceClosure) headerValue(raw string) string {
	var literal string
	if m := parsedHeaderValue.FindStringSubmatchIndex(raw); m != nil {
		if m[2] >= 0 {
			switch strings.TrimPrefix(c.scope.pluginPath(raw[m[2]:m[3]]), "tauri::") {
			case "http::HeaderValue", "http::header::HeaderValue":
			default:
				return ""
			}
		}
		literal = raw[:m[0]]
	} else {
		unwrap := headerUnwrap.FindStringIndex(raw)
		if unwrap != nil {
			raw = strings.TrimSpace(raw[:unwrap[0]])
		}
		method, arg, ok := c.call(raw)
		if !ok {
			return ""
		}
		switch strings.TrimPrefix(method, "tauri::") {
		case "http::HeaderValue::from_static", "http::header::HeaderValue::from_static":
			if unwrap != nil {
				return ""
			}
		case "http::HeaderValue::from_str", "http::header::HeaderValue::from_str":
			if unwrap == nil {
				return ""
			}
		default:
			return ""
		}
		literal = arg
	}
	value, ok := c.text(literal)
	if !ok {
		return ""
	}
	if _, err := http.ParseHeaderValue(value); err != nil {
		return ""
	}
	for i := 0; i < len(value); i++ {
		if value[i] >= 0x7f {
			return ""
		}
	}
	return strconv.Quote(value)
}

var resourceBodyBytes = regexp.MustCompile(`\.\s*as_bytes\s*\(\s*\)\s*\.\s*to_vec\s*\(\s*\)\s*\.\s*into\s*\(\s*\)$`)
var resourceBodyLiteral = regexp.MustCompile(`\.\s*to_vec\s*\(\s*\)\s*\.\s*into\s*\(\s*\)$`)

func (c resourceClosure) body(raw string) string {
	if m := resourceBodyBytes.FindStringIndex(raw); m != nil {
		return c.label(raw[:m[0]])
	}
	if m := resourceBodyLiteral.FindStringIndex(raw); m != nil && strings.HasPrefix(raw, "b") {
		if literal, ok := decodeRustQuoted(strings.TrimSpace(raw[1:m[0]]), true); ok {
			return strconv.Quote(literal)
		}
	}
	return ""
}

func (c resourceClosure) status(raw string) string {
	path := strings.TrimPrefix(c.scope.pluginPath(raw), "tauri::")
	name, ok := strings.CutPrefix(path, "http::StatusCode::")
	if !ok {
		return ""
	}
	value := map[string]int{
		"OK": 200, "CREATED": 201, "ACCEPTED": 202, "NO_CONTENT": 204, "RESET_CONTENT": 205, "PARTIAL_CONTENT": 206,
		"MOVED_PERMANENTLY": 301, "FOUND": 302, "SEE_OTHER": 303, "NOT_MODIFIED": 304,
		"TEMPORARY_REDIRECT": 307, "PERMANENT_REDIRECT": 308,
		"BAD_REQUEST": 400, "UNAUTHORIZED": 401, "FORBIDDEN": 403, "NOT_FOUND": 404,
		"METHOD_NOT_ALLOWED": 405, "NOT_ACCEPTABLE": 406, "CONFLICT": 409, "GONE": 410,
		"UNSUPPORTED_MEDIA_TYPE": 415, "RANGE_NOT_SATISFIABLE": 416, "TOO_MANY_REQUESTS": 429,
		"INTERNAL_SERVER_ERROR": 500, "NOT_IMPLEMENTED": 501, "BAD_GATEWAY": 502, "SERVICE_UNAVAILABLE": 503,
	}[name]
	if value == 0 {
		return ""
	}
	return strconv.Itoa(value)
}

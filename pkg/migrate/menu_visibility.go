package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	visibilityTest     = regexp.MustCompile(`^if\s+(!\s*)?([a-zA-Z_]\w*)\s*\.\s*is_visible\s*\(\s*\)\s*`)
	visibilityFallback = regexp.MustCompile(`^\.\s*(?:unwrap_or_default\s*\(\s*\)|unwrap_or\s*\(\s*(true|false)\s*,?\s*\))$`)
)

// windowActions translates a whole conditional before installing any part
// of a listener. Read the live native state once, on the event loop, and
// preserve the distinction between a failed query and a hidden window.
func (h desktopListener) windowActions(body, window string) string {
	body = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body), ";"))
	test := visibilityTest.FindStringSubmatch(body)
	if test == nil {
		return h.statements(body, window)
	}
	if test[2] != window {
		return ""
	}
	rest := body[len(test[0]):]
	open := strings.IndexByte(maskRustLiterals(rest), '{')
	if open < 0 {
		return ""
	}
	fail := "panic(err)"
	result := strings.TrimSpace(rest[:open])
	if fallback := visibilityFallback.FindStringSubmatch(result); fallback != nil {
		fail = "visible = false"
		if fallback[1] == "true" {
			fail = "visible = true"
		}
	} else if end, ok := consumeBuilderResult(result, 0); !ok || end != len(result) || !strings.HasPrefix(result, ".") {
		return ""
	}
	first, tail, ok := eventBlock(rest[open:])
	if !ok {
		return ""
	}
	onTrue := h.statements(first, window)
	if onTrue == "" {
		return ""
	}
	cond := "visible"
	if test[1] != "" {
		cond = "!visible"
	}
	code := fmt.Sprintf("visible,err:=window.IsVisible()\nif err!=nil{%s}\nif %s{\n%s}", fail, cond, onTrue)
	if tail != "" {
		more, ok := strings.CutPrefix(tail, "else")
		if !ok {
			return ""
		}
		second, end, ok := eventBlock(strings.TrimSpace(more))
		if !ok || end != "" {
			return ""
		}
		onFalse := h.statements(second, window)
		if onFalse == "" {
			return ""
		}
		code += "else{\n" + onFalse + "}"
	}
	return code + "\n"
}

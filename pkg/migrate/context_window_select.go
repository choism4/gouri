package migrate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const contextWindowsPath = ".config_mut().app.windows"

var (
	contextSelectWindow = regexp.MustCompile(`^if\s+let\s+Some\s*\(\s*([a-zA-Z_]\w*)\s*\)\s*=\s*([a-zA-Z_]\w*)((?:\s*\.\s*(?:config_mut\s*\(\s*\)|app\b|windows\b))*)`)
	contextIndex        = regexp.MustCompile(`^[0-9][0-9_]*(?:usize)?$`)
	contextPredicate    = regexp.MustCompile(`^\|\s*([a-zA-Z_]\w*)\s*\|\s*`)
)

func contextWindowIndex(raw string) (int, bool) {
	if !contextIndex.MatchString(raw) {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSuffix(strings.ReplaceAll(raw, "_", ""), "usize"), 10, 31)
	return int(n), err == nil
}

// Resolve the optional selection in the running application. In particular,
// get_mut skips a missing index, whereas windows[index] must stop startup.
func (b *pluginBuilder) contextSelectedWindow(text string, paths map[string]string) (string, int) {
	m := contextSelectWindow.FindStringSubmatch(text)
	if m == nil || m[1] == "_" {
		return "", 0
	}
	base, ok := paths[m[2]]
	if !ok || base+strings.Join(strings.Fields(m[3]), "") != contextWindowsPath {
		return "", 0
	}
	method, arg, end := setupNextMethod(text, len(m[0]))
	index, min := "0", 0
	var label string
	switch method {
	case "first_mut", "last_mut":
		if arg != "" {
			return "", 0
		}
		if method == "last_mut" {
			index = "len(cfg.App.Windows)-1"
		}
	case "get_mut":
		n, ok := contextWindowIndex(arg)
		if !ok {
			return "", 0
		}
		index, min = strconv.Itoa(n), n
	case "iter_mut":
		if arg != "" {
			return "", 0
		}
		method, arg, end = setupNextMethod(text, end)
		if method != "find" {
			return "", 0
		}
		label = b.contextLabelPredicate(arg)
		if label == "" {
			return "", 0
		}
	default:
		return "", 0
	}
	body, end, ok := contextIfBody(text, end)
	if !ok {
		return "", 0
	}
	edits := b.contextWindowEdits(m[1], body)
	if edits == "" {
		return "", 0
	}
	if label != "" {
		return fmt.Sprintf("for i:=range cfg.App.Windows{\nwindow:=&cfg.App.Windows[i]\nif window.Label!=%s{continue}\n%sbreak\n}\n", label, edits), end
	}
	return fmt.Sprintf("if len(cfg.App.Windows)>%d{\nwindow:=&cfg.App.Windows[%s]\n%s}\n", min, index, edits), end
}

func (b *pluginBuilder) contextLabelPredicate(expr string) string {
	m := contextPredicate.FindStringSubmatch(expr)
	if m == nil || m[1] == "_" {
		return ""
	}
	expr = expr[len(m[0]):]
	pos := strings.Index(maskRustLiterals(expr), "==")
	if pos < 0 {
		return ""
	}
	left, right := expr[:pos], expr[pos+2:]
	for i := 0; i < 2; i++ {
		field := strings.Join(strings.Fields(left), "")
		if field == m[1]+".label" || field == m[1]+".label.as_str()" {
			return b.label(strings.TrimSpace(right))
		}
		left, right = right, left
	}
	return ""
}

func (b *pluginBuilder) contextWindowEdits(binding, body string) string {
	var edits strings.Builder
	for _, stmt := range splitTopLevel(body, ';') {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		left, right, ok := strings.Cut(stmt, "=")
		field, match := strings.CutPrefix(strings.Join(strings.Fields(left), ""), binding+".")
		if !ok || !match {
			return ""
		}
		change := b.contextWindowField(field, strings.TrimSpace(right))
		if change == "" {
			return ""
		}
		fmt.Fprintf(&edits, "{%s}\n", change)
	}
	return edits.String()
}

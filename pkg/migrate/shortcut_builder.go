package migrate

import (
	"regexp"
	"strings"
)

var (
	shortcutResult = regexp.MustCompile(`^\s*(?:\?|\.\s*unwrap\s*\(\s*\)|\.\s*expect\s*\()`)
)

// Shortcut builder methods return Result<Self>, unlike other plugins.
// Consume only propagation and infallible-on-success extraction. Helpers
// like or_else can choose a different builder and require a manual port.
func shortcutBuilderResult(body string, pos int) (int, bool) {
	m := shortcutResult.FindStringIndex(body[pos:])
	if m == nil {
		return 0, false
	}
	end := pos + m[1]
	if body[end-1] == '(' {
		stop, _ := matchBalanced(body, end-1, '(', ')')
		if stop <= end || body[stop-1] != ')' {
			return 0, false
		}
		if _, ok := extractRustStringLiteral(strings.TrimSpace(body[end : stop-1])); !ok {
			return 0, false
		}
		end = stop
	}
	return end, true
}

func (b *pluginBuilder) shortcutOption(method, arg string) (string, bool) {
	switch method {
	case "with_shortcut":
		if value := b.label(arg); value != "" {
			return "tauriplugin.Shortcuts(" + value + ")", true
		}
	case "with_shortcuts":
		if list := b.listOption("Shortcuts", arg); list != "" {
			return list, true
		}
	case "with_handler":
		b.shortcutHandler = true
		return "", arg != ""
	}
	return "", false
}

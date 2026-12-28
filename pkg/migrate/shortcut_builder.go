package migrate

import (
	"regexp"
	"strings"
)

var (
	shortcutResult   = regexp.MustCompile(`^\s*(?:\?|\.\s*unwrap\s*\(\s*\)|\.\s*expect\s*\()`)
	shortcutSetup    = regexp.MustCompile(`\.\s*setup\s*\(\s*(?:move\s+)?\|[^|]*\|\s*$`)
	desktopBlock     = regexp.MustCompile(`#\s*\[\s*cfg\s*\(\s*desktop\s*\)\s*\]\s*$`)
	desktopAttribute = regexp.MustCompile(`#\s*\[\s*cfg\s*\(\s*desktop\s*\)\s*\]`)
	pluginEnd        = regexp.MustCompile(`^\s*,?\s*\)`)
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

// Never reserve keys from an unused builder, a helper function or a
// conditional branch. The plugin's documented setup closure also uses a
// cfg(desktop) block, which is unconditional on the generated desktop app.
func shortcutRegistration(masked string, start, end int) bool {
	prefix := masked[:start]
	if !entryFunction.MatchString(prefix) {
		return false
	}
	tail := masked[end:]
	if !registration.MatchString(prefix) {
		binding := rustLetBefore.FindStringSubmatch(prefix)
		if binding == nil || !strings.HasPrefix(strings.TrimSpace(tail), ";") {
			return false
		}
		name := binding[1]
		// In .plugin(plugin) the method name is not a reference to
		// the local binding. Other uses before registration are ambiguous.
		found := false
		for _, use := range regexp.MustCompile(`\b`+regexp.QuoteMeta(name)+`\b`).FindAllStringIndex(tail, -1) {
			if strings.HasSuffix(strings.TrimSpace(tail[:use[0]]), ".") {
				continue
			}
			if !registration.MatchString(tail[:use[0]]) {
				return false
			}
			prefix = masked[:end+use[0]]
			tail = tail[use[1]:]
			found = true
			break
		}
		if !found {
			return false
		}
	}
	if !pluginEnd.MatchString(tail) || cfgAttribute.MatchString(desktopAttribute.ReplaceAllString(prefix, "")) {
		return false
	}
	var scopes []int
	for i, c := range prefix {
		switch c {
		case '{':
			scopes = append(scopes, i)
		case '}':
			if len(scopes) == 0 {
				return false
			}
			scopes = scopes[:len(scopes)-1]
		}
	}
	if len(scopes) == 0 {
		return false
	}
	for _, at := range scopes[1:] {
		if !shortcutSetup.MatchString(prefix[:at]) && !desktopBlock.MatchString(prefix[:at]) {
			return false
		}
	}
	return true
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

package migrate

import (
	"regexp"
	"strings"
)

var (
	appSetup         = regexp.MustCompile(`\.\s*setup\s*\(\s*(?:move\s+)?\|[^|]*\|\s*$`)
	desktopBlock     = regexp.MustCompile(`#\s*\[\s*cfg\s*\(\s*desktop\s*\)\s*\]\s*$`)
	desktopAttribute = regexp.MustCompile(`#\s*\[\s*cfg\s*\(\s*desktop\s*\)\s*\]`)
	pluginEnd        = regexp.MustCompile(`^\s*,?\s*\)`)
)

// Only transfer startup options at a plugin registration. A helper or a
// conditional branch may never run. A cfg(desktop) block in setup is
// unconditional on the generated desktop app.
func startupRegistration(masked string, start, end int) bool {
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
	call := registration.FindStringIndex(prefix)
	if !pluginEnd.MatchString(tail) || call == nil {
		return false
	}
	return startupSite(prefix, call[0])
}

func startupSite(prefix string, call int) bool {
	if !entryFunction.MatchString(prefix) || cfgAttribute.MatchString(desktopAttribute.ReplaceAllString(prefix, "")) {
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
		if !appSetup.MatchString(prefix[:at]) && !desktopBlock.MatchString(prefix[:at]) {
			return false
		}
	}
	return startupExpression(prefix[scopes[len(scopes)-1]+1 : call])
}

// Look back only through this statement, past any completed method calls.
// A braceless closure (e.g. enabled.then(|| app.plugin(...))) can defer a
// registration just as a nested block can.
func startupExpression(prefix string) bool {
	depth := 0
	for i := len(prefix) - 1; i >= 0; i-- {
		switch prefix[i] {
		case ')', ']', '}':
			depth++
		case '(', '[', '{':
			depth--
			if depth < 0 {
				return false
			}
		case ';':
			if depth == 0 {
				return true
			}
		case '|', '&':
			if depth == 0 && (prefix[i] == '|' || i > 0 && prefix[i-1] == '&') {
				return false
			}
		}
	}
	return depth == 0
}

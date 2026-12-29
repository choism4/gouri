package migrate

import "strings"

// joinAppBuilder follows ownership through adjacent assignments to a
// local Tauri builder. Keep the source and its masked view in sync so
// callbacks can still use the original string literals and plugin sites.
// Leave branches, helper calls and other intervening code untouched.
func joinAppBuilder(scope *rustModule, fn pluginFunction, masked string) (pluginFunction, string) {
	entry := setupEntry.FindStringIndex(masked)
	if entry == nil || fn.conditional {
		return fn, masked
	}
	pos := entry[1]
	for pos < len(masked) {
		id, _ := readIdent(masked, pos)
		if id != "let" && id != "use" {
			break
		}
		if binding := setupLet.FindStringSubmatch(masked[pos:]); binding != nil && binding[1] != "_" {
			start := pos + len(binding[0])
			if ctor := rustConstructor.FindStringSubmatch(masked[start:]); ctor != nil && strings.HasPrefix(masked[start:], ctor[0]) {
				local := scope.withImports(scanBlockImports(masked).at(start))
				if local.pluginPath(ctor[1]) == "tauri::Builder" {
					return joinBuilderStatements(fn, masked, pos, start, start+len(ctor[0]), binding[1])
				}
			}
		}
		stop := setupTerminator(masked[pos:])
		if stop < 0 {
			break
		}
		pos = skipSpacesAndNewlines(masked, pos+stop+1)
	}
	return fn, masked
}

func joinBuilderStatements(fn pluginFunction, masked string, first, start, pos int, binding string) (pluginFunction, string) {
	var parts, imports [][2]int
	var threadGuard string
	var threadGuards []string
	for pos < len(masked) {
		if method, _, end := setupNextMethod(masked, pos); end > 0 {
			if method == "any_thread" {
				threadGuards = append(threadGuards, threadGuard)
			}
			if method == "run" || method == "build" {
				// runCall also needs the name that received the finished app.
				if len(parts) == 0 || (method == "run" && binding != "") {
					break
				}
				joined := func(s string) string {
					var text strings.Builder
					text.WriteString(s[:first])
					for _, part := range imports {
						text.WriteString(s[part[0]:part[1]])
					}
					if binding != "" {
						text.WriteString("let " + binding + " = ")
					}
					for _, part := range parts {
						text.WriteString(s[part[0]:part[1]])
					}
					text.WriteString(s[start:])
					return text.String()
				}
				fn.threadGuards = threadGuards
				fn.body = joined(fn.body)
				return fn, joined(masked)
			}
			pos = end
			continue
		}
		pos = skipSpacesAndNewlines(masked, pos)
		if binding == "" || pos >= len(masked) || masked[pos] != ';' {
			break
		}
		parts = append(parts, [2]int{start, pos})
		pos = skipSpacesAndNewlines(masked, pos+1)
		// A use item is scoped to the entire block, regardless of position.
		for {
			if name, _ := readIdent(masked, pos); name != "use" {
				break
			}
			stop := setupTerminator(masked[pos:])
			if stop < 0 {
				return fn, masked
			}
			imports = append(imports, [2]int{pos, pos + stop + 1})
			pos = skipSpacesAndNewlines(masked, pos+stop+1)
		}
		// Other platform or feature predicates can select a different builder.
		macOnly := false
		threadGuard = ""
		if strings.HasPrefix(masked[pos:], "#") {
			match := desktopAttribute.FindStringIndex(masked[pos:])
			if match == nil || match[0] != 0 {
				var stop int
				stop, macOnly, threadGuard = platformBuilderAttribute(fn.body[pos:])
				if stop == 0 {
					break
				}
				pos += stop
			} else {
				pos += match[1]
			}
			pos = skipSpacesAndNewlines(masked, pos)
		}
		target := ""
		if decl := setupLet.FindStringSubmatch(masked[pos:]); decl != nil {
			target = decl[1]
			if target == "_" {
				break
			}
			pos += len(decl[0])
		} else if left, end := readIdent(masked, pos); left == binding {
			eq := skipSpacesAndNewlines(masked, end)
			if eq < len(masked) && masked[eq] == '=' {
				target = left
				pos = skipSpacesAndNewlines(masked, eq+1)
			}
		}
		name, end := readIdent(masked, pos)
		if name != binding || macOnly && (target != binding || !macBuilderOptions(fn.body, end)) ||
			threadGuard != "" && (target != binding || !anyThreadStatement(fn.body, end)) {
			break
		}
		binding = target
		pos = end
		start = pos
	}
	return fn, masked
}

package migrate

import (
	"fmt"
	"strings"
)

// Tauri exports commands through the handler, not through the attribute alone.
// Keep source discovery separate from the command set used for code generation.
type invokeHandler struct {
	scope    *rustModule
	file     string
	line     int
	argument string
}

// A direct builder call is the common unambiguous form. An expression that
// cannot be read as a static list must not turn into an empty handler.
func findInvokeHandlers(body string, scope *rustModule, file string, line int, attrs []rustAttr) []invokeHandler {
	var out []invokeHandler
	conditional := false
	for _, a := range attrs {
		if name, _, _ := strings.Cut(a.content, "("); strings.TrimSpace(name) == "cfg" {
			conditional = true
		}
	}
	for i := 0; i < len(body); {
		c := body[i]
		switch {
		case c == '"' || c == 'r' && isRawStringStart(body, i) || c == 'b' && i+1 < len(body) && (body[i+1] == '"' || body[i+1] == 'r' && isRawStringStart(body, i+1)):
			i, _ = skipRustString(body, i)
			continue
		case c == '\'':
			if end, ok := skipCharLiteral(body, i); ok {
				i = end
				continue
			}
		case c == '.':
			name, end := readIdent(body, skipSpacesAndNewlines(body, i+1))
			j := skipSpacesAndNewlines(body, end)
			if name != "invoke_handler" || j >= len(body) || body[j] != '(' {
				break
			}
			stop, _ := matchBalanced(body, j, '(', ')')
			if stop > j+1 && strings.TrimSpace(body[j+1:stop-1]) == "" {
				// Some generators supply a getter with this name.
				i = stop
				continue
			}
			call := invokeHandler{scope: scope, file: file, line: line + strings.Count(body[:i], "\n")}
			if !conditional && stop > j+1 && stop <= len(body) && body[stop-1] == ')' {
				call.argument = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body[j+1:stop-1]), ","))
			}
			out = append(out, call)
			i = stop
			continue
		}
		i++
	}
	return out
}

func (h invokeHandler) commandPaths() ([]string, bool) {
	macro, body, ok := strings.Cut(h.argument, "!")
	if !ok {
		return nil, false
	}
	macro = strings.TrimPrefix(pathSeparator.ReplaceAllString(strings.TrimSpace(macro), "::"), "::")
	if macro != "tauri::generate_handler" && h.scope.imports[macro] != "crate::tauri::generate_handler" {
		return nil, false
	}
	body = strings.TrimSpace(body)
	if !matchesOuterDelim(body, '[', ']') && !matchesOuterDelim(body, '(', ')') && !matchesOuterDelim(body, '{', '}') {
		return nil, false
	}
	var paths []string
	for _, part := range splitTopLevel(body[1:len(body)-1], ',') {
		path := pathSeparator.ReplaceAllString(strings.TrimSpace(part), "::")
		if path == "" {
			continue
		}
		// Attributes (including cfg), nested macros and computed paths require
		// the build's feature selection or macro expansion.
		if rustTypePath.FindString(path) != path {
			return nil, false
		}
		paths = append(paths, strings.ReplaceAll(path, "r#", ""))
	}
	return paths, true
}

func selectRegisteredCommands(raw *rawRustScan) {
	if len(raw.handlers) == 0 {
		return
	}
	warn := func(reason string) {
		raw.warnings = append(raw.warnings, "invoke_handler: "+reason+"; check the generated command list against the active Rust handler")
	}
	if len(raw.handlers) != 1 {
		warn("multiple registrations")
		return
	}
	h := raw.handlers[0]
	paths, ok := h.commandPaths()
	if !ok {
		warn(fmt.Sprintf("%s:%d: cannot infer a single static tauri::generate_handler! list", h.file, h.line))
		return
	}
	symbols := newRustSymbols[rawRustCommand](raw.modules)
	for i := range raw.commands {
		c := &raw.commands[i]
		key := c.scope.path + "::" + c.rustName
		if _, duplicate := symbols.paths[key]; duplicate {
			// More than one definition of this path, e.g. mutually exclusive cfgs.
			symbols.paths[key] = nil
			continue
		}
		symbols.paths[key] = c
	}
	registered := make(map[*rawRustCommand]bool, len(paths))
	for _, p := range paths {
		c := symbols.lookup(h.scope, p)
		if c == nil {
			warn(fmt.Sprintf("%s:%d: cannot resolve %q to one command definition", h.file, h.line, p))
			return
		}
		registered[c] = true
	}
	var selected []rawRustCommand
	for i := range raw.commands {
		c := &raw.commands[i]
		if registered[c] {
			selected = append(selected, *c)
		} else {
			raw.warnings = append(raw.warnings, fmt.Sprintf("%s:%d: command %q omitted because it is not registered in generate_handler!", c.cmd.SourceFile, c.cmd.Line, c.cmd.Name))
		}
	}
	raw.commands = selected
}

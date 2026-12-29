package migrate

import (
	"regexp"
	"strings"
)

var (
	contextConsumer    = regexp.MustCompile(`\.\s*(?:build|run)\s*\(\s*([a-zA-Z_]\w*)\s*,?\s*\)`)
	contextInitializer = regexp.MustCompile(`^(?:::)?\s*([a-zA-Z_]\w*(?:\s*::\s*[a-zA-Z_]\w*)*)\s*!\s*\(\s*\)$`)
)

// Resolve a generated context before classifying the builder, its plugin
// registrations, setup and run callbacks. All four must see the same call.
func linkAppContexts(modules []*rustModule, project string) {
	for _, m := range modules {
		if m.path != "crate" || m.dependency != nil {
			continue
		}
		for i := range m.pluginFunctions {
			fn := &m.pluginFunctions[i]
			if entryFunction.MatchString(fn.body) {
				fn.bindAppContext(m, modules, project)
			}
		}
	}
}

func (fn *pluginFunction) bindAppContext(m *rustModule, modules []*rustModule, project string) {
	masked := maskRustLiterals(fn.body)
	start := setupEntry.FindStringIndex(masked)
	if start == nil || appContext.MatchString(masked) {
		return
	}
	calls := contextConsumer.FindAllStringSubmatchIndex(masked, -1)
	if len(calls) == 0 {
		return
	}
	imports := scanBlockImports(masked)
	for pos := start[1]; pos < len(masked); {
		id, after := readIdent(masked, pos)
		if id != "let" && id != "use" {
			return
		}
		stop := setupTerminator(masked[pos:])
		if stop < 0 {
			return
		}
		stop += pos
		if id == "let" {
			name, eq, ok := parseLetBindingPrefix(masked, after)
			if ok && eq < stop && name != "_" {
				expr := strings.TrimSpace(fn.body[eq+1 : stop])
				if init := contextInitializer.FindStringSubmatch(expr); init != nil {
					path := m.withImports(imports.at(eq)).pluginPath(init[1])
					if path == "tauri::generate_context" || (path == "generate_context" && init[1] == path) {
						b := pluginBuilder{file: fn.file, project: project, scope: m.withImports(imports.at(eq)), symbols: defaultSymbols(modules)}
						fn.consumeAppContext(&b, masked, stop+1, name, calls)
						return
					}
				}
			}
		}
		pos = skipSpacesAndNewlines(masked, stop+1)
	}
}

func (fn *pluginFunction) consumeAppContext(b *pluginBuilder, masked string, after int, name string, calls [][]int) {
	for _, call := range calls {
		if call[0] < after || masked[call[2]:call[3]] != name {
			continue
		}
		// Keep local use items visible to subsequent builder registrations.
		for after < call[0] {
			pos := skipSpacesAndNewlines(masked, after)
			if id, _ := readIdent(masked, pos); id != "use" {
				break
			}
			end := setupTerminator(masked[pos:call[0]])
			if end < 0 {
				return
			}
			after = pos + end + 1
		}
		code, n, ok := b.contextChanges(name, fn.body[after:call[0]], masked[after:call[0]])
		if !ok {
			fn.manualContext = true
			return
		}
		// Keep every previously recorded source plugin offset valid.
		for _, p := range fn.plugins {
			if p.end > call[2] {
				return
			}
		}
		fn.contextCode = code
		fn.body = fn.body[:after] + strings.Repeat(" ", n) + fn.body[after+n:call[2]] + "tauri::generate_context!()" + fn.body[call[3]:]
		return
	}
}

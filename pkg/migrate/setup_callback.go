package migrate

import (
	"regexp"
	"strings"
)

// A named setup callback has its own imports, source-relative includes and
// plugin sites. Keep that function intact and follow only a direct reference
// on the application builder, never a plugin builder or an uncalled helper.
type setupCallback struct {
	scope *rustModule
	fn    *pluginFunction
	app   string
	open  int
}

var (
	setupSignature  = regexp.MustCompile(`^\s*([a-zA-Z_]\w*)\s*\(\s*([a-zA-Z_]\w*)\s*:\s*&\s*mut\s+([a-zA-Z_]\w*(?:\s*::\s*[a-zA-Z_]\w*)*)\s*(?:<\s*(?:tauri\s*::\s*)?Wry\s*>)?\s*,?\s*\)\s*->[^;{}]+\{`)
	setupPath       = regexp.MustCompile(`^[a-zA-Z_]\w*(?:::[a-zA-Z_]\w*)*$`)
	setupForward    = regexp.MustCompile(`^(?:move\s*)?\|\s*([a-zA-Z_]\w*)\s*\|\s*(\{?)\s*([a-zA-Z_]\w*(?:::[a-zA-Z_]\w*)*)\s*\(\s*([a-zA-Z_]\w*)\s*,?\s*\)\s*(.*)$`)
	setupForwardEnd = regexp.MustCompile(`^\?\s*;\s*Ok\s*\(\s*\(\s*\)\s*\)\s*\}$`)
)

func setupReference(arg string) string {
	arg = pathSeparator.ReplaceAllString(strings.Join(strings.Fields(arg), " "), "::")
	if setupPath.MatchString(arg) {
		return arg
	}
	// Accept a closure that only forwards the original &mut App and result.
	m := setupForward.FindStringSubmatch(arg)
	if m == nil || m[1] != m[4] {
		return ""
	}
	if m[2] == "" && m[5] == "" || m[2] == "{" && (m[5] == "}" || setupForwardEnd.MatchString(m[5])) {
		return m[3]
	}
	return ""
}

func linkSetupCallbacks(modules []*rustModule) {
	defs := newRustSymbols[setupCallback](modules)
	for _, m := range modules {
		if m.dependency != nil {
			continue
		}
		for i := range m.pluginFunctions {
			fn := &m.pluginFunctions[i]
			parts := setupSignature.FindStringSubmatch(fn.body)
			if parts == nil || m.pluginPath(parts[3]) != "tauri::App" {
				continue
			}
			anyTarget, all := fn.target.onDesktop()
			if !anyTarget {
				continue
			}
			key := m.path + "::" + parts[1]
			if _, seen := defs.paths[key]; seen || !all {
				defs.paths[key] = nil
			} else {
				defs.paths[key] = &setupCallback{m, fn, parts[2], len(parts[0]) - 1}
			}
		}
	}
	for _, m := range modules {
		if m.path != "crate" || m.dependency != nil {
			continue
		}
		for i := range m.pluginFunctions {
			entry := &m.pluginFunctions[i]
			if !entryFunction.MatchString(entry.body) || !strings.Contains(entry.body, "setup") {
				continue
			}
			if _, all := entry.target.onDesktop(); !all {
				continue
			}
			linkEntrySetup(m, entry, &defs)
		}
	}
}
func linkEntrySetup(m *rustModule, entry *pluginFunction, defs *rustSymbols[setupCallback]) {
	fn := *entry
	fn.conditional = false
	fn, masked := joinAppBuilder(m, fn, fn.applicationMask())
	if !appContext.MatchString(masked) {
		return
	}
	b := pluginBuilder{scope: m}
	_, _, start := b.runCall(fn, masked)
	local, pos := b.appChain(fn, masked, start)
	if local == nil {
		return
	}
	var ref string
	for {
		name, _, end := setupNextMethod(masked, pos)
		if end == 0 {
			break
		}
		if name == "setup" {
			if ref != "" {
				break
			}
			_, arg, _ := setupNextMethod(fn.body, pos)
			ref = setupReference(arg)
			if ref == "" {
				break
			}
			// A binding may hide a function item of the same name.
			if !strings.Contains(ref, "::") && regexp.MustCompile(`\b(?:let\s+(?:mut\s+)?|fn\s+)`+regexp.QuoteMeta(ref)+`\b`).MatchString(masked[:pos]) {
				break
			}
		}
		if name == "run" || name == "build" {
			if ref != "" && appContext.MatchString(masked[pos:end]) {
				entry.namedSetup = true
				if cb := defs.lookup(local.scope, ref); cb != nil {
					entry.callback = cb
					cb.fn.inSetup = true
					cb.fn.conditional = false
				}
			}
			break
		}
		pos = end
	}
}

func (fn pluginFunction) setupOperations(masked string) string {
	if fn.callback == nil {
		return masked
	}
	return masked + "\n" + fn.callback.fn.applicationMask()[fn.callback.open:]
}

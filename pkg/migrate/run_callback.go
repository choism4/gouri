package migrate

import (
	"regexp"
	"strings"
)

const (
	runTypePath = `[a-zA-Z_]\w*(?:\s*::\s*[a-zA-Z_]\w*)*`
	runAppArg   = `\s*([a-zA-Z_]\w*)\s*(?::\s*&\s*(` + runTypePath + `)\s*(?:<\s*(` + runTypePath + `)\s*>)?\s*)?`
	runEventArg = `,\s*([a-zA-Z_]\w*)\s*(?::\s*(` + runTypePath + `)\s*)?,?\s*`
)

var (
	runSignature = regexp.MustCompile(`^\s*([a-zA-Z_]\w*)\s*(?:<\s*([a-zA-Z_]\w*)\s*:\s*(` + runTypePath + `)\s*,?\s*>\s*)?\(` + runAppArg + runEventArg + `\)\s*(?:->\s*\(\s*\)\s*)?\{`)
	runClosure   = regexp.MustCompile(`^(?:move\s*)?\|` + runAppArg + runEventArg + `\|\s*`)
	runForward   = regexp.MustCompile(`^(` + runTypePath + `)\s*\(\s*([a-zA-Z_]\w*)\s*,\s*([a-zA-Z_]\w*)\s*,?\s*\)$`)
)

type runCallback struct {
	scope            *rustModule
	app, event, body string
}

// Closures may infer either parameter. Functions must declare the Tauri
// types and use the same runtime parameter as their AppHandle.
func runTypes(scope *rustModule, args []string, runtime string) bool {
	if args[1] != "" && scope.pluginPath(args[1]) != "tauri::AppHandle" ||
		args[4] != "" && scope.pluginPath(args[4]) != "tauri::RunEvent" {
		return false
	}
	if runtime != "" {
		return args[2] == runtime
	}
	return args[2] == "" || scope.pluginPath(args[2]) == "tauri::Wry"
}

func namedRunCallback(modules []*rustModule, scope *rustModule, ref string) *runCallback {
	defs := newRustSymbols[runCallback](modules)
	for _, m := range modules {
		if m.dependency != nil {
			continue
		}
		for _, fn := range m.pluginFunctions {
			sig := runSignature.FindStringSubmatch(fn.body)
			if sig == nil {
				continue
			}
			anyTarget, all := fn.target.onDesktop()
			if !anyTarget {
				continue
			}
			key := m.path + "::" + sig[1]
			_, seen := defs.paths[key]
			defs.paths[key] = nil
			runtime, bound, args := sig[2], sig[3], sig[4:]
			if seen || !all || args[1] == "" || args[4] == "" || !runTypes(m, args, runtime) ||
				(runtime != "" && m.pluginPath(bound) != "tauri::Runtime") {
				continue
			}
			defs.paths[key] = &runCallback{m, args[0], args[3], fn.body[len(sig[0])-1:]}
		}
	}
	return defs.lookup(scope, ref)
}

// Resolve in the caller's scope, then interpret the complete event body
// in its definition's scope. Only a pure forwarding closure can be elided.
func (b pluginBuilder) desktopRunHandler(modules []*rustModule, masked string, start int, args string) (string, bool) {
	b.scope = b.scope.withImports(scanBlockImports(masked).at(start))
	ref := args
	if m := runClosure.FindStringSubmatch(args); m != nil {
		if !runTypes(b.scope, m[1:], "") {
			return "", false
		}
		body := strings.TrimSpace(args[len(m[0]):])
		call := body
		if inner, rest, ok := eventBlock(body); ok && rest == "" {
			call = strings.TrimSpace(strings.TrimSuffix(inner, ";"))
		}
		f := runForward.FindStringSubmatch(call)
		if f == nil {
			return b.runCallbackBody(m[1], m[4], body)
		}
		if f[2] != m[1] || f[3] != m[4] || m[1] == m[4] || m[1] == "_" || m[4] == "_" {
			return "", false
		}
		ref = f[1]
	}
	ref = pathSeparator.ReplaceAllString(ref, "::")
	if !setupPath.MatchString(ref) || (!strings.Contains(ref, "::") && regexp.MustCompile(`\b(?:let\s+(?:mut\s+)?|fn\s+)`+regexp.QuoteMeta(ref)+`\b`).MatchString(masked[:start])) {
		return "", false
	}
	cb := namedRunCallback(modules, b.scope, ref)
	if cb == nil {
		return "", false
	}
	b.scope = cb.scope
	return b.runCallbackBody(cb.app, cb.event, cb.body)
}

package migrate

import (
	"fmt"
	"slices"
	"strings"
)

// Tauri exports commands through the handler, not through the attribute alone.
// Keep source discovery separate from the command set used for code generation.
type invokeHandler struct {
	target   commandTarget
	scope    *rustModule
	file     string
	line     int
	argument string
}

// A direct builder call is the common unambiguous form. An expression that
// cannot be read as a static list must not turn into an empty handler.
func findInvokeHandlers(body string, scope *rustModule, file string, line int, attrs []rustAttr) []invokeHandler {
	var out []invokeHandler
	base := scope.commandTarget.restrict(attrs)
	masked := maskRustLiterals(body)
	for i := 0; i < len(body); i++ {
		if masked[i] != '.' {
			continue
		}
		name, end := readIdent(body, skipSpacesAndNewlines(body, i+1))
		j := skipSpacesAndNewlines(body, end)
		if name != "invoke_handler" || j >= len(body) || body[j] != '(' {
			continue
		}
		stop, _ := matchBalanced(body, j, '(', ')')
		if stop > j+1 && strings.TrimSpace(body[j+1:stop-1]) == "" {
			// Some generators supply a getter with this name.
			i = stop - 1
			continue
		}
		target := base.atRegistration(body, masked[:i])
		call := invokeHandler{target: target, scope: scope, file: file, line: line + strings.Count(body[:i], "\n")}
		if !target.unknown && stop > j+1 && stop <= len(body) && body[stop-1] == ')' {
			call.argument = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body[j+1:stop-1]), ","))
		}
		out = append(out, call)
		i = stop - 1
	}
	return out
}

type registeredPath struct {
	path, condition string
}

func (h invokeHandler) commandPaths() ([]registeredPath, bool) {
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
	var paths []registeredPath
	for _, part := range splitTopLevel(body[1:len(body)-1], ',') {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var guards []string
		disabled := false
		for strings.HasPrefix(part, "#[") {
			guard, rest, ok := h.target.features.builderCondition(part)
			if !ok {
				return nil, false
			}
			disabled = disabled || guard == "false"
			if guard != "true" && !slices.Contains(guards, guard) {
				guards = append(guards, guard)
			}
			part = rest
		}
		// cfg(test) functions are absent from a production scan.
		if disabled {
			continue
		}
		path := pathSeparator.ReplaceAllString(part, "::")
		// Nested macros and computed paths still require the Rust build context.
		if path == "" || rustTypePath.FindString(path) != path {
			return nil, false
		}
		paths = append(paths, registeredPath{strings.ReplaceAll(path, "r#", ""), strings.Join(guards, " && ")})
	}
	return paths, true
}

type commandDefinitions []*rawRustCommand

type handlerArm struct {
	command *rawRustCommand
	guard   string
}

func (h invokeHandler) resolve(symbols rustSymbols[commandDefinitions]) ([]handlerArm, error) {
	paths, ok := h.commandPaths()
	if !ok {
		return nil, fmt.Errorf("%s:%d: cannot infer a static tauri::generate_handler! list", h.file, h.line)
	}
	var arms []handlerArm
	for _, p := range paths {
		set := symbols.lookup(h.scope, p.path)
		if set == nil {
			return nil, fmt.Errorf("%s:%d: cannot resolve command %q", h.file, h.line, p.path)
		}
		for i, c := range *set {
			if c.target.unknown {
				return nil, fmt.Errorf("%s:%d: unrecognized cfg on %q", c.cmd.SourceFile, c.cmd.Line, p.path)
			}
			for _, prev := range (*set)[:i] {
				if c.target.overlaps(prev.target) {
					return nil, fmt.Errorf("%s:%d: multiple definitions of %q on the same target", h.file, h.line, p.path)
				}
			}
			if c.target.overlaps(h.target) {
				guard := bothTargets(bothTargets(h.target.guard, c.target.guard), p.condition)
				arms = append(arms, handlerArm{c, guard})
			}
		}
	}
	return arms, nil
}

func selectRegisteredCommands(raw *rawRustScan) {
	if len(raw.handlers) == 0 {
		return
	}
	warn := func(reason string) {
		raw.warnings = append(raw.warnings, "invoke_handler: "+reason+"; check the generated command list against the active Rust handler")
	}
	// Several builders or definitions are unambiguous when at most one
	// is present on each target, e.g. desktop and mobile entry points.
	symbols := newRustSymbols[commandDefinitions](raw.modules)
	for i := range raw.commands {
		c := &raw.commands[i]
		key := c.scope.path + "::" + c.rustName
		if symbols.paths[key] == nil {
			symbols.paths[key] = new(commandDefinitions)
		}
		set := symbols.paths[key]
		*set = append(*set, c)
	}
	// generate_handler! expands to a match in registration order. Different
	// functions can have the same public name and different argument types.
	// Group consecutive alternatives for the same function before excluding
	// targets already handled by a previous arm.
	byName := make(map[string][]handlerArm)
	listed := make(map[*rawRustCommand]bool)
	for i, h := range raw.handlers {
		// A disabled module need not contain a resolvable handler.
		if h.target.guard != "" && !h.target.overlaps(h.target) {
			continue
		}
		for _, prev := range raw.handlers[:i] {
			if h.target.overlaps(prev.target) {
				warn("multiple registrations on the same target")
				return
			}
		}
		resolved, err := h.resolve(symbols)
		if err != nil {
			warn(err.Error())
			return
		}
		for _, arm := range resolved {
			c := arm.command
			listed[c] = true
			arms := byName[c.cmd.Name]
			if n := len(arms); n > 0 && arms[n-1].command == c {
				arms[n-1].guard = eitherTarget(arms[n-1].guard, arm.guard)
			} else {
				byName[c.cmd.Name] = append(arms, arm)
			}
		}
	}
	registered := make(map[*rawRustCommand]string, len(listed))
	for _, arms := range byName {
		var covered string
		for i, arm := range arms {
			guard := arm.guard
			if i == 0 {
				covered = guard
			} else {
				if covered == "" {
					break
				}
				guard = bothTargets("!("+covered+")", guard)
				covered = eitherTarget(covered, arm.guard)
			}
			if old, ok := registered[arm.command]; ok {
				guard = eitherTarget(old, guard)
			}
			registered[arm.command] = guard
		}
	}
	var selected []rawRustCommand
	for i := range raw.commands {
		c := &raw.commands[i]
		if guard, ok := registered[c]; ok {
			c.cmd.platform = guard
			selected = append(selected, *c)
		} else if listed[c] {
			raw.warnings = append(raw.warnings, fmt.Sprintf("%s:%d: command %q shadowed by an earlier handler for the same name", c.cmd.SourceFile, c.cmd.Line, c.cmd.Name))
		} else {
			raw.warnings = append(raw.warnings, fmt.Sprintf("%s:%d: command %q omitted because it is not registered in generate_handler!", c.cmd.SourceFile, c.cmd.Line, c.cmd.Name))
		}
	}
	raw.commands = selected
}

// Empty target conditions are unconditional.
func eitherTarget(a, b string) string {
	if a == "" || b == "" {
		return ""
	}
	if a == b {
		return a
	}
	return a + " || " + b
}

func bothTargets(a, b string) string {
	if a == "" || a == b {
		return b
	}
	if b == "" {
		return a
	}
	return "(" + a + ") && (" + b + ")"
}

// A command and its handler can each be gated by the containing module
// and the function itself. Keep the Rust predicates to check overlap,
// and emit only the Go conditions produced by platformExpr.
type commandTarget struct {
	features   rustFeatures
	guard      string
	predicates []string
	unknown    bool
}

func (t commandTarget) restrict(attrs []rustAttr) commandTarget {
	for _, attr := range attrs {
		name, body, ok := strings.Cut(attr.content, "(")
		if strings.TrimSpace(name) != "cfg" {
			if strings.TrimSpace(name) == "cfg_attr" && cfgAttribute.MatchString(body) {
				t.unknown = true
			}
			continue
		}
		expr, close := strings.CutSuffix(strings.TrimSpace(body), ")")
		guard, known := t.features.platformExpr(expr)
		if !ok || !close || !known {
			t.unknown = true
			continue
		}
		if guard == "true" {
			continue
		}
		t.guard = bothTargets(t.guard, guard)
		t.predicates = append(slices.Clip(t.predicates), expr)
	}
	return t
}

// Only attributes of the registration's statement and enclosing blocks
// apply. In particular, a previous cfg-gated let binding or a sibling
// block must not disable the following call. Literals are blanked in
// prefix so their braces and semicolons do not affect nesting.
func (target commandTarget) atRegistration(body, prefix string) commandTarget {
	var starts []int
	for i, c := range prefix {
		switch c {
		case '{':
			starts = append(starts, i+1)
		case '}', ';':
			if c == '}' && len(starts) > 0 {
				starts = starts[:len(starts)-1]
			}
			if len(starts) > 0 {
				starts[len(starts)-1] = i + 1
			}
		}
	}
	for _, start := range starts {
		pos := skipSpacesAndNewlines(prefix, start)
		for pos < len(prefix) && prefix[pos] == '#' {
			open := skipSpacesAndNewlines(prefix, pos+1)
			if open >= len(prefix) || prefix[open] != '[' {
				break
			}
			end, _ := matchBalanced(body, open, '[', ']')
			if end <= open+1 || end > len(prefix) || body[end-1] != ']' {
				break
			}
			target = target.restrict([]rustAttr{{content: body[open+1 : end-1]}})
			pos = skipSpacesAndNewlines(prefix, end)
		}
	}
	return target
}

func (t commandTarget) active(target cargoTarget) bool {
	for _, p := range t.predicates {
		if !target.evalCfg(p, true, t.features[target.platform]) {
			return false
		}
	}
	return true
}

func (t commandTarget) overlaps(other commandTarget) bool {
	for _, platform := range tauriPlatforms {
		for _, arch := range cargoArchs(platform) {
			target := cargoTarget{platform: platform, arch: arch}
			if t.active(target) && other.active(target) {
				return true
			}
		}
	}
	return false
}

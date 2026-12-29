package migrate

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Tauri exports commands through the handler, not through the attribute alone.
// Keep source discovery separate from the command set used for code generation.
type invokeHandler struct {
	plugin   *sourcePlugin
	target   commandTarget
	scope    *rustModule
	file     string
	line     int
	argument string
	imports  []string
}

// A direct builder call is the common unambiguous form. An expression that
// cannot be read as a static list must not turn into an empty handler.
func findInvokeHandlers(fn *pluginFunction, scope *rustModule, line int) []invokeHandler {
	body, file := fn.body, fn.file
	var out []invokeHandler
	var spans []handlerSpan
	base := fn.target
	masked := maskRustLiterals(body)
	imports := scanBlockImports(masked)
	plugins := fn.sourcePluginHandlers(masked, scope, imports, line)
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
		// A second invoke_handler on the same plugin builder replaces
		// the first, including across intervening method calls.
		if p := plugins[i]; p != nil && p.handler != i {
			i = stop - 1
			continue
		}
		target := base.atRegistration(body, masked[:i])
		call := invokeHandler{plugin: plugins[i], target: target, scope: scope, file: file, line: line + strings.Count(body[:i], "\n")}
		if !target.unknown && stop > j+1 && stop <= len(body) && body[stop-1] == ')' {
			arg, pos := handlerExpression(body, masked, j+1, stop-1)
			call.argument, call.imports = arg, imports.at(pos)
		}
		// Two successive calls on the same expression set the same slot.
		if n := len(spans); n > 0 && strings.TrimSpace(masked[spans[n-1].end:i]) == "" {
			out[n-1] = call
			spans[n-1].end = stop
		} else {
			out = append(out, call)
			spans = append(spans, handlerSpan{i, stop})
		}
		i = stop - 1
	}
	if len(out) > 1 {
		applyHandlerReplacements(masked, out, spans)
	}
	return out
}

type handlerSpan struct{ start, end int }

// A handler can be a direct macro, the tail expression of a block with
// imports, or a typed local. Resolve paths where the macro was expanded.
func handlerExpression(body, masked string, start, end int) (string, int) {
	for start < end {
		start = skipSpacesAndNewlines(body, start)
		if start >= end {
			break
		}
		arg := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body[start:end]), ","))
		end = start + len(arg)
		if matchesOuterDelim(arg, '(', ')') {
			start++
			end--
			continue
		}
		if matchesOuterDelim(arg, '{', '}') {
			start++
			end--
			for start < end {
				word, next := readIdent(masked, skipSpacesAndNewlines(masked, start))
				if word != "use" {
					break
				}
				start, _ = skipRustSemicolonItem(masked, next)
			}
			continue
		}
		if isCleanRustIdent(arg) {
			if first, last, ok := localInitializer(masked[:start], arg); ok {
				start, end = first, last
				continue
			}
		}
		return arg, start
	}
	return "", start
}

// Tauri's Builder::invoke_handler replaces the previous closure. Follow
// adjacent let b = b.invoke_handler(...) statements and remove an earlier
// handler only on targets on which its replacement is compiled. Registrations
// on unrelated builders still go through the normal ambiguity check.
func applyHandlerReplacements(masked string, handlers []invokeHandler, spans []handlerSpan) {
	type binding struct {
		start, end     int
		name, receiver string
	}
	sites := make([]binding, len(spans))
	for i, span := range spans {
		prefix := masked[:span.start]
		starts := registrationStarts(prefix)
		if len(starts) == 0 || len(starts) > 2 {
			continue
		}
		start := starts[0]
		pos := skipSpacesAndNewlines(prefix, start)
		for strings.HasPrefix(prefix[pos:], "#[") {
			end, _ := matchBalanced(prefix, pos+1, '[', ']')
			pos = skipSpacesAndNewlines(prefix, end)
		}
		lhs, rhs, ok := strings.Cut(prefix[pos:], "=")
		if !ok {
			continue
		}
		var name string
		switch words := strings.Fields(lhs); {
		case len(words) == 1: // reassignment of a mutable builder
			name = words[0]
		case len(words) == 2 && words[0] == "let":
			name = words[1]
		case len(words) == 3 && words[0] == "let" && words[1] == "mut":
			name = words[2]
		}
		if !isCleanRustIdent(name) || name == "_" {
			continue
		}
		rhs = strings.TrimSpace(rhs)
		stop := skipSpacesAndNewlines(masked, span.end)
		if len(starts) == 2 {
			// A block's final expression is its value. A local shadow
			// of the receiver would make the data flow ambiguous.
			if !strings.HasPrefix(rhs, "{") || !strings.HasPrefix(masked[stop:], "}") {
				continue
			}
			local := pos + strings.IndexByte(prefix[pos:], '{') + 1
			if local > starts[1] || containsWord(prefix[local:starts[1]], name) {
				continue
			}
			rhs = strings.TrimSpace(prefix[starts[1]:])
			stop = skipSpacesAndNewlines(masked, stop+1)
		}
		if !strings.HasPrefix(masked[stop:], ";") {
			continue
		}
		sites[i] = binding{start, stop + 1, name, rhs}
	}
	for i, site := range sites {
		if site.name == "" {
			continue
		}
		for j := i + 1; j < len(sites); j++ {
			next := sites[j]
			if next.start != sites[j-1].end || next.name != site.name || next.receiver != site.name {
				break
			}
			a, b := handlers[i].target, handlers[j].target
			if a.unknown || b.unknown {
				break
			}
			if a.overlaps(b) {
				expr := "cfg(not(all(" + strings.Join(b.predicates, ",") + ")))"
				handlers[i].target = a.restrict([]rustAttr{{content: expr}})
			}
		}
	}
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
	if path := h.scope.importedPath(macro); path != "tauri::generate_handler" && path != "crate::tauri::generate_handler" {
		return nil, false
	}
	body = strings.TrimSpace(body)
	if !matchesOuterDelim(body, '[', ']') && !matchesOuterDelim(body, '(', ')') && !matchesOuterDelim(body, '{', '}') {
		return nil, false
	}
	var paths []registeredPath
	contents := handlerPluginAttr.ReplaceAllString(body[1:len(body)-1], "")
	for _, part := range splitTopLevel(contents, ',') {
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
	h.scope = h.scope.withImports(h.imports)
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
	// A complete Tauri builder without invoke_handler exposes no app
	// commands. Keep discovery for fragments that omit the entry point.
	if len(raw.handlers) == 0 && !hasAppBuilder(raw.modules) {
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
	pluginBindings := make(map[*rawRustCommand][]*rawRustCommand)
	hasPlugins := slices.ContainsFunc(raw.handlers, func(h invokeHandler) bool { return h.plugin != nil }) ||
		slices.ContainsFunc(raw.commands, func(c rawRustCommand) bool { return c.scope.dependency != nil })
	// Falling back to every annotated function when a plugin is present
	// could publish that plugin's commands under unqualified names.
	// Resolve each namespace independently. A computed application
	// handler cannot change an explicitly installed plugin's bindings.
	unresolved := map[*sourcePlugin]bool{}
handlers:
	for i, h := range raw.handlers {
		// A disabled module need not contain a resolvable handler.
		if h.target.guard != "" && !h.target.overlaps(h.target) {
			continue
		}
		if h.plugin != nil && !h.plugin.registered {
			continue
		}
		for _, prev := range raw.handlers[:i] {
			if prev.plugin == h.plugin && h.target.overlaps(prev.target) {
				warn("multiple registrations on the same target")
				if !hasPlugins {
					return
				}
				unresolved[h.plugin] = true
				continue handlers
			}
		}
		resolved, err := h.resolve(symbols)
		if err != nil {
			warn(err.Error())
			if !hasPlugins {
				return
			}
			unresolved[h.plugin] = true
			continue
		}
		copies := make(map[*rawRustCommand]*rawRustCommand)
		for _, arm := range resolved {
			c := arm.command
			if h.plugin != nil {
				if copies[c] == nil {
					copy := *c
					copy.cmd.plugin = h.plugin
					copy.cmd.Name = "plugin:" + h.plugin.name + "|" + c.cmd.Name
					copies[c] = &copy
					pluginBindings[c] = append(pluginBindings[c], &copy)
				}
				c = copies[c]
				arm.command = c
			}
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
		if unresolved[arms[0].command.cmd.plugin] {
			continue
		}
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
		for _, pc := range pluginBindings[c] {
			if guard, ok := registered[pc]; ok {
				pc.cmd.platform = guard
				selected = append(selected, *pc)
			}
		}
		if guard, ok := registered[c]; ok {
			c.cmd.platform = guard
			selected = append(selected, *c)
		} else if unresolved[nil] || len(pluginBindings[c]) != 0 || c.scope.dependency != nil {
			continue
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
		for _, expr := range cfgPredicates(attr.content) {
			t = t.when(expr)
		}
	}
	return t
}

func (t commandTarget) when(expr string) commandTarget {
	guard, known := t.features.cfgExpr(expr, true)
	if !known {
		t.unknown = true
		return t
	}
	if guard != "true" {
		t.guard = bothTargets(t.guard, guard)
		t.predicates = append(slices.Clip(t.predicates), expr)
	}
	return t
}

var cfgIf = regexp.MustCompile(`\bif\b`)

// Translate a static Rust boolean expression back into cfg predicates so
// feature selection, target matching and code generation share one evaluator.
// Group && terms before || and reject partial dynamic expressions.
func cfgCondition(src string, pos int) (string, int) {
	var anyOf, allOf []string
	for {
		pos = skipSpacesAndNewlines(src, pos)
		negate := false
		for pos < len(src) && src[pos] == '!' {
			negate = !negate
			pos = skipSpacesAndNewlines(src, pos+1)
		}
		expr, next := cfgOperand(src, pos)
		if expr == "" {
			return "", pos
		}
		pos = next
		if negate {
			expr = "not(" + expr + ")"
		}
		allOf = append(allOf, expr)
		pos = skipSpacesAndNewlines(src, pos)
		if strings.HasPrefix(src[pos:], "&&") {
			pos += 2
			continue
		}
		anyOf = append(anyOf, cfgGroup("all", allOf))
		if !strings.HasPrefix(src[pos:], "||") {
			return cfgGroup("any", anyOf), pos
		}
		allOf = allOf[:0]
		pos += 2
	}
}

func cfgOperand(src string, pos int) (string, int) {
	if pos < len(src) && src[pos] == '(' {
		expr, end := cfgCondition(src, pos+1)
		if end < len(src) && src[end] == ')' {
			return expr, end + 1
		}
		return "", pos
	}
	word, end := readIdent(src, pos)
	switch word {
	case "true", "false":
		return word, end
	case "cfg":
		bang := skipSpacesAndNewlines(src, end)
		if bang >= len(src) || src[bang] != '!' {
			break
		}
		open := skipSpacesAndNewlines(src, bang+1)
		if open >= len(src) {
			break
		}
		i := strings.IndexByte("([{", src[open])
		if i < 0 {
			break
		}
		closeCh := ")]}"[i]
		stop, _ := matchBalanced(src, open, src[open], closeCh)
		if src[stop-1] == closeCh {
			return strings.TrimSpace(src[open+1 : stop-1]), stop
		}
	}
	return "", pos
}

func cfgGroup(op string, terms []string) string {
	if len(terms) == 1 {
		return terms[0]
	}
	return op + "(" + strings.Join(terms, ",") + ")"
}

// cfg! in an if expression selects between registrations even though
// both branches compile. Only apply predicates for whole conditions and
// blocks that enclose the call. Keep earlier false tests for else if.
func (target commandTarget) inCfgBranches(body, prefix string) commandTarget {
	var alternatives map[int]string
	for _, match := range cfgIf.FindAllStringIndex(prefix, -1) {
		expr, open := cfgCondition(body[:len(prefix)], match[1])
		if expr == "" || open >= len(prefix) || prefix[open] != '{' {
			continue
		}
		condition := func(current string) string {
			if previous := alternatives[match[0]]; previous != "" {
				return "all(" + previous + "," + current + ")"
			}
			return current
		}
		closeAt, _ := matchBalanced(body, open, '{', '}')
		if closeAt > len(prefix) {
			target = target.when(condition(expr))
			continue
		}
		word, next := readIdent(prefix, skipSpacesAndNewlines(prefix, closeAt))
		if word != "else" {
			continue
		}
		next = skipSpacesAndNewlines(prefix, next)
		if next >= len(prefix) {
			continue
		}
		other := condition("not(" + expr + ")")
		if prefix[next] == '{' {
			if stop, _ := matchBalanced(body, next, '{', '}'); stop > len(prefix) {
				target = target.when(other)
			}
		} else if word, _ := readIdent(prefix, next); word == "if" {
			if alternatives == nil {
				alternatives = map[int]string{}
			}
			alternatives[next] = other
		}
	}
	return target
}

// Only attributes of the registration's statement and enclosing blocks
// apply. In particular, a previous cfg-gated let binding or a sibling
// block must not disable the following call. Literals are blanked in
// prefix so their braces and semicolons do not affect nesting.
func registrationStarts(prefix string) []int {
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
	return starts
}

func (target commandTarget) atRegistration(body, prefix string) commandTarget {
	target = target.inCfgBranches(body, prefix)
	for _, start := range registrationStarts(prefix) {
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

func (t commandTarget) active(target cargoTarget, development bool) bool {
	target.debugAssertions = t.features.assertionsEnabled(development)
	for _, p := range t.predicates {
		if !target.evalCfg(p, true, t.features.flags[target.platform]) {
			return false
		}
	}
	return true
}

func (t commandTarget) overlaps(other commandTarget) bool {
	for _, platform := range tauriPlatforms {
		for _, arch := range cargoArchs(platform) {
			for _, development := range []bool{false, true} {
				target := cargoTarget{platform: platform, arch: arch}
				if t.active(target, development) && other.active(target, development) {
					return true
				}
			}
		}
	}
	return false
}

// Only desktop hosts use generated desktop setup. Select an entry guarded
// by cfg(desktop) even when the project has another main for mobile. An
// unknown predicate or a per-platform branch still needs a manual port.
func (t commandTarget) onDesktop() (anyTarget, allTargets bool) {
	if t.unknown {
		return true, false
	}
	if t.guard == "" {
		return true, true
	}
	allTargets = true
	for _, platform := range tauriPlatforms {
		if platform == "ios" || platform == "android" {
			continue
		}
		for _, arch := range cargoArchs(platform) {
			for _, development := range []bool{false, true} {
				if t.active(cargoTarget{platform: platform, arch: arch}, development) {
					anyTarget = true
				} else {
					allTargets = false
				}
			}
		}
	}
	return
}

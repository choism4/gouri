package migrate

import (
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"
)

// A step acts on a window, menu, tray or listener. Conditional window
// lookups and creations have separate success and failure steps.
type setupStep struct {
	plugin            setupRegistration
	native            string
	nativeGet         bool
	nativeView        bool
	openedURLs        bool
	storeCall         string
	storeRead         string
	managed           string
	id                int
	optional, discard bool
	present, absent   []*setupStep
	tray              *setupTray
	menu              *menuNode
	menuAction        string
	menuHandler       string
	statement         string
	trayHandler       string
	build             *setupWindow
	label             string
	handle            string
	call              string
	guard             string
	guardSetup        string
	fileRead          fsBinding
	cliValue          string
	windowConfig      string
	loop              string
}

// Referencing a binding requires its lookup or creation to keep the handle.
func (s *setupStep) use() string {
	s.handle = "window" + strconv.Itoa(s.id)
	return s.handle
}

var (
	setupIfLet  = regexp.MustCompile(`^if\s+let\s+(Some|Ok)\s*\(\s*([a-zA-Z_]\w*)\s*\)\s*=\s*`)
	setupElse   = regexp.MustCompile(`^\s*else\b`)
	setupOK     = regexp.MustCompile(`^\s*\.\s*ok\s*\(\s*\)`)
	setupLet    = regexp.MustCompile(`^let\s+(?:mut\s+)?([a-zA-Z_]\w*)\s*=\s*`)
	setupClone  = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*clone\s*\(\s*\)$`)
	setupLookup = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*(?:handle\s*\(\s*\)\s*\.\s*)?get_webview_window\s*\(`)
)

// A Rust binding is local to its block. A reference from a nested block must
// still cause the original lookup or creation to keep its handle in Go.
type setupParser struct {
	plugins         map[string]setupRegistration
	stores          map[string]string
	storeValues     map[string]string
	arcVars         map[string]string
	fsVars          map[string]fsBinding
	cliVars         map[string]string
	configVars      map[string]setupConfigBinding
	configLoopDepth int
	fsWindows       map[string]*setupStep
	*pluginBuilder
	app  string
	next int
}

func (b pluginBuilder) setupWindowCalls(body string, fn pluginFunction, outer map[string]string) []*setupStep {
	var app, rest string
	plugins := fn.setupPlugins
	if cb := fn.callback; cb != nil {
		b.scope, b.file = cb.scope, cb.fn.file
		plugins = cb.fn.setupPlugins
		app, rest = cb.app, cb.fn.body[cb.open+1:]
	} else {
		prefix := setupClosure.FindStringSubmatch(body)
		if prefix == nil {
			return nil
		}
		app, rest = prefix[1], body[len(prefix[0]):]
	}
	end := setupReturn.FindStringIndex(rest)
	if end == nil {
		return nil
	}
	p := setupParser{pluginBuilder: &b, app: app, plugins: plugins}
	masked := maskRustLiterals(rest[:end[0]])
	if manageCall.MatchString(masked) {
		p.arcVars = map[string]string{}
		if fn.callback == nil && len(outer) > 0 {
			p.arcVars = maps.Clone(outer)
			delete(p.arcVars, app)
		}
	}
	if fsSetupCall.MatchString(masked) || b.hasDialog && dialogSetupCall.MatchString(masked) {
		p.fsVars = map[string]fsBinding{}
	}
	steps, ok := p.block(rest[:end[0]], map[string]*setupStep{})
	if !ok {
		return nil
	}
	return steps
}

// Accept only a lookup on the current application, not an arbitrary Option.
func (p *setupParser) lookup(expr string) (label string, end int) {
	m := setupLookup.FindStringSubmatch(expr)
	if m == nil || m[1] != p.app {
		return "", 0
	}
	open := len(m[0]) - 1
	end, _ = matchBalanced(expr, open, '(', ')')
	if end <= open+1 || expr[end-1] != ')' {
		return "", 0
	}
	return p.label(strings.TrimSuffix(strings.TrimSpace(expr[open+1:end-1]), ",")), end
}

// A lookup returns Option. A build returns Result, which can be converted
// to Option by .ok(). Do not strip ? from a preceding from_config call.
func (p *setupParser) condition(expr, kind string, step *setupStep, bindings map[string]*setupStep, pending *localBuilder) int {
	if pending == nil && p.hasCLI && kind == "Ok" {
		if end := p.cliGuard(expr, step); end != 0 {
			return end
		}
	}
	if pending == nil && p.fsVars != nil && kind == "Ok" {
		if read, end := p.fsRead(expr, step.id); end != 0 {
			step.guardSetup = read.code()
			step.guard = read.errName() + "==nil"
			step.fileRead = read.binding
			return end
		}
	}
	if p.hasStore && pending == nil {
		if kind == "Some" {
			if end := p.readStoreValue(expr, step); end != 0 {
				return end
			}
		}
		if call, end := p.storeCall(expr, kind); end != 0 {
			step.storeCall = call
			return end
		}
	}
	if kind == "Some" && pending == nil {
		if index, end := p.windowSelection(expr); end != 0 {
			if method, arg, stop := setupNextMethod(expr, end); method == "cloned" && arg == "" {
				end = stop
			}
			step.windowConfig, step.guardSetup, step.guard = windowSelectionGuard(index, step.id)
			return end
		}
		if p.deepLinks {
			if m := deepLinkCurrent.FindStringSubmatch(expr); m != nil && m[1] == p.app {
				end, ok := consumeBuilderResult(expr, len(m[0]))
				if !ok {
					return 0
				}
				step.openedURLs = true
				return end
			}
		}
		if label, end := p.lookup(expr); label != "" {
			step.label = label
			return end
		}
	}
	w, end := p.creation(expr, bindings, pending, nil, nil)
	if w == nil || end < 0 {
		return 0
	}
	if kind == "Some" {
		suffix := setupOK.FindStringIndex(expr[end:])
		if suffix == nil {
			return 0
		}
		end += suffix[1]
	}
	step.build = w
	return end
}

// A cfg block can edit an outer builder only by assigning it back to
// the same variable. A let binding inside the block would be local.
func (p *setupParser) builderBlock(body, condition string, bindings map[string]*setupStep, pending *localBuilder) bool {
	first := len(pending.window.edits)
	for _, stmt := range splitTopLevel(body, ';') {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		lhs, expr, ok := strings.Cut(stmt, "=")
		if !ok || strings.TrimSpace(lhs) != pending.name {
			return false
		}
		if w, end := p.creation(strings.TrimSpace(expr), bindings, pending, nil, nil); w == nil || end >= 0 {
			return false
		}
	}
	pending.window.guardEdits(first, condition)
	return true
}

func (w *setupWindow) guardEdits(first int, condition string) {
	for i := first; i < len(w.edits); i++ {
		w.edits[i].condition = condition
	}
}

// Rust array repeats such as [0; 16] contain a semicolon inside a call.
// The caller masks strings and character literals before looking for the end.
func setupTerminator(masked string) int {
	depth := 0
	for i, ch := range masked {
		switch ch {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return -1
			}
		case ';':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func (p *setupParser) block(body string, bindings map[string]*setupStep) ([]*setupStep, bool) {
	body = strings.TrimSpace(body)
	if p.configVars != nil || strings.Contains(body, "windows") {
		parent := p.configVars
		p.configVars = maps.Clone(parent)
		if p.configVars == nil {
			p.configVars = make(map[string]setupConfigBinding)
		}
		defer func() { p.configVars = parent }()
	}
	if p.hasCLI {
		parent := p.cliVars
		p.cliVars = maps.Clone(parent)
		if p.cliVars == nil {
			p.cliVars = map[string]string{}
		}
		defer func() { p.cliVars = parent }()
	}
	if p.hasShortcuts {
		parent := p.shortcutLocals
		p.shortcutLocals = maps.Clone(parent)
		if p.shortcutLocals == nil {
			p.shortcutLocals = map[string]shortcutBinding{}
		}
		defer func() { p.shortcutLocals = parent }()
	}
	if p.arcVars != nil {
		parent := p.arcVars
		p.arcVars = maps.Clone(parent)
		defer func() { p.arcVars = parent }()
	}
	if p.fsVars != nil {
		parent, windows := p.fsVars, p.fsWindows
		p.fsVars, p.fsWindows = maps.Clone(parent), bindings
		defer func() { p.fsVars, p.fsWindows = parent, windows }()
	}
	if p.hasStore {
		parent := p.stores
		if parent == nil {
			p.stores = map[string]string{}
		} else {
			p.stores = maps.Clone(parent)
		}
		defer func() { p.stores = parent }()
	}
	masked := maskRustLiterals(body)
	// A block import is visible before its declaration. Restore the parent
	// imports when leaving an if-let or platform-specific block.
	if strings.Contains(masked, "use") {
		parent := p.pluginBuilder
		local := *parent
		local.scope = parent.scope.withImports(scanBlockImports("{" + masked + "}").at(1))
		p.pluginBuilder = &local
		defer func() { p.pluginBuilder = parent }()
	}
	var steps []*setupStep
	var pending *localBuilder
	native := childSetup{p, map[string]*setupStep{}, map[string]string{}}
	menus := menuParser{pluginBuilder: p.pluginBuilder, app: p.app, locals: map[string]*menuNode{}}
	// Both types of window own a menu. A standalone webview never
	// provides one, even when it shares a label with a window.
	eventHandle := func(name string) *setupStep { return native.eventHandle(name, bindings) }
	menuWindow := func(name string) *setupStep {
		target := eventHandle(name)
		if target != nil && target.nativeView {
			return nil
		}
		return target
	}
	for pos := 0; ; {
		pos = skipSpacesAndNewlines(body, pos)
		if pos == len(body) {
			return steps, pending == nil && len(menus.locals) == 0 && len(native.builders) == 0
		}
		p.next++
		step := &setupStep{id: p.next}
		condition, rest, ok := p.scope.commandTarget.features.builderCondition(body[pos:])
		if !ok || rest == "" {
			return nil, false
		}
		// Do not move menu construction across a conditional boundary.
		if len(menus.locals) > 0 && condition != "" {
			return nil, false
		}
		// Both body and rest are trimmed at the end.
		pos = len(body) - len(rest)
		if condition != "" && rest[0] == '{' {
			end, _ := matchBalanced(body, pos, '{', '}')
			if end <= pos+1 || body[end-1] != '}' {
				return nil, false
			}
			inner := body[pos+1 : end-1]
			pos = end
			if pending != nil {
				if !p.builderBlock(inner, condition, bindings, pending) {
					return nil, false
				}
				continue
			}
			step.guard = condition
			step.present, ok = p.block(inner, maps.Clone(bindings))
			if !ok {
				return nil, false
			}
			steps = append(steps, step)
			continue
		}
		if keyword, _ := readIdent(body, pos); keyword == "for" {
			if pending != nil || len(menus.locals) > 0 || len(native.builders) > 0 {
				return nil, false
			}
			blocked := func(name string) bool {
				return name == p.app || p.configVars[name].index != "" || eventHandle(name) != nil || p.storeBinding(name) || p.hasShortcutBinding(name) || p.arcVars[name] != "" || p.fsVars[name].kind != "" || p.cliVars[name] != ""
			}
			n := p.configuredLoop(body[pos:], step, maps.Clone(bindings), blocked)
			if n == 0 {
				return nil, false
			}
			pos += n
			if condition != "" {
				step = &setupStep{guard: condition, present: []*setupStep{step}}
			}
			steps = append(steps, step)
			continue
		}
		if keyword, start := readIdent(body, pos); keyword == "if" {
			if len(menus.locals) > 0 || condition != "" && pending != nil {
				return nil, false
			}
			child := maps.Clone(bindings)
			var name string
			guard := setupIfLet.FindStringSubmatch(body[pos:])
			var configCopy strings.Builder
			mutable := false
			if guard == nil {
				guard = optionalConfig.FindStringSubmatch(body[pos:])
				mutable = guard != nil
			}
			if guard != nil {
				name = guard[2]
				pos += len(guard[0])
				n := p.condition(body[pos:], guard[1], step, bindings, pending)
				pending = nil
				if mutable && step.windowConfig == "" {
					return nil, false
				}
				if name == p.app || p.hasShortcutBinding(name) || p.arcVars[name] != "" || p.storeBinding(name) || p.fsVars[name].kind != "" || p.cliVars[name] != "" || p.configVars[name].index != "" || n == 0 {
					return nil, false
				}
				pos += n
				step.optional = true
				if name != "_" {
					if (step.storeCall != "" || step.storeRead != "" || step.fileRead.kind != "" || step.cliValue != "" || step.windowConfig != "") && eventHandle(name) != nil {
						return nil, false
					}
					switch {
					case step.windowConfig != "":
						ref := setupConfigBinding{index: step.windowConfig}
						if mutable {
							ref = ref.copyTo(&configCopy, step.id)
						}
						p.configVars[name] = ref
					case step.cliValue != "":
						p.cliVars[name] = step.cliValue
					case step.fileRead.kind != "":
						p.fsVars[name] = step.fileRead
					case step.storeCall != "":
						p.stores[name] = "store" + strconv.Itoa(step.id)
					case step.storeRead != "":
						if p.storeValues == nil {
							p.storeValues = map[string]string{}
						}
						p.storeValues[name] = step.storeValueName()
					default:
						child[name] = step
					}
				}
			} else {
				open := strings.IndexByte(masked[start:], '{')
				if pending != nil || open < 0 {
					return nil, false
				}
				expr := body[start : start+open]
				if p.configVars != nil {
					step.guard = p.configCondition(expr)
				}
				if step.guard == "" && !(p.storeCondition(expr, step) || p.fsCondition(expr, step) || p.shortcutCondition(expr, step) || p.cliCondition(expr, step)) {
					return nil, false
				}
				pos = start + open
			}
			step.present, pos, ok = p.braced(body, pos, child)
			if step.windowConfig != "" {
				if configCopy.Len() > 0 {
					step.present = append([]*setupStep{{statement: configCopy.String()}}, step.present...)
				}
				delete(p.configVars, name)
			}
			if step.cliValue != "" {
				delete(p.cliVars, name)
			}
			if step.fileRead.kind != "" {
				delete(p.fsVars, name)
			}
			if step.storeCall != "" {
				delete(p.stores, name)
			}
			if step.storeRead != "" && name != "" {
				delete(p.storeValues, name)
			}
			// A Vec<Url> cannot also be used as a window handle.
			if !ok || step.openedURLs && step.handle != "" {
				return nil, false
			}
			if otherwise := setupElse.FindStringIndex(body[pos:]); otherwise != nil {
				step.absent, pos, ok = p.braced(body, pos+otherwise[1], maps.Clone(bindings))
				if !ok {
					return nil, false
				}
			}
			if condition != "" {
				step = &setupStep{guard: condition, present: []*setupStep{step}}
			}
			steps = append(steps, step)
			continue
		}
		n := setupTerminator(masked[pos:])
		if n < 0 {
			return nil, false
		}
		stmt := strings.TrimSpace(body[pos : pos+n])
		pos += n + 1
		if id, _ := readIdent(stmt, 0); id == "use" && condition == "" {
			continue
		}
		if stmt == "" {
			continue
		}
		if condition != "" && pending == nil {
			// A conditional declaration can shadow a binding in the outer
			// scope. Only a statement without an escaping binding is safe.
			if decl := setupLet.FindStringSubmatch(stmt); decl != nil && decl[1] != "_" {
				return nil, false
			}
			step.guard = condition
			step.present, ok = p.block(stmt+";", maps.Clone(bindings))
			if !ok {
				return nil, false
			}
			steps = append(steps, step)
			continue
		}
		if p.configLoopDepth > 0 && stmt == "continue" && pending == nil && len(menus.locals) == 0 && len(native.builders) == 0 {
			step.statement = "continue\n"
			steps = append(steps, step)
			continue
		}
		if decl := setupLet.FindStringSubmatch(stmt); decl != nil && decl[1] != "_" && (p.arcVars != nil || p.hasShortcuts || p.hasCLI || p.configVars != nil) {
			name, value := decl[1], stmt[len(decl[0]):]
			if p.arcVars[name] != "" || p.hasShortcutBinding(name) || p.cliVars[name] != "" || p.configVars[name].index != "" {
				return nil, false
			}
			if pending == nil && len(menus.locals) == 0 {
				conflicts := func() bool {
					return name == p.app || p.storeBinding(name) || p.fsVars[name].kind != "" || eventHandle(name) != nil || native.builders[name] != ""
				}
				if p.configVars != nil {
					if selected := p.configSource(value); selected.index != "" {
						if conflicts() {
							return nil, false
						}
						var code strings.Builder
						if selected.local == "" {
							selected.index = checkedWindowIndex(&code, selected.index, step.id)
						}
						if mutableConfig.MatchString(stmt) || selected.local != "" && !strings.HasPrefix(value, "&") {
							selected = selected.copyTo(&code, step.id)
						}
						p.configVars[name] = selected
						step.statement = code.String()
						if step.statement != "" {
							steps = append(steps, step)
						}
						continue
					}
				}
				if p.hasCLI {
					if binding := p.cliBinding(value, step); binding != "" {
						if conflicts() {
							return nil, false
						}
						p.cliVars[name] = binding
						steps = append(steps, step)
						continue
					}
				}
				if p.hasShortcuts {
					if binding, ok := p.shortcutBinding(value); ok {
						if conflicts() {
							return nil, false
						}
						p.shortcutLocals[name] = binding
						continue
					}
				}
				if p.arcVars != nil {
					if expr := p.arcBinding(value); expr != "" {
						if conflicts() {
							return nil, false
						}
						step.statement = p.defineArc(name, "sharedState", step.id, expr)
						steps = append(steps, step)
						continue
					}
				}
			}
		}
		if p.configVars != nil && pending == nil && len(menus.locals) == 0 {
			if code, handled := p.configEdit(stmt); handled {
				if code == "" {
					return nil, false
				}
				step.statement = code
				steps = append(steps, step)
				continue
			}
		}
		if p.fsVars != nil {
			if decl := setupLet.FindStringSubmatch(stmt); decl != nil && p.fsVars[decl[1]].kind != "" {
				return nil, false
			}
			if pending == nil && len(menus.locals) == 0 {
				if code, ok := p.fsStatement(stmt, step.id); ok {
					if decl := setupLet.FindStringSubmatch(stmt); decl != nil && decl[1] != "_" && (eventHandle(decl[1]) != nil || p.storeBinding(decl[1])) {
						return nil, false
					}
					step.statement = code
					if code != "" {
						steps = append(steps, step)
					}
					continue
				}
			}
		}
		if p.hasStore {
			if m := setupLet.FindStringSubmatch(stmt); m != nil && (p.storeBinding(m[1]) || m[1] != "_" && eventHandle(m[1]) != nil && storeSetupCall.MatchString(stmt)) {
				return nil, false
			}
			if pending == nil && len(menus.locals) == 0 {
				if code := p.storeStatement(stmt, step.id); code != "" {
					step.statement = code
					steps = append(steps, step)
					continue
				}
			}
		}
		if pending == nil && len(menus.locals) == 0 {
			if p.hasDialog {
				if code := p.dialogStatement(stmt, eventHandle); code != "" {
					step.statement = code
					steps = append(steps, step)
					continue
				}
			}
			if p.hasWindowState {
				if code := p.saveStateStatement(stmt); code != "" {
					step.statement = code
					steps = append(steps, step)
					continue
				}
			}
			if code := p.shortcutStatement(stmt); code != "" {
				step.statement = code
				steps = append(steps, step)
				continue
			}
			if code := p.appControl(stmt); code != "" {
				step.statement = code
				steps = append(steps, step)
				continue
			}
			if code := p.setupEmission(stmt, bindings); code != "" {
				step.statement = code
				steps = append(steps, step)
				continue
			}
			if code := p.changeScheme(stmt); code != "" {
				step.statement = code
				steps = append(steps, step)
				continue
			}
			if p.pluginConfig == nil && p.pluginStatement(stmt, step) {
				steps = append(steps, step)
				continue
			}
			if value := p.managedStatement(stmt, step); value != "" {
				step.managed = value
				steps = append(steps, step)
				continue
			}
			if code, n := menus.nativeListener(stmt, body[pos:], masked[pos:], eventHandle); code != "" {
				step.statement = code
				steps = append(steps, step)
				pos += n
				continue
			}
		}
		if pending == nil {
			if tray := menus.tray(stmt, bindings); tray != nil {
				step.tray = tray
				steps = append(steps, step)
				clear(menus.locals)
				continue
			}
			if menus.changeMenu(stmt, menuWindow, step) {
				steps = append(steps, step)
				clear(menus.locals)
				continue
			}
			if menus.declare(stmt) {
				if m := setupLet.FindStringSubmatch(stmt); m != nil {
					delete(bindings, m[1])
				}
				continue
			}
			if len(menus.locals) > 0 {
				// The only other consumer of a complete tree is the
				// immediately following window constructor.
				rest := stmt
				if decl := setupLet.FindStringIndex(rest); decl != nil {
					rest = rest[decl[1]:]
				}
				if !setupConstructor.MatchString(rest) {
					return nil, false
				}
			}
			if handler := menus.setupTrayListener(stmt); handler != "" {
				step.trayHandler = handler
				steps = append(steps, step)
				continue
			}
			if handler, window := menus.setupListener(stmt, menuWindow); handler != "" {
				if window != nil {
					step.handle = window.use()
				}
				step.menuHandler = handler
				steps = append(steps, step)
				continue
			}
		}
		var popup *popupContext
		if pending == nil && len(menus.locals) == 0 {
			var consumed int
			popup, stmt, consumed = p.popupCapture(stmt, body[pos:], masked[pos:], eventHandle)
			pos += consumed
		}
		binding := ""
		reassigned := false
		if decl := setupLet.FindStringSubmatch(stmt); decl != nil {
			binding = decl[1]
			if binding == p.app {
				return nil, false
			}
			stmt = stmt[len(decl[0]):]
		} else if pending != nil {
			if name, expr, ok := strings.Cut(stmt, "="); ok && strings.TrimSpace(name) == pending.name {
				binding, stmt = pending.name, strings.TrimSpace(expr)
				reassigned = true
			}
		}

		if pending == nil {
			if (binding == "" || binding == "_") && len(menus.locals) == 0 {
				if code, handled := native.eventRegistration(stmt, bindings); handled {
					if code == "" {
						return nil, false
					}
					step.statement = code
					steps = append(steps, step)
					continue
				}
			}
			if handled, ok := native.statement(step, binding, stmt, &menus, popup); handled {
				if !ok || len(menus.locals) != 0 || popup != nil && !popup.used {
					return nil, false
				}
				delete(bindings, binding)
				if step.native != "" || step.call != "" || step.statement != "" {
					steps = append(steps, step)
				}
				continue
			}
		}
		delete(native.handles, binding)
		// Cloning a WebviewWindow retains the same dispatcher. A later
		// shadowing binding must not redirect an already registered listener.
		if pending == nil && binding != "" && binding != "_" {
			if alias := setupClone.FindStringSubmatch(stmt); alias != nil {
				original := bindings[alias[1]]
				if original == nil {
					return nil, false
				}
				bindings[binding] = original
				continue
			}
		}

		var receiver *setupStep
		var tail string
		if label, end := p.lookup(stmt); pending == nil && label != "" {
			next, ok := consumeBuilderResult(stmt, end)
			if !ok || !strings.HasPrefix(strings.TrimSpace(stmt[end:]), ".") {
				return nil, false
			}
			step.label = label
			steps = append(steps, step)
			receiver = step
			tail = strings.TrimSpace(stmt[next:])
		} else if pending != nil || setupConstructor.MatchString(stmt) {
			var first int
			if condition != "" {
				if binding != pending.name || reassigned {
					return nil, false
				}
				first = len(pending.window.edits)
			}
			w, end := p.creation(stmt, bindings, pending, &menus, popup)
			if popup != nil && !popup.used {
				return nil, false
			}
			if w == nil || len(menus.locals) != 0 || condition != "" && end >= 0 {
				return nil, false
			}
			if end < 0 {
				if binding == "" || binding == "_" {
					return nil, false
				}
				if condition != "" {
					w.guardEdits(first, condition)
				}
				delete(bindings, binding)
				pending = &localBuilder{name: binding, window: w}
				continue
			}
			if reassigned {
				return nil, false
			}
			pending = nil
			// build()?.show() has two independent results. The build must
			// succeed even when the caller discards the action's result.
			var ok bool
			tail, w.discard, ok = setupResult(stmt, end)
			if !ok || w.discard && binding != "" && binding != "_" {
				return nil, false
			}
			receiver = step
			step.build = w
			steps = append(steps, step)
		} else {
			name, stop := readIdent(stmt, 0)
			receiver = bindings[name]
			tail = strings.TrimSpace(stmt[stop:])
			if receiver == nil || tail == "" {
				return nil, false
			}
		}
		if tail != "" {
			if binding == "" || binding == "_" {
				if code := p.positionerAction(tail, receiver); code != "" {
					steps = append(steps, &setupStep{statement: code})
					continue
				}
				if p.hasWindowState {
					if code := p.windowStateAction(tail, receiver); code != "" {
						steps = append(steps, &setupStep{statement: code})
						continue
					}
				}
			}
			method, discard := p.fileTitle(tail)
			if method == "" {
				method, discard = p.windowAction(tail, bindings, p.app)
			}
			if (binding != "" && binding != "_") || method == "" {
				return nil, false
			}
			steps = append(steps, &setupStep{handle: receiver.use(), call: method, discard: discard})
		} else if binding != "" && binding != "_" {
			bindings[binding] = step
		}
	}
}

func (p *setupParser) braced(body string, pos int, bindings map[string]*setupStep) ([]*setupStep, int, bool) {
	open := skipSpacesAndNewlines(body, pos)
	if open >= len(body) || body[open] != '{' {
		return nil, 0, false
	}
	end, _ := matchBalanced(body, open, '{', '}')
	if end <= open+1 || body[end-1] != '}' {
		return nil, 0, false
	}
	steps, ok := p.block(body[open+1:end-1], bindings)
	return steps, end, ok
}

// A bare Result statement and let _ = ... both discard the result.
// A trailing ? or unwrap still runs before a wildcard binding. Only a
// successful build can supply the receiver of a following method call.
func setupResult(expr string, end int) (tail string, discard, ok bool) {
	tail = strings.TrimSpace(expr[end:])
	if m := setupOK.FindStringIndex(tail); tail == "" || m != nil && m[1] == len(tail) {
		return "", true, true
	}
	stop, ok := consumeBuilderResult(expr, end)
	if !ok {
		return "", false, false
	}
	return strings.TrimSpace(expr[stop:]), false, true
}

func (b *pluginBuilder) setupAction(expr string, bindings map[string]*setupStep) (string, bool) {
	return b.windowAction(expr, bindings, "")
}

func (b *pluginBuilder) windowAction(expr string, bindings map[string]*setupStep, app string) (call string, discard bool) {
	match := setupMethod.FindStringSubmatch(expr)
	if match == nil {
		return "", false
	}
	open := len(match[0]) - 1
	end, _ := matchBalanced(expr, open, '(', ')')
	if end <= open+1 || expr[end-1] != ')' {
		return "", false
	}
	tail, discard, ok := setupResult(expr, end)
	if !ok || tail != "" {
		return "", false
	}
	arg := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr[open+1:end-1]), ","))
	switch match[1] {
	case "open_devtools", "close_devtools":
		if strings.TrimSpace(expr[open+1:end-1]) != "" || strings.TrimSpace(expr[end:]) != "" {
			return "", false
		}
		return rustIdentToGoPascal(match[1]) + "()", true
	case "on_window_event":
		if strings.TrimSpace(expr[end:]) != "" {
			return "", false
		}
		handler := b.windowHandler(arg, bindings)
		if handler == "" {
			return "", false
		}
		return "OnWindowEvent(" + handler + ")", true
	case "show", "hide", "center", "set_focus", "maximize", "unmaximize", "minimize", "unminimize",
		"close", "destroy", "reload", "print", "clear_all_browsing_data", "start_dragging", "show_menu", "hide_menu", "remove_menu":
		if arg != "" {
			return "", false
		}
		return rustIdentToGoPascal(match[1]) + "()", discard
	case "set_resizable", "set_enabled", "set_decorations", "set_maximizable", "set_minimizable",
		"set_closable", "set_shadow", "set_always_on_top", "set_always_on_bottom", "set_visible_on_all_workspaces",
		"set_fullscreen", "set_simple_fullscreen", "set_cursor_grab", "set_skip_taskbar", "set_content_protected", "set_focusable", "set_ignore_cursor_events", "set_cursor_visible":
		if val := b.configValue(arg, "bool"); val != "" {
			arg = val
		} else if arg = b.setupLiteral(arg, "bool"); arg == "" {
			return "", false
		}
	case "eval":
		arg = b.script(arg, ".js", ".mjs", ".cjs")
	case "set_title":
		if value := b.configValue(arg, "string"); value != "" {
			arg = value
		} else if value := setupURLValue(arg, bindings, true); value != "" {
			arg = value
		} else {
			arg = b.label(arg)
		}
	case "set_theme":
		arg = b.setupTheme(arg)
	case "set_title_bar_style":
		arg = b.setupTitleBarStyle(arg)
	case "set_background_color":
		switch b.scope.pluginPath(arg) {
		case "None", "Option::None", "std::option::Option::None":
			arg = "nil"
		default:
			value, ok := b.someValue(arg)
			if !ok {
				return "", false
			}
			c := b.setupColor(value)
			if c == nil {
				return "", false
			}
			arg = fmt.Sprintf("&gourirt.WindowColor{R:%s,G:%s,B:%s,A:%s}", c[0], c[1], c[2], c[3])
		}
	case "set_zoom":
		arg = b.setupFloat(arg)
	case "set_size":
		arg = b.setupGeometry(arg, "Size")
	case "set_position", "set_cursor_position":
		arg = b.setupGeometry(arg, "Position")
	case "set_effects":
		switch b.scope.pluginPath(arg) {
		case "None", "Option::None", "std::option::Option::None":
			return "SetEffects(nil)", discard
		}
		if value, ok := b.someValue(arg); ok {
			arg = value
		}
		arg = b.setupEffects(arg)
		if arg != "" {
			arg = "&" + arg
		}
	case "set_icon":
		arg = b.setupIcon(arg, app)
	case "set_overlay_icon":
		switch b.scope.pluginPath(arg) {
		case "None", "Option::None", "std::option::Option::None":
			return "SetOverlayIcon(nil)", discard
		}
		value, ok := b.someValue(arg)
		if !ok {
			return "", false
		}
		arg = b.setupIcon(value, app)
	case "set_cursor_icon":
		arg = b.controlVariant(arg, "CursorIcon")
	case "set_fullscreen_on_monitor":
		arg = b.fullscreenPoint(arg)
	case "set_badge_count":
		arg = b.controlOption(arg, "i64")
	case "set_badge_label":
		arg = b.controlOption(arg, "String")
	case "request_user_attention":
		arg = b.controlOption(arg, "UserAttentionType")
	case "set_size_constraints":
		arg = b.controlRecord(arg, "WindowSizeConstraints")
	case "set_progress_bar":
		arg = b.controlRecord(arg, "ProgressBarState")
	case "navigate":
		arg = b.navigationLiteral(arg)
	case "set_min_size", "set_max_size":
		arg = b.sizeLimit(arg)
	default:
		return "", false
	}
	if arg == "" {
		return "", false
	}
	return rustIdentToGoPascal(match[1]) + "(" + arg + ")", discard
}

// Keep the exact option order. A setting after a cfg block may override
// an earlier one on every platform, including the one that entered it.
func (w *setupWindow) expression(code *strings.Builder, init string, id int) string {
	var expr strings.Builder
	expr.WriteString(init)
	name := "builder" + strconv.Itoa(id)
	decl := ":="
	for i := 0; i < len(w.edits); {
		option := w.edits[i]
		if option.condition == "" {
			expr.WriteString(option.value)
			i++
			continue
		}
		if expr.String() != name {
			fmt.Fprintf(code, "%s%s%s\n", name, decl, expr.String())
		}
		fmt.Fprintf(code, "if %s {\n%s=%s", option.condition, name, name)
		for i < len(w.edits) && w.edits[i].condition == option.condition {
			code.WriteString(w.edits[i].value)
			i++
		}
		code.WriteString("\n}\n")
		decl = "="
		expr.Reset()
		expr.WriteString(name)
	}
	return expr.String()
}

func writeSetupBranches(code *strings.Builder, step *setupStep) {
	writeSetupSteps(code, step.present)
	if len(step.absent) != 0 {
		code.WriteString("}else{\n")
		writeSetupSteps(code, step.absent)
	}
	code.WriteString("}\n")
}

// The inspector methods return unit. Other calls may discard a result.
func writeDiscardedCall(code *strings.Builder, call string) {
	if !strings.HasSuffix(call, ".OpenDevtools()") && !strings.HasSuffix(call, ".CloseDevtools()") {
		code.WriteString("_ = ")
	}
	code.WriteString(call + "\n")
}

func writeSetupSteps(code *strings.Builder, steps []*setupStep) {
	for _, step := range steps {
		if step.loop != "" {
			code.WriteString(step.loop)
			writeSetupSteps(code, step.present)
			code.WriteString("}\n")
			continue
		}
		if step.storeRead != "" {
			fmt.Fprintf(code, "var %s json.RawMessage\nif found,err:=%s;err!=nil{return err}else ", step.storeValueName(), step.storeRead)
		}
		if step.guard != "" {
			code.WriteString(step.guardSetup)
			fmt.Fprintf(code, "if %s {\n", step.guard)
			writeSetupBranches(code, step)
			continue
		}
		if step.plugin.source != nil || step.plugin.crate != "" {
			var factory string
			if step.plugin.crate != "" {
				fmt.Fprintf(code, "if plugin,ok:=setupPlugins[%q];ok{\n", step.plugin.crate)
				factory = "plugin"
			} else {
				factory = step.plugin.source.setupFactory() + "(backend)"
			}
			call := "gourirt.RegisterPlugin(app," + factory + ")"
			if step.discard {
				fmt.Fprintf(code, "_=%s\n", call)
			} else {
				fmt.Fprintf(code, "if err:=%s;err!=nil{return err}\n", call)
			}
			if step.plugin.crate != "" {
				code.WriteString("}\n")
			}
			continue
		}
		if step.storeCall != "" {
			fmt.Fprintf(code, "if store%d,err:=%s;err==nil&&store%d!=nil{\n", step.id, step.storeCall, step.id)
			writeSetupBranches(code, step)
			continue
		}
		if step.openedURLs {
			step.writeOpenedURLs(code)
			continue
		}
		if step.managed != "" {
			code.WriteString(step.statement)
			fmt.Fprintf(code, "gourirt.Manage(app,%s)\n", step.managed)
			continue
		}
		if step.native != "" {
			step.writeNative(code)
			code.WriteString(step.statement)
			continue
		}
		if step.statement != "" {
			code.WriteString(step.statement)
			continue
		}
		if step.tray != nil {
			step.tray.write(code)
			continue
		}
		if step.trayHandler != "" {
			fmt.Fprintf(code, "if err:=gourirt.OnTrayIconEvent(app,%s);err!=nil{return fmt.Errorf(\"register tray event in setup: %%w\",err)}\n", step.trayHandler)
			continue
		}
		if step.menuHandler != "" {
			if step.handle != "" {
				fmt.Fprintf(code, "%s.OnMenuEvent(%s)\n", step.handle, step.menuHandler)
				continue
			}
			fmt.Fprintf(code, "if err:=gourirt.OnMenuEvent(app,%s);err!=nil{return fmt.Errorf(\"register menu event in setup: %%w\",err)}\n", step.menuHandler)
			continue
		}
		if step.menu != nil || step.menuAction != "" {
			step.writeMenu(code)
			continue
		}
		if step.call != "" {
			if step.discard {
				writeDiscardedCall(code, step.handle+"."+step.call)
				continue
			}
			fmt.Fprintf(code, "if err:=%s.%s;err!=nil{return fmt.Errorf(\"update window in setup: %%w\",err)}\n", step.handle, step.call)
			continue
		}
		label := step.label
		if w := step.build; w != nil {
			var init string
			if w.local != "" {
				init = "gourirt.WebviewWindowBuilderFromConfig(app," + w.local + ")"
			} else if w.index != "" {
				index := checkedWindowIndex(code, w.index, step.id)
				init = fmt.Sprintf("gourirt.WebviewWindowBuilderFromConfig(app,cfg.App.Windows[%s])", index)
			} else {
				init = w.constructor
			}
			builder := w.expression(code, init, step.id)
			if step.optional {
				fmt.Fprintf(code, "if created,err:=%s.BuildOptional();err!=nil{return fmt.Errorf(\"configure window in setup: %%w\",err)}else if created!=nil{\n", builder)
				if step.handle != "" {
					fmt.Fprintf(code, "%s,ok:=gourirt.GetWebviewWindow(app,created.ID())\nif !ok{return fmt.Errorf(\"window %%q missing in setup\",created.ID())}\n", step.handle)
				}
				writeSetupBranches(code, step)
				continue
			}
			create := builder + ".Build()"
			if w.discard {
				if w.index != "" || w.fallibleEdits {
					fmt.Fprintf(code, "if _,err:=%s.BuildOptional();err!=nil{return fmt.Errorf(\"configure window in setup: %%w\",err)}\n", builder)
				} else {
					fmt.Fprintf(code, "_, _ = %s\n", create)
				}
				continue
			}
			if step.handle == "" {
				fmt.Fprintf(code, "if _,err:=%s;err!=nil{return fmt.Errorf(\"create window in setup: %%w\",err)}\n", create)
				continue
			}
			fmt.Fprintf(code, "%sCreated,err:=%s\nif err!=nil{return fmt.Errorf(\"create window in setup: %%w\",err)}\n", step.handle, create)
			label = step.handle + "Created.ID()"
		}
		get := "gourirt.GetWebviewWindow(app," + label + ")"
		if step.optional {
			handle := step.handle
			if handle == "" {
				handle = "_"
			}
			fmt.Fprintf(code, "if %s,ok:=%s;ok{\n", handle, get)
			writeSetupBranches(code, step)
		} else if step.handle == "" {
			fmt.Fprintf(code, "if _,ok:=%s;!ok{return fmt.Errorf(\"window %%q missing in setup\",%s)}\n", get, label)
		} else {
			fmt.Fprintf(code, "%s,ok:=%s\nif !ok{return fmt.Errorf(\"window %%q missing in setup\",%s)}\n", step.handle, get, label)
		}
	}
}

func (s desktopSetup) option() string {
	var code strings.Builder
	if s.contextCode.icon != "" {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithDefaultWindowIcon(%s))\n", s.contextCode.icon)
	}
	if s.contextCode.tray != "" {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithTrayIconImage(%s))\n", s.contextCode.tray)
	}
	if s.contextCode.metadata != "" {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithAppMetadata(func(meta *gourirt.AppMetadata){\n%s}))\n", s.contextCode.metadata)
	}
	for _, startup := range s.startupOptions {
		code.WriteString(startup)
	}
	if s.channelHandler != "" {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithChannelInterceptor(%s))\n", s.channelHandler)
	}
	for _, registration := range s.protocols {
		code.WriteString(registration)
	}
	if s.entryState != "" {
		code.WriteString("\n" + s.entryState)
	}
	for _, value := range s.managed {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithState(%s))\n", value)
	}
	code.WriteString(s.menu)
	if s.runHandler != "" {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithRunEvent(%s))\n", s.runHandler)
	}
	if s.appPermission != "" {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithOnPermissionRequest(%s))\n", s.appPermission)
	}
	if s.processTerminate != "" {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithOnWebviewProcessTerminate(%s))\n", s.processTerminate)
	}
	if s.pageLoad != "" {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithOnWebviewPageLoad(%s))\n", s.pageLoad)
	}
	for _, handler := range s.trayEvents {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithOnTrayIconEvent(%s))\n", handler)
	}
	for _, handler := range s.menuEvents {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithOnMenuEvent(%s))\n", handler)
	}
	for _, handler := range s.viewEvents {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithOnWebviewEvent(%s))\n", handler)
	}
	for _, handler := range s.events {
		fmt.Fprintf(&code, "\nopts=append(opts,gourirt.WithOnWindowEvent(%s))\n", handler)
	}
	if len(s.steps) == 0 {
		return code.String()
	}
	code.WriteString(`
 opts=append(opts,gourirt.WithSetup(func(app core.App)error{
`)
	writeSetupSteps(&code, s.steps)
	code.WriteString("return nil\n}))\n")
	return code.String()
}

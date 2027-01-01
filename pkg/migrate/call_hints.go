package migrate

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
)

type tauriReceiver struct {
	kind       string // "app", "Window", "WebviewWindow", "Webview"
	lookupFunc string // non-empty for get_webview_window / get_window / get_webview locals
	labelExpr  string // Go expression for lookup label when lookupFunc != ""
}

func (r tauriReceiver) isWindowLike() bool {
	return r.kind == "Window" || r.kind == "WebviewWindow" || r.kind == "Webview"
}

var (
	reLetAppHandle   = regexp.MustCompile(`\blet\s+(?:mut\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*([A-Za-z_][A-Za-z0-9_]*)\s*\.\s*app_handle\s*\(\s*\)`)
	reLetSetupHandle = regexp.MustCompile(`\blet\s+(?:mut\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*([A-Za-z_][A-Za-z0-9_]*)\s*\.\s*(?:app_)?handle\s*\(\s*\)`)
	reLetGetWindow   = regexp.MustCompile(`(?:let\s+(?:mut\s+)?|if\s+let\s+Some\s*\()\s*([A-Za-z_][A-Za-z0-9_]*)\s*\)?\s*=\s*([A-Za-z_][A-Za-z0-9_]*)\s*\.\s*(get_webview_window|get_window|get_webview)\s*\(([^)]*)\)`)
	reAnyIdentCall   = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*`)
	reHintDefaultArg = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_:]*)\s*::\s*default\s*\(\s*\)$`)
	reHintSpawn      = regexp.MustCompile(`\b(?:(?:std\s*::\s*)?thread|(?:tauri\s*::\s*)?async_runtime)\s*::\s*spawn\s*\(`)
	reLetBeforeVar   = regexp.MustCompile(`\blet\s+(?:mut\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*$`)
	reHintIntLit     = regexp.MustCompile(`^-?[0-9]+$`)
	reBaseDirEnum    = regexp.MustCompile(`^(?:(?:tauri\s*::\s*)?path\s*::\s*)?BaseDirectory\s*::\s*([A-Za-z_][A-Za-z0-9_]*)$`)
)

func collectTauriReceivers(cmd RustCommand, rawBody, masked string) map[string]tauriReceiver {
	recvs := map[string]tauriReceiver{}
	for _, ip := range cmd.InjectedParams {
		switch ip.injectedKind {
		case "AppHandle":
			recvs[ip.RustName] = tauriReceiver{kind: "app"}
		case "Window", "WebviewWindow", "Webview":
			recvs[ip.RustName] = tauriReceiver{kind: ip.injectedKind}
		}
	}
	return collectTauriReceiversFrom(recvs, rawBody, masked, false)
}

func collectTauriReceiversFrom(recvs map[string]tauriReceiver, rawBody, masked string, allowHandleMethod bool) map[string]tauriReceiver {
	if len(recvs) == 0 {
		return recvs
	}
	letHandle := reLetAppHandle
	if allowHandleMethod {
		letHandle = reLetSetupHandle
	}
	// Resolve chained bindings (e.g. let h = window.app_handle(); let w = h.get_webview_window("x")).
	for pass := 0; pass < 3; pass++ {
		changed := false
		for _, m := range letHandle.FindAllStringSubmatch(masked, -1) {
			name, src := m[1], m[2]
			if _, ok := recvs[src]; ok {
				if _, exists := recvs[name]; !exists {
					recvs[name] = tauriReceiver{kind: "app"}
					changed = true
				}
			}
		}
		for _, m := range reLetGetWindow.FindAllStringSubmatchIndex(masked, -1) {
			name := masked[m[2]:m[3]]
			src := masked[m[4]:m[5]]
			method := masked[m[6]:m[7]]
			rawArg := strings.TrimSpace(rawBody[m[8]:m[9]])
			if _, ok := recvs[src]; !ok {
				continue
			}
			if _, exists := recvs[name]; exists {
				continue
			}
			labelExpr := "label"
			if lit, ok := extractRustStringLiteral(rawArg); ok {
				labelExpr = fmt.Sprintf("%q", lit)
			}
			var r tauriReceiver
			switch method {
			case "get_webview_window":
				r = tauriReceiver{kind: "WebviewWindow", lookupFunc: "GetWebviewWindow", labelExpr: labelExpr}
			case "get_window":
				r = tauriReceiver{kind: "Window", lookupFunc: "WindowByLabel", labelExpr: labelExpr}
			case "get_webview":
				r = tauriReceiver{kind: "Webview", lookupFunc: "GetWebview", labelExpr: labelExpr}
			}
			recvs[name] = r
			changed = true
		}
		if !changed {
			break
		}
	}
	return recvs
}

// callReceiver returns the Tauri receiver for a method or UFCS call starting at
// startIdx in masked. If the call is on a non-Tauri receiver (e.g. TcpListener,
// widget, or self.field), ok is false.
func callReceiver(masked string, startIdx, endIdx int, recvs map[string]tauriReceiver) (tauriReceiver, bool) {
	return callReceiverWithOptions(masked, startIdx, endIdx, recvs, false)
}

func callReceiverWithOptions(masked string, startIdx, endIdx int, recvs map[string]tauriReceiver, allowHandleMethod bool) (tauriReceiver, bool) {
	r, _, ok := callReceiverIdent(masked, startIdx, endIdx, recvs, allowHandleMethod)
	return r, ok
}

func callReceiverIdent(masked string, startIdx, endIdx int, recvs map[string]tauriReceiver, allowHandleMethod bool) (tauriReceiver, string, bool) {
	p := startIdx
	for p > 0 && isSpace(masked[p-1]) {
		p--
	}
	if p > 0 && masked[p-1] == '.' {
		p--
		for p > 0 && isSpace(masked[p-1]) {
			p--
		}
		// Handle `<known>.app_handle().listen(...)` (and in setup `<known>.handle().listen(...)`) as a call on the app.
		if p > 0 && masked[p-1] == ')' {
			if strings.HasSuffix(masked[:p], "app_handle()") {
				hp := strings.LastIndex(masked[:p], "app_handle")
				if _, src, ok := callReceiverIdent(masked, hp, p, recvs, allowHandleMethod); ok {
					return tauriReceiver{kind: "app"}, src + ".app_handle()", true
				}
			}
			if allowHandleMethod && strings.HasSuffix(masked[:p], "handle()") {
				hp := strings.LastIndex(masked[:p], "handle")
				if _, src, ok := callReceiverIdent(masked, hp, p, recvs, allowHandleMethod); ok {
					return tauriReceiver{kind: "app"}, src + ".handle()", true
				}
			}
			return tauriReceiver{}, "", false
		}
		idEnd := p
		for p > 0 && isIdentChar(masked[p-1]) {
			p--
		}
		ident := masked[p:idEnd]
		if ident == "" {
			return tauriReceiver{}, "", false
		}
		// Reject dotted field access such as `self.listener.listen()` or `other.db.state()`.
		q := p
		for q > 0 && isSpace(masked[q-1]) {
			q--
		}
		if q > 0 && masked[q-1] == '.' {
			return tauriReceiver{}, "", false
		}
		r, ok := recvs[ident]
		return r, ident, ok
	}
	// Support UFCS calls like `Emitter::emit(&app, ...)` or `ShellExt::shell(&app).sidecar(...)`.
	if p >= 2 && masked[p-2:p] == "::" {
		if endIdx <= len(masked) {
			openIdx := strings.IndexByte(masked[startIdx:endIdx], '(')
			if openIdx >= 0 {
				argStart := startIdx + openIdx + 1
				closeIdx := strings.IndexAny(masked[argStart:], ",)")
				if closeIdx >= 0 {
					first := strings.TrimSpace(masked[argStart : argStart+closeIdx])
					first = strings.TrimSpace(strings.TrimPrefix(first, "&"))
					first = strings.TrimSpace(strings.TrimPrefix(first, "mut "))
					r, ok := recvs[first]
					return r, first, ok
				}
			}
		}
	}
	return tauriReceiver{}, "", false
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isKnownPathDirMethod(goMethod string) bool {
	switch goMethod {
	case "AudioDir", "CacheDir", "ConfigDir", "DataDir", "LocalDataDir",
		"DocumentDir", "DownloadDir", "PictureDir", "PublicDir", "VideoDir",
		"ResourceDir", "TempDir", "AppConfigDir", "AppDataDir", "AppLocalDataDir",
		"AppCacheDir", "AppLogDir", "DesktopDir", "ExecutableDir", "FontDir",
		"HomeDir", "RuntimeDir", "TemplateDir":
		return true
	}
	return false
}

func isKnownBaseDirectory(name string) bool {
	switch name {
	case "Audio", "Cache", "Config", "Data", "LocalData", "Document", "Download",
		"Picture", "Public", "Video", "Resource", "Temp", "AppConfig", "AppData",
		"AppLocalData", "AppCache", "AppLog", "Desktop", "Executable", "Font",
		"Home", "Runtime", "Template":
		return true
	}
	return false
}

func callArgs(rawBody string, openParenIdx int) ([]string, int) {
	end, _ := matchBalanced(rawBody, openParenIdx, '(', ')')
	if end <= openParenIdx+1 || end > len(rawBody) || rawBody[end-1] != ')' {
		return nil, -1
	}
	inner := strings.TrimSpace(rawBody[openParenIdx+1 : end-1])
	if inner == "" {
		return nil, end
	}
	parts := splitTopLevel(inner, ',')
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts, end
}

// hintArg formats a Rust call argument for a Go hint without silently turning
// non-literal expressions into "" or nil. Only `()` becomes `nil` for payloads.
func hintArg(raw, placeholder string, isPayload bool) (expr string, rustNote string) {
	a := strings.TrimSpace(raw)
	if a == "" {
		if isPayload {
			return "nil", ""
		}
		return placeholder, ""
	}
	if isPayload && strings.Join(strings.Fields(a), "") == "()" {
		return "nil", ""
	}
	if lit, ok := extractRustStringLiteral(a); ok {
		return fmt.Sprintf("%q", lit), ""
	}
	if isPayload && (reHintIntLit.MatchString(a) || a == "true" || a == "false") {
		return a, ""
	}
	return placeholder, sanitizeCommentText(a)
}

func formatRustNotes(notes ...string) string {
	var clean []string
	for _, n := range notes {
		if n != "" {
			clean = append(clean, n)
		}
	}
	if len(clean) == 0 {
		return ""
	}
	return " // Rust: " + strings.Join(clean, ", ")
}

// parseMethodCall parses optional turbofish `::<T>` and opening `(` after an
// identifier ending at pos in masked.
func parseMethodCall(masked string, pos int) (turboStart, turboEnd, openParen int, ok bool) {
	p := skipSpacesAndNewlines(masked, pos)
	turboStart, turboEnd = -1, -1
	if strings.HasPrefix(masked[p:], "::") {
		q := skipSpacesAndNewlines(masked, p+2)
		if q >= len(masked) || masked[q] != '<' {
			return -1, -1, -1, false
		}
		end, _ := matchBalanced(masked, q, '<', '>')
		if end <= q+1 || end > len(masked) || masked[end-1] != '>' {
			return -1, -1, -1, false
		}
		turboStart, turboEnd = q+1, end-1
		p = skipSpacesAndNewlines(masked, end)
	}
	if p >= len(masked) || masked[p] != '(' {
		return -1, -1, -1, false
	}
	return turboStart, turboEnd, p, true
}

// parseChainedMethod checks whether masked[afterEnd:] immediately starts with
// `.<ident>(...)`. Used for `app.path().resolve(...)` and `app.shell().sidecar(...)`.
func parseChainedMethod(masked string, afterEnd int) (name string, nameStart, openParen, closeEnd int, ok bool) {
	p := skipSpacesAndNewlines(masked, afterEnd)
	if p >= len(masked) || masked[p] != '.' {
		return "", 0, 0, 0, false
	}
	p = skipSpacesAndNewlines(masked, p+1)
	start := p
	id, idEnd := readIdent(masked, p)
	if id == "" {
		return "", 0, 0, 0, false
	}
	_, _, open, ok := parseMethodCall(masked, idEnd)
	if !ok {
		return "", 0, 0, 0, false
	}
	end, _ := matchBalanced(masked, open, '(', ')')
	if end <= open+1 || end > len(masked) || masked[end-1] != ')' {
		return "", 0, 0, 0, false
	}
	return id, start, open, end, true
}

// hintScope drives BOTH command stub hints (`writeBodyCallHints`) and setup
// hints (`formatSetupCallHints`) from one single source-ordered call table.
type hintScope struct {
	appExpr           string
	setup             bool
	inSpawn           bool
	allowHandleMethod bool
	goReturn          string
	stateHint         stateHintResolver
	recvs             map[string]tauriReceiver

	declared   map[string]bool
	evVar      string
	pathVar    string
	winVars    map[string]string
	winEvVars  map[string]string
	dirVars    map[string]string
	seenHint   map[string]bool // command-mode deduplication
	noHintSeen map[string]bool
	noHintList *[]string

	optLines []string
	manageN  int
	winN     int
	dirN     int
	stateN   int
	indent   string
}

func newHintScope(appExpr, goReturn string, setup, allowHandleMethod bool, stateHint stateHintResolver, recvs map[string]tauriReceiver) *hintScope {
	noHint := []string{}
	return &hintScope{
		appExpr:           appExpr,
		setup:             setup,
		allowHandleMethod: allowHandleMethod,
		goReturn:          goReturn,
		stateHint:         stateHint,
		recvs:             recvs,
		declared:          map[string]bool{"app": true, "logger": true, "cfg": true, "opts": true, "router": true},
		winVars:           map[string]string{},
		winEvVars:         map[string]string{},
		dirVars:           map[string]string{},
		seenHint:          map[string]bool{},
		noHintSeen:        map[string]bool{},
		noHintList:        &noHint,
	}
}

func (s *hintScope) childSpawn() *hintScope {
	return &hintScope{
		appExpr:           s.appExpr,
		setup:             true,
		inSpawn:           true,
		allowHandleMethod: true,
		stateHint:         s.stateHint,
		recvs:             s.recvs,
		declared:          map[string]bool{"app": true, "logger": true, "cfg": true, "opts": true, "router": true},
		winVars:           map[string]string{},
		winEvVars:         map[string]string{},
		dirVars:           s.dirVars,
		seenHint:          map[string]bool{},
		noHintSeen:        s.noHintSeen,
		noHintList:        s.noHintList,
		indent:            "\t",
	}
}

func (s *hintScope) assign(vars ...string) string {
	hasNew := false
	for _, v := range vars {
		if v != "_" && !s.declared[v] {
			hasNew = true
			s.declared[v] = true
		}
	}
	if hasNew {
		return strings.Join(vars, ", ") + " :="
	}
	return strings.Join(vars, ", ") + " ="
}

func (s *hintScope) errCheck(label string) string {
	if s.inSpawn {
		return fmt.Sprintf("if err != nil { logger.Error(%q, \"error\", err.Error()); return }", label+"_failed")
	}
	if s.goReturn != "" {
		return fmt.Sprintf("if err != nil { var zero %s; return zero, err }", s.goReturn)
	}
	return "if err != nil { return err }"
}

func (s *hintScope) notFoundCheck(msg string) string {
	if s.inSpawn {
		return fmt.Sprintf("if !ok { logger.Error(%q); return }", msg)
	}
	if s.goReturn != "" {
		return fmt.Sprintf("if !ok { var zero %s; return zero, fmt.Errorf(%q) }", s.goReturn, msg)
	}
	return fmt.Sprintf("if !ok { return fmt.Errorf(%q) }", msg)
}

func (s *hintScope) emit(buf *bytes.Buffer, label string, lines ...string) {
	if s.setup {
		if label != "" {
			if s.inSpawn {
				fmt.Fprintf(buf, "\t// %s// %s:\n", s.indent, label)
			} else {
				fmt.Fprintf(buf, "\t// %s%s:\n", s.indent, label)
			}
		}
		for _, line := range lines {
			fmt.Fprintf(buf, "\t// %s%s\n", s.indent, line)
		}
		return
	}
	fmt.Fprintf(buf, "\t// %s:\n", label)
	for _, line := range lines {
		fmt.Fprintf(buf, "\t// %s\n", line)
	}
}

func (s *hintScope) recordNoHint(call string) {
	if !s.setup || s.noHintSeen[call] {
		return
	}
	s.noHintSeen[call] = true
	*s.noHintList = append(*s.noHintList, call)
}

func (s *hintScope) ensureEvents(lines *[]string) string {
	if s.evVar != "" {
		return s.evVar
	}
	s.evVar = "ev"
	if s.setup {
		*lines = append(*lines,
			fmt.Sprintf("%s gourirt.EventsFor(%s)", s.assign("ev", "err"), s.appExpr),
			s.errCheck("events"),
		)
	} else {
		*lines = append(*lines,
			fmt.Sprintf("ev, err := gourirt.EventsFor(%s)", s.appExpr),
			s.errCheck("events"),
		)
	}
	return s.evVar
}

func (s *hintScope) ensurePath(lines *[]string) string {
	if s.pathVar != "" {
		return s.pathVar
	}
	s.pathVar = "p"
	if s.setup {
		*lines = append(*lines,
			fmt.Sprintf("%s gourirt.PathFor(%s)", s.assign("p", "err"), s.appExpr),
			s.errCheck("path"),
		)
	} else {
		*lines = append(*lines,
			fmt.Sprintf("p, err := gourirt.PathFor(%s)", s.appExpr),
			s.errCheck("path"),
		)
	}
	return s.pathVar
}

func (s *hintScope) ensureWinVar(r tauriReceiver, lines *[]string) string {
	key := r.kind + "|" + r.lookupFunc + "|" + r.labelExpr
	if existing, ok := s.winVars[key]; ok {
		return existing
	}
	if !s.setup {
		if r.lookupFunc != "" {
			*lines = append(*lines,
				fmt.Sprintf("win, ok := gourirt.%s(%s, %s)", r.lookupFunc, s.appExpr, r.labelExpr),
				s.notFoundCheck("window not found"),
			)
		} else {
			*lines = append(*lines,
				fmt.Sprintf("win, err := gourirt.%sFromContext(ctx)", r.kind),
				s.errCheck("window"),
			)
		}
		return "win"
	}
	s.winN++
	name := "win"
	if s.winN > 1 {
		name = fmt.Sprintf("win%d", s.winN)
	}
	s.winVars[key] = name
	lookup := r.lookupFunc
	if lookup == "" {
		lookup = "GetWebviewWindow"
	}
	label := r.labelExpr
	if label == "" {
		label = "label"
	}
	*lines = append(*lines,
		fmt.Sprintf("%s gourirt.%s(%s, %s)", s.assign(name, "ok"), lookup, s.appExpr, label),
		s.notFoundCheck("window not found"),
	)
	return name
}

func (s *hintScope) ensureWinEvents(wVar string, lines *[]string) string {
	if existing, ok := s.winEvVars[wVar]; ok {
		return existing
	}
	evVar := wVar + "Ev"
	s.winEvVars[wVar] = evVar
	*lines = append(*lines,
		fmt.Sprintf("%s gourirt.EventsFor(%s)", s.assign(evVar, "err"), wVar),
		s.errCheck("events"),
	)
	return evVar
}

func (s *hintScope) walk(buf *bytes.Buffer, rawBody, masked string) {
	// Find spawn blocks up front (only in setup mode).
	type spawnSpan struct{ start, open, end int }
	var spawns []spawnSpan
	if s.setup && !s.inSpawn {
		for _, m := range reHintSpawn.FindAllStringIndex(masked, -1) {
			open := m[1] - 1
			end, _ := matchBalanced(masked, open, '(', ')')
			if end > open+1 && end <= len(masked) {
				spawns = append(spawns, spawnSpan{start: m[0], open: open, end: end})
			}
		}
	}

	skipUntil := 0
	spawnIdx := 0
	emitSpawn := func(sp spawnSpan) {
		fmt.Fprintf(buf, "\t// %sgo func() {\n", s.indent)
		child := s.childSpawn()
		bodyRaw := rawBody[sp.open+1 : sp.end-1]
		bodyMask := masked[sp.open+1 : sp.end-1]
		if braceOpen := strings.IndexByte(bodyMask, '{'); braceOpen >= 0 {
			if braceEnd, _ := matchBalanced(bodyMask, braceOpen, '{', '}'); braceEnd > braceOpen+1 {
				bodyRaw = bodyRaw[braceOpen+1 : braceEnd-1]
				bodyMask = bodyMask[braceOpen+1 : braceEnd-1]
			}
		}
		// Walk top-level statements inside the spawn in exact source order.
		stmtStart := 0
		depth := 0
		flushStmt := func(rawStmt, maskStmt string) {
			rs := strings.TrimSpace(rawStmt)
			if rs == "" {
				return
			}
			before := buf.Len()
			beforeNoHint := len(*child.noHintList)
			child.walk(buf, rawStmt, maskStmt)
			if buf.Len() == before && len(*child.noHintList) == beforeNoHint {
				// Non-Tauri statement inside spawn (e.g. sleep).
				fmt.Fprintf(buf, "\t// %s// non-Tauri code: %s\n", child.indent, sanitizeCommentText(rs))
			}
		}
		for i := 0; i < len(bodyMask); i++ {
			switch bodyMask[i] {
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				if depth > 0 {
					depth--
				}
			case ';':
				if depth == 0 {
					flushStmt(bodyRaw[stmtStart:i], bodyMask[stmtStart:i])
					stmtStart = i + 1
				}
			}
		}
		if stmtStart < len(bodyMask) {
			flushStmt(bodyRaw[stmtStart:], bodyMask[stmtStart:])
		}
		fmt.Fprintf(buf, "\t// %s}()\n", s.indent)
	}

	for _, m := range reAnyIdentCall.FindAllStringSubmatchIndex(masked, -1) {
		nameStart, nameEnd := m[2], m[3]
		if nameStart < skipUntil {
			continue
		}
		for spawnIdx < len(spawns) && spawns[spawnIdx].end <= nameStart {
			spawnIdx++
		}
		if spawnIdx < len(spawns) && nameStart >= spawns[spawnIdx].start && nameStart < spawns[spawnIdx].end {
			sp := spawns[spawnIdx]
			emitSpawn(sp)
			skipUntil = sp.end
			spawnIdx++
			continue
		}

		turboStart, turboEnd, openParen, ok := parseMethodCall(masked, nameEnd)
		if !ok {
			continue
		}
		callEnd, _ := matchBalanced(masked, openParen, '(', ')')
		if callEnd <= openParen+1 || callEnd > len(masked) || masked[callEnd-1] != ')' {
			continue
		}
		method := masked[nameStart:nameEnd]
		r, srcIdent, isTauri := callReceiverIdent(masked, nameStart, callEnd, s.recvs, s.allowHandleMethod)
		if !isTauri {
			continue
		}
		args, _ := callArgs(rawBody, openParen)

		// Skip Rust plumbing / receiver chaining helpers.
		switch method {
		case "clone", "unwrap", "expect", "ok", "unwrap_or_default", "unwrap_or",
			"get_webview_window", "get_window", "get_webview":
			continue
		case "handle":
			if s.allowHandleMethod {
				continue
			}
		case "app_handle":
			// If chained into another call (`window.app_handle().listen(...)`), the outer call handles it.
			if _, _, _, _, chained := parseChainedMethod(masked, callEnd); chained {
				continue
			}
			if !s.setup && s.seenHint["app_handle"] {
				continue
			}
			s.seenHint["app_handle"] = true
			if s.setup {
				s.emit(buf, "app_handle",
					fmt.Sprintf("%s gourirt.AppHandleFor(%s)", s.assign("h", "err"), s.appExpr),
					s.errCheck("app_handle"),
					"_ = h",
				)
			} else {
				s.emit(buf, "app_handle",
					fmt.Sprintf("h, err := gourirt.AppHandleFor(%s)", s.appExpr),
					s.errCheck("app_handle"),
				)
			}
			continue
		}

		switch method {
		case "manage":
			if !s.setup || r.kind != "app" {
				s.recordNoHint(srcIdent + "." + method + "()")
				continue
			}
			if len(args) == 1 {
				if dm := reHintDefaultArg.FindStringSubmatch(args[0]); dm != nil {
					if goType, resolved := s.stateHint.resolve(dm[1]); resolved {
						s.manageN++
						stVar := fmt.Sprintf("st%d", s.manageN)
						s.optLines = append(s.optLines,
							"\t// manage (registered before startup so state exists before any command runs):",
							fmt.Sprintf("\t// var %s %s", stVar, goType),
							fmt.Sprintf("\t// opts = append(opts, gourirt.WithState(%s))", stVar),
						)
						continue
					}
					s.emit(buf, "manage", fmt.Sprintf("port %s::default() and register the Go value with WithState before NewApp.", dm[1]))
					continue
				}
			}
			s.emit(buf, "manage", "register the Go value with WithState before NewApp so it exists before any command runs.")

		case "emit":
			if !s.setup {
				if s.seenHint["emit"] {
					continue
				}
				s.seenHint["emit"] = true
				s.emit(buf, "emit",
					fmt.Sprintf("ev, err := gourirt.EventsFor(%s)", s.appExpr),
					s.errCheck("events"),
					"err = ev.Emit(name, payload)",
				)
				continue
			}
			evName, n1 := hintArg(firstOrEmpty(args), "name", false)
			payload, n2 := hintArg(argAt(args, 1), "payload", true)
			note := formatRustNotes(n1, n2)
			var lines []string
			if r.isWindowLike() {
				wVar := s.ensureWinVar(r, &lines)
				evVar := s.ensureWinEvents(wVar, &lines)
				lines = append(lines, fmt.Sprintf("if err := %s.Emit(%s, %s); err != nil { %s }%s", evVar, evName, payload, s.inlineErrAction("emit"), note))
			} else {
				evVar := s.ensureEvents(&lines)
				lines = append(lines, fmt.Sprintf("if err := %s.Emit(%s, %s); err != nil { %s }%s", evVar, evName, payload, s.inlineErrAction("emit"), note))
			}
			s.emit(buf, "emit", lines...)

		case "emit_to":
			if !s.setup {
				if s.seenHint["emit_to"] {
					continue
				}
				s.seenHint["emit_to"] = true
				s.emit(buf, "emit_to", fmt.Sprintf("err := gourirt.EmitTo(%s, label, name, payload)", s.appExpr))
				continue
			}
			label, n1 := hintArg(argAt(args, 0), "label", false)
			evName, n2 := hintArg(argAt(args, 1), "name", false)
			payload, n3 := hintArg(argAt(args, 2), "payload", true)
			note := formatRustNotes(n1, n2, n3)
			s.emit(buf, "emit_to", fmt.Sprintf("if err := gourirt.EmitTo(%s, %s, %s, %s); err != nil { %s }%s", s.appExpr, label, evName, payload, s.inlineErrAction("emit_to"), note))

		case "emit_filter":
			if !s.setup {
				if s.seenHint["emit_filter"] {
					continue
				}
				s.seenHint["emit_filter"] = true
				s.emit(buf, "emit_filter", fmt.Sprintf("err := gourirt.EmitFilter(%s, name, payload, func(t gourirt.EventTarget) bool { return true })", s.appExpr))
				continue
			}
			evName, n1 := hintArg(argAt(args, 0), "name", false)
			payload, n2 := hintArg(argAt(args, 1), "payload", true)
			note := formatRustNotes(n1, n2)
			s.emit(buf, "emit_filter", fmt.Sprintf("if err := gourirt.EmitFilter(%s, %s, %s, func(t gourirt.EventTarget) bool { return true }); err != nil { %s }%s", s.appExpr, evName, payload, s.inlineErrAction("emit_filter"), note))

		case "listen", "once":
			goMethod := "Listen"
			if method == "once" {
				goMethod = "Once"
			}
			if !s.setup {
				key := method + "|" + r.kind + "|" + r.lookupFunc + "|" + r.labelExpr
				if s.seenHint[key] {
					continue
				}
				s.seenHint[key] = true
				if r.isWindowLike() {
					var lines []string
					wVar := s.ensureWinVar(r, &lines)
					lines = append(lines,
						fmt.Sprintf("ev, err := gourirt.EventsFor(%s)", wVar),
						s.errCheck("events"),
						fmt.Sprintf("id, err := ev.%s(name, func(e gourirt.Event) { _ = e.Payload() })", goMethod),
					)
					s.emit(buf, method, lines...)
				} else {
					s.emit(buf, method,
						fmt.Sprintf("ev, err := gourirt.EventsFor(%s)", s.appExpr),
						s.errCheck("events"),
						fmt.Sprintf("id, err := ev.%s(name, func(e gourirt.Event) { _ = e.Payload() })", goMethod),
					)
				}
				continue
			}
			evName, n1 := hintArg(argAt(args, 0), "name", false)
			note := formatRustNotes(n1)
			var lines []string
			if r.isWindowLike() {
				wVar := s.ensureWinVar(r, &lines)
				evVar := s.ensureWinEvents(wVar, &lines)
				idVar := wVar + "ID"
				lines = append(lines,
					fmt.Sprintf("%s %s.%s(%s, func(e gourirt.Event) { _ = e.Payload() })%s", s.assign(idVar, "err"), evVar, goMethod, evName, note),
					s.errCheck(method),
					fmt.Sprintf("_ = %s", idVar),
				)
			} else {
				evVar := s.ensureEvents(&lines)
				lines = append(lines,
					fmt.Sprintf("%s %s.%s(%s, func(e gourirt.Event) { _ = e.Payload() })%s", s.assign("id", "err"), evVar, goMethod, evName, note),
					s.errCheck(method),
					"_ = id",
				)
			}
			s.emit(buf, method+" (register before first emit so the listener receives it)", lines...)

		case "state", "try_state":
			rawType := ""
			if turboStart >= 0 && turboEnd >= turboStart {
				rawType = collapseSpaces(strings.TrimSpace(rawBody[turboStart:turboEnd]))
			}
			if !s.setup {
				dedupKey := "state|" + rawType
				if s.seenHint[dedupKey] {
					continue
				}
				s.seenHint[dedupKey] = true
				if rawType != "" {
					if goType, resolved := s.stateHint.resolve(rawType); resolved {
						s.emit(buf, "state", fmt.Sprintf("st, ok := gourirt.TryState[%s](%s)", goType, s.appExpr))
					} else {
						s.emit(buf, "state", fmt.Sprintf("st, ok := gourirt.TryState[T](%s) // replace T with the registered Go type for %s", s.appExpr, rawType))
					}
				} else {
					s.emit(buf, "state", fmt.Sprintf("st, ok := gourirt.TryState[T](%s) // replace T with the registered Go type", s.appExpr))
				}
				continue
			}
			s.stateN++
			stVar := fmt.Sprintf("state%d", s.stateN)
			if rawType != "" {
				if goType, resolved := s.stateHint.resolve(rawType); resolved {
					s.emit(buf, "state",
						fmt.Sprintf("%s gourirt.TryState[%s](%s)", s.assign(stVar, "ok"), goType, s.appExpr),
						s.notFoundCheck("state not found"),
						fmt.Sprintf("_ = %s", stVar),
					)
				} else {
					s.emit(buf, "state",
						fmt.Sprintf("%s gourirt.TryState[T](%s) // replace T with the registered Go type for %s", s.assign(stVar, "ok"), s.appExpr, rawType),
						s.notFoundCheck("state not found"),
						fmt.Sprintf("_ = %s", stVar),
					)
				}
			} else {
				s.emit(buf, "state",
					fmt.Sprintf("%s gourirt.TryState[T](%s) // replace T with the registered Go type", s.assign(stVar, "ok"), s.appExpr),
					s.notFoundCheck("state not found"),
					fmt.Sprintf("_ = %s", stVar),
				)
			}

		case "path":
			sub, _, subOpen, subEnd, hasSub := parseChainedMethod(masked, callEnd)
			if !hasSub {
				s.recordNoHint(srcIdent + ".path()")
				continue
			}
			subArgs, _ := callArgs(rawBody, subOpen)
			if sub == "resolve" {
				skipUntil = subEnd
				if !s.setup {
					if s.seenHint["path_resolve"] {
						continue
					}
					s.seenHint["path_resolve"] = true
					s.emit(buf, "path().resolve",
						fmt.Sprintf("p, err := gourirt.PathFor(%s)", s.appExpr),
						s.errCheck("path"),
						"resolved, err := p.Resolve(rel, gourirt.BaseDirectoryResource)",
					)
					continue
				}
				rel, n1 := hintArg(argAt(subArgs, 0), "rel", false)
				baseDir := "gourirt.BaseDirectoryResource"
				var n2 string
				if rawBase := strings.TrimSpace(argAt(subArgs, 1)); rawBase != "" {
					if bm := reBaseDirEnum.FindStringSubmatch(rawBase); bm != nil && isKnownBaseDirectory(bm[1]) {
						baseDir = "gourirt.BaseDirectory" + bm[1]
					} else {
						n2 = sanitizeCommentText(rawBase)
					}
				}
				var lines []string
				pVar := s.ensurePath(&lines)
				lines = append(lines,
					fmt.Sprintf("%s %s.Resolve(%s, %s)%s", s.assign("resolved", "err"), pVar, rel, baseDir, formatRustNotes(n1, n2)),
					s.errCheck("resolve"),
					"_ = resolved",
				)
				s.emit(buf, "path().resolve", lines...)
				continue
			}
			goMethod := rustIdentToGoPascal(sub)
			if isKnownPathDirMethod(goMethod) {
				skipUntil = subEnd
				rustVar := ""
				if dotIdx := strings.LastIndexByte(masked[:nameStart], '.'); dotIdx >= 0 {
					beforeDot := strings.TrimSpace(masked[:dotIdx])
					idStart := len(beforeDot)
					for idStart > 0 && isIdentChar(beforeDot[idStart-1]) {
						idStart--
					}
					if lm := reLetBeforeVar.FindStringSubmatch(beforeDot[:idStart]); lm != nil && lm[1] != "_" {
						rustVar = lm[1]
					}
				}
				s.dirN++
				goVar := "dir"
				if s.dirN > 1 {
					goVar = fmt.Sprintf("dir%d", s.dirN)
				} else if rustVar != "" && !s.declared[rustVar] {
					goVar = rustVar
				}
				if rustVar != "" {
					s.dirVars[rustVar] = goVar
				}
				var lines []string
				pVar := s.ensurePath(&lines)
				lines = append(lines,
					fmt.Sprintf("%s %s.%s()", s.assign(goVar, "err"), pVar, goMethod),
					s.errCheck(sub),
				)
				if s.setup && rustVar != "" && regexp.MustCompile(`\bcreate_dir_all\s*\(\s*&?\s*`+regexp.QuoteMeta(rustVar)+`\b`).MatchString(masked) {
					lines = append(lines, fmt.Sprintf("if err := os.MkdirAll(%s, 0o755); err != nil { %s }", goVar, s.inlineErrAction("mkdir")))
				} else {
					lines = append(lines, fmt.Sprintf("_ = %s", goVar))
				}
				s.emit(buf, "path()."+sub+"()", lines...)
				continue
			}
			skipUntil = subEnd
			s.recordNoHint(srcIdent + ".path()." + sub + "()")

		case "shell":
			sub, _, subOpen, subEnd, hasSub := parseChainedMethod(masked, callEnd)
			if !hasSub {
				s.recordNoHint(srcIdent + ".shell()")
				continue
			}
			skipUntil = subEnd
			if sub != "sidecar" {
				s.recordNoHint(srcIdent + ".shell()." + sub + "()")
				continue
			}
			if !s.setup {
				if s.seenHint["sidecar"] {
					continue
				}
				s.seenHint["sidecar"] = true
				s.emit(buf, "shell().sidecar",
					fmt.Sprintf("sh, err := tauriplugin.ShellFor(%s)", s.appExpr),
					s.errCheck("shell"),
					"sc, err := sh.Sidecar(name)",
					s.errCheck("sidecar"),
					"out, err := sc.Output()",
				)
				continue
			}
			subArgs, _ := callArgs(rawBody, subOpen)
			name, n1 := hintArg(argAt(subArgs, 0), "name", false)
			s.emit(buf, "shell().sidecar",
				fmt.Sprintf("%s tauriplugin.ShellFor(%s)", s.assign("sh", "err"), s.appExpr),
				s.errCheck("shell"),
				fmt.Sprintf("%s sh.Sidecar(%s)%s", s.assign("sc", "err"), name, formatRustNotes(n1)),
				s.errCheck("sidecar"),
				fmt.Sprintf("%s sc.Output()", s.assign("out", "err")),
				s.errCheck("sidecar_output"),
				"_ = out",
			)

		case "tray_by_id":
			if !s.setup {
				if s.seenHint["tray_by_id"] {
					continue
				}
				s.seenHint["tray_by_id"] = true
				s.emit(buf, "tray_by_id", fmt.Sprintf("tray, ok := gourirt.TrayByID(%s, id)", s.appExpr))
				continue
			}
			id, n1 := hintArg(argAt(args, 0), "id", false)
			s.emit(buf, "tray_by_id",
				fmt.Sprintf("%s gourirt.TrayByID(%s, %s)%s", s.assign("tray", "ok"), s.appExpr, id, formatRustNotes(n1)),
				s.notFoundCheck("tray not found"),
				"_ = tray",
			)

		case "menu":
			if !s.setup {
				dedupKey := "menu|" + r.kind + "|" + r.lookupFunc + "|" + r.labelExpr
				if s.seenHint[dedupKey] {
					continue
				}
				s.seenHint[dedupKey] = true
				if r.isWindowLike() {
					var lines []string
					wVar := s.ensureWinVar(r, &lines)
					lines = append(lines, fmt.Sprintf("m, ok := gourirt.GetWindowMenu(%s)", wVar))
					s.emit(buf, "menu", lines...)
				} else {
					s.emit(buf, "menu", fmt.Sprintf("m, ok := gourirt.GetAppMenu(%s)", s.appExpr))
				}
				continue
			}
			if r.isWindowLike() {
				var lines []string
				wVar := s.ensureWinVar(r, &lines)
				lines = append(lines,
					fmt.Sprintf("%s gourirt.GetWindowMenu(%s)", s.assign("m", "ok"), wVar),
					s.notFoundCheck("window menu not found"),
					"_ = m",
				)
				s.emit(buf, "menu", lines...)
			} else {
				s.emit(buf, "menu",
					fmt.Sprintf("%s gourirt.GetAppMenu(%s)", s.assign("m", "ok"), s.appExpr),
					s.notFoundCheck("app menu not found"),
					"_ = m",
				)
			}

		case "show", "hide", "set_title", "eval":
			if !s.setup || !r.isWindowLike() {
				s.recordNoHint(srcIdent + "." + method + "()")
				continue
			}
			var lines []string
			wVar := s.ensureWinVar(r, &lines)
			switch method {
			case "show":
				lines = append(lines, fmt.Sprintf("if err := %s.Show(); err != nil { %s }", wVar, s.inlineErrAction("show")))
			case "hide":
				lines = append(lines, fmt.Sprintf("if err := %s.Hide(); err != nil { %s }", wVar, s.inlineErrAction("hide")))
			case "set_title":
				val, n1 := hintArg(argAt(args, 0), "title", false)
				lines = append(lines, fmt.Sprintf("if err := %s.SetTitle(%s); err != nil { %s }%s", wVar, val, s.inlineErrAction("set_title"), formatRustNotes(n1)))
			case "eval":
				val, n1 := hintArg(argAt(args, 0), "script", false)
				lines = append(lines, fmt.Sprintf("if err := %s.Eval(%s); err != nil { %s }%s", wVar, val, s.inlineErrAction("eval"), formatRustNotes(n1)))
			}
			s.emit(buf, method, lines...)

		default:
			s.recordNoHint(srcIdent + "." + method + "()")
		}
	}
}

func (s *hintScope) inlineErrAction(label string) string {
	if s.inSpawn {
		return fmt.Sprintf("logger.Error(%q, \"error\", err.Error())", label+"_failed")
	}
	if s.goReturn != "" {
		return fmt.Sprintf("var zero %s; return zero, err", s.goReturn)
	}
	return "return err"
}

func writeBodyCallHints(buf *bytes.Buffer, cmd RustCommand, stateHint stateHintResolver) {
	if cmd.body == "" {
		return
	}
	masked := maskRustLiterals(cmd.body)
	recvs := collectTauriReceivers(cmd, cmd.body, masked)
	if len(recvs) == 0 {
		return
	}
	scope := newHintScope("b.app", cmd.GoReturn, false, false, stateHint, recvs)
	scope.walk(buf, cmd.body, masked)
}

func formatSetupCallHints(s desktopSetup, stateHint stateHintResolver) (optHints, setupHints string) {
	if s.setupBody == "" || s.setupApp == "" {
		return "", ""
	}
	masked := maskRustLiterals(s.setupBody)
	recvs := collectTauriReceiversFrom(
		map[string]tauriReceiver{s.setupApp: {kind: "app"}},
		s.setupBody, masked, true,
	)
	var buf bytes.Buffer
	scope := newHintScope("app", "", true, true, stateHint, recvs)
	scope.walk(&buf, s.setupBody, masked)

	if len(scope.optLines) > 0 {
		optHints = "\n" + strings.Join(scope.optLines, "\n") + "\n"
	}
	if buf.Len() > 0 || len(*scope.noHintList) > 0 {
		file := sanitizeCommentText(s.setupFile)
		if file == "" {
			file = "Rust setup"
		}
		var out strings.Builder
		fmt.Fprintf(&out, "\n\t// Setup hints from %s (port into one gourirt.WithSetup callback; do not add a second one):\n", file)
		out.Write(buf.Bytes())
		if len(*scope.noHintList) > 0 {
			fmt.Fprintf(&out, "\t// No hint for: %s\n", strings.Join(*scope.noHintList, ", "))
		}
		setupHints = out.String()
	}
	return optHints, setupHints
}

func firstOrEmpty(args []string) string {
	return argAt(args, 0)
}

func argAt(args []string, i int) string {
	if i < 0 || i >= len(args) {
		return ""
	}
	return args[i]
}

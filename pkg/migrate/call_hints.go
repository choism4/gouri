package migrate

import (
	"bytes"
	"fmt"
	"maps"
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
	reLetBind        = regexp.MustCompile(`(?s)^let\s+(?:mut\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*(?::[^=;]+)?=\s*(.+)$`)
	reAssignBind     = regexp.MustCompile(`(?s)^([A-Za-z_][A-Za-z0-9_]*)\s*=\s*([^=].*)$`)
	reIfLetBind      = regexp.MustCompile(`(?s)^if\s+let\s+Some\s*\(\s*([A-Za-z_][A-Za-z0-9_]*)\s*\)\s*=\s*(.+)$`)
	reCloneCall      = regexp.MustCompile(`^(?:(?:std|core)\s*::\s*clone\s*::\s*)?Clone\s*::\s*clone\s*\(\s*&(?:mut\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*\)$`)
	reGetWinExpr     = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*\.\s*(get_webview_window|get_window|get_webview)\s*\(([^)]*)\)$`)
	reHandleExpr     = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*\.\s*(app_)?handle\s*\(\s*\)$`)
	reSimpleRefIdent = regexp.MustCompile(`^&?(?:mut\s+)?([A-Za-z_][A-Za-z0-9_]*)$`)
	reTrailingExpect = regexp.MustCompile(`\s*\.\s*expect\s*\([^)]*\)\s*$`)
	reTrailingSimple = regexp.MustCompile(`\s*(?:\?|\.\s*(?:unwrap|ok|clone|to_owned)\s*\(\s*\))\s*$`)
)

type posBinding struct {
	pos  int
	raw  string
	mask string
}

// resolveReceiverRHS checks whether a Rust RHS expression yields a known Tauri
// receiver (direct alias, reference, clone, to_owned, Clone::clone, handle(),
// app_handle(), or get_webview_window/get_window/get_webview).
func resolveReceiverRHS(rawRHS, maskRHS string, recvs map[string]tauriReceiver, allowHandleMethod bool) (tauriReceiver, bool) {
	r := strings.TrimSpace(rawRHS)
	m := strings.TrimSpace(maskRHS)
	if m == "" {
		return tauriReceiver{}, false
	}
	// Iteratively strip trailing ?, .unwrap(), .ok(), .expect(...), .clone(), .to_owned().
	for {
		if idx := reTrailingSimple.FindStringIndex(m); idx != nil {
			r = strings.TrimSpace(r[:idx[0]])
			m = strings.TrimSpace(m[:idx[0]])
			continue
		}
		if idx := reTrailingExpect.FindStringIndex(m); idx != nil {
			r = strings.TrimSpace(r[:idx[0]])
			m = strings.TrimSpace(m[:idx[0]])
			continue
		}
		break
	}
	// Unwrap Clone::clone(&src) (possibly repeated).
	for {
		cm := reCloneCall.FindStringSubmatch(m)
		if cm == nil {
			break
		}
		m = cm[1]
		r = cm[1]
	}
	if hm := reHandleExpr.FindStringSubmatch(m); hm != nil {
		if hm[2] == "" && !allowHandleMethod {
			return tauriReceiver{}, false
		}
		if _, ok := recvs[hm[1]]; ok {
			return tauriReceiver{kind: "app"}, true
		}
		return tauriReceiver{}, false
	}
	if wm := reGetWinExpr.FindStringSubmatchIndex(m); wm != nil {
		src := m[wm[2]:wm[3]]
		method := m[wm[4]:wm[5]]
		rawArg := strings.TrimSpace(r[wm[6]:wm[7]])
		if _, ok := recvs[src]; !ok {
			return tauriReceiver{}, false
		}
		labelExpr := "label"
		if lit, ok := extractRustStringLiteral(rawArg); ok {
			labelExpr = fmt.Sprintf("%q", lit)
		}
		switch method {
		case "get_webview_window":
			return tauriReceiver{kind: "WebviewWindow", lookupFunc: "GetWebviewWindow", labelExpr: labelExpr}, true
		case "get_window":
			return tauriReceiver{kind: "Window", lookupFunc: "WindowByLabel", labelExpr: labelExpr}, true
		case "get_webview":
			return tauriReceiver{kind: "Webview", lookupFunc: "GetWebview", labelExpr: labelExpr}, true
		}
	}
	if sm := reSimpleRefIdent.FindStringSubmatch(m); sm != nil {
		if recv, ok := recvs[sm[1]]; ok {
			return recv, true
		}
	}
	return tauriReceiver{}, false
}

func applyReceiverBinding(recvs map[string]tauriReceiver, rawStmt, maskStmt string, allowHandleMethod bool) {
	ms := strings.TrimSpace(maskStmt)
	rs := strings.TrimSpace(rawStmt)
	if ms == "" {
		return
	}
	if lm := reLetBind.FindStringSubmatchIndex(ms); lm != nil {
		name := ms[lm[2]:lm[3]]
		r, ok := resolveReceiverRHS(rs[lm[4]:lm[5]], ms[lm[4]:lm[5]], recvs, allowHandleMethod)
		if ok {
			recvs[name] = r
		} else {
			delete(recvs, name)
		}
		return
	}
	if im := reIfLetBind.FindStringSubmatchIndex(ms); im != nil {
		name := ms[im[2]:im[3]]
		if r, ok := resolveReceiverRHS(rs[im[4]:im[5]], ms[im[4]:im[5]], recvs, allowHandleMethod); ok {
			recvs[name] = r
		}
		return
	}
	if am := reAssignBind.FindStringSubmatchIndex(ms); am != nil {
		name := ms[am[2]:am[3]]
		if _, tracked := recvs[name]; tracked {
			if r, ok := resolveReceiverRHS(rs[am[4]:am[5]], ms[am[4]:am[5]], recvs, allowHandleMethod); ok {
				recvs[name] = r
			} else {
				delete(recvs, name)
			}
		}
	}
}

// collectClosureBindings collects let / reassignment / if-let bindings at any
// brace depth within a closure body in source order.
func collectClosureBindings(rawBody, masked string) []posBinding {
	var out []posBinding
	stmtStart := 0
	for i := 0; i < len(masked); i++ {
		switch masked[i] {
		case '{':
			hdrMask := strings.TrimSpace(masked[stmtStart:i])
			hdrRaw := strings.TrimSpace(rawBody[stmtStart:i])
			if (strings.HasPrefix(hdrMask, "if ") || strings.HasPrefix(hdrMask, "if\t") || strings.HasPrefix(hdrMask, "if\n")) && reIfLetBind.MatchString(hdrMask) {
				out = append(out, posBinding{pos: i + 1, raw: hdrRaw, mask: hdrMask})
			}
			stmtStart = i + 1
		case '}':
			sm := strings.TrimSpace(masked[stmtStart:i])
			sr := strings.TrimSpace(rawBody[stmtStart:i])
			if reLetBind.MatchString(sm) || reAssignBind.MatchString(sm) {
				out = append(out, posBinding{pos: i + 1, raw: sr, mask: sm})
			}
			stmtStart = i + 1
		case ';':
			sm := strings.TrimSpace(masked[stmtStart:i])
			sr := strings.TrimSpace(rawBody[stmtStart:i])
			if reLetBind.MatchString(sm) || reAssignBind.MatchString(sm) {
				out = append(out, posBinding{pos: i + 1, raw: sr, mask: sm})
			}
			stmtStart = i + 1
		}
	}
	if stmtStart < len(masked) {
		sm := strings.TrimSpace(masked[stmtStart:])
		sr := strings.TrimSpace(rawBody[stmtStart:])
		if reLetBind.MatchString(sm) || reAssignBind.MatchString(sm) {
			out = append(out, posBinding{pos: len(masked), raw: sr, mask: sm})
		}
	}
	return out
}

// collectTopLevelBindings records let / reassignment / if-let bindings in
// source order with the byte offset where the new binding takes effect.
func collectTopLevelBindings(rawBody, masked string) []posBinding {
	var out []posBinding
	stmtStart := 0
	depth := 0
	for i := 0; i < len(masked); i++ {
		switch masked[i] {
		case '(', '[', '{':
			if depth == 0 && masked[i] == '{' {
				hdrMask := strings.TrimSpace(masked[stmtStart:i])
				hdrRaw := strings.TrimSpace(rawBody[stmtStart:i])
				if strings.HasPrefix(hdrMask, "if ") || strings.HasPrefix(hdrMask, "if\t") || strings.HasPrefix(hdrMask, "if\n") {
					if reIfLetBind.MatchString(hdrMask) {
						out = append(out, posBinding{pos: i + 1, raw: hdrRaw, mask: hdrMask})
					}
					stmtStart = i + 1
					continue
				}
			}
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			} else if masked[i] == '}' {
				stmtStart = i + 1
			}
		case ';':
			if depth == 0 {
				sm := strings.TrimSpace(masked[stmtStart:i])
				sr := strings.TrimSpace(rawBody[stmtStart:i])
				if reLetBind.MatchString(sm) || reAssignBind.MatchString(sm) {
					out = append(out, posBinding{pos: i + 1, raw: sr, mask: sm})
				}
				stmtStart = i + 1
			}
		}
	}
	if stmtStart < len(masked) {
		sm := strings.TrimSpace(masked[stmtStart:])
		sr := strings.TrimSpace(rawBody[stmtStart:])
		if reLetBind.MatchString(sm) || reAssignBind.MatchString(sm) {
			out = append(out, posBinding{pos: len(masked), raw: sr, mask: sm})
		}
	}
	return out
}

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

func isTauriUFCSMethod(method string) bool {
	switch method {
	case "emit", "emit_to", "emit_filter", "listen", "once",
		"state", "try_state", "path", "shell", "tray_by_id",
		"menu", "app_handle", "handle", "manage",
		"show", "hide", "set_title", "eval":
		return true
	}
	return false
}

func isKnownCallbackMethod(method string) bool {
	switch method {
	case "on_menu_event", "on_window_event", "on_tray_icon_event", "run_on_main_thread",
		"on_page_load", "on_download", "on_new_window", "on_permission_request",
		"on_web_resource_request", "on_open_url":
		return true
	}
	return false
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
	// Do NOT treat associated constructors like `MenuBuilder::new(app)` as methods on `app`.
	if p >= 2 && masked[p-2:p] == "::" {
		method, _ := readIdent(masked, startIdx)
		if !isTauriUFCSMethod(method) {
			return tauriReceiver{}, "", false
		}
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

func resolveBaseDirArg(rawBase string) (string, string) {
	raw := strings.TrimSpace(rawBase)
	if raw == "" {
		return "baseDir", ""
	}
	if bm := reBaseDirEnum.FindStringSubmatch(raw); bm != nil && isKnownBaseDirectory(bm[1]) {
		return "gourirt.BaseDirectory" + bm[1], ""
	}
	return "baseDir", sanitizeCommentText(raw)
}

func parseClosureArg(rawArg, maskArg string) (params []string, bodyRaw, bodyMask string, ok bool) {
	lead := len(maskArg) - len(strings.TrimLeft(maskArg, " \t\r\n"))
	r := rawArg[lead:]
	m := maskArg[lead:]
	for _, kw := range []string{"async", "move"} {
		if strings.HasPrefix(m, kw) && len(m) > len(kw) && isSpace(m[len(kw)]) {
			r = r[len(kw):]
			m = m[len(kw):]
			l2 := len(m) - len(strings.TrimLeft(m, " \t\r\n"))
			r = r[l2:]
			m = m[l2:]
		}
	}
	if !strings.HasPrefix(m, "|") {
		return nil, "", "", false
	}
	closePipe := strings.IndexByte(m[1:], '|')
	if closePipe < 0 {
		return nil, "", "", false
	}
	paramStr := strings.TrimSpace(m[1 : 1+closePipe])
	if paramStr != "" {
		for _, p := range strings.Split(paramStr, ",") {
			p = strings.TrimSpace(p)
			if colon := strings.IndexByte(p, ':'); colon >= 0 {
				p = strings.TrimSpace(p[:colon])
			}
			p = strings.TrimPrefix(p, "mut ")
			if p != "" && p != "_" {
				params = append(params, strings.TrimSpace(p))
			}
		}
	}
	r = r[1+closePipe+1:]
	m = m[1+closePipe+1:]
	l3 := len(m) - len(strings.TrimLeft(m, " \t\r\n"))
	r = r[l3:]
	m = m[l3:]
	if strings.HasPrefix(m, "{") {
		if end, _ := matchBalanced(m, 0, '{', '}'); end > 1 {
			return params, r[1 : end-1], m[1 : end-1], true
		}
	}
	return params, r, m, true
}

func collectClosureTauriCalls(params []string, bodyRaw, bodyMask string, outerRecvs map[string]tauriReceiver, allowHandleMethod bool) []string {
	localRecvs := maps.Clone(outerRecvs)
	if localRecvs == nil {
		localRecvs = map[string]tauriReceiver{}
	}
	for _, p := range params {
		if p == "app" {
			localRecvs[p] = tauriReceiver{kind: "app"}
		}
	}
	// Collect bindings across match arms and nested blocks inside a closure too
	// (e.g. `match id { "quit" => { let w = app.get_webview_window("main").unwrap(); w.hide(); } }`).
	bindings := collectClosureBindings(bodyRaw, bodyMask)
	bIdx := 0
	seen := map[string]bool{}
	var calls []string
	for _, m := range reAnyIdentCall.FindAllStringSubmatchIndex(bodyMask, -1) {
		ns, ne := m[2], m[3]
		for bIdx < len(bindings) && bindings[bIdx].pos <= ns {
			applyReceiverBinding(localRecvs, bindings[bIdx].raw, bindings[bIdx].mask, allowHandleMethod)
			bIdx++
		}
		_, _, openParen, ok := parseMethodCall(bodyMask, ne)
		if !ok {
			continue
		}
		callEnd, _ := matchBalanced(bodyMask, openParen, '(', ')')
		if callEnd <= openParen+1 || callEnd > len(bodyMask) || bodyMask[callEnd-1] != ')' {
			continue
		}
		method := bodyMask[ns:ne]
		switch method {
		case "clone", "to_owned", "unwrap", "expect", "ok", "unwrap_or_default", "unwrap_or",
			"get_webview_window", "get_window", "get_webview", "handle", "app_handle":
			continue
		}
		_, srcIdent, isTauri := callReceiverIdent(bodyMask, ns, callEnd, localRecvs, allowHandleMethod)
		if !isTauri {
			continue
		}
		entry := srcIdent + "." + method + "()"
		if !seen[entry] {
			seen[entry] = true
			calls = append(calls, entry)
		}
	}
	return calls
}

func argSpans(maskBody string, openParenIdx int) [][2]int {
	end, _ := matchBalanced(maskBody, openParenIdx, '(', ')')
	if end <= openParenIdx+1 || end > len(maskBody) || maskBody[end-1] != ')' {
		return nil
	}
	inner := maskBody[openParenIdx+1 : end-1]
	if strings.TrimSpace(inner) == "" {
		return nil
	}
	var spans [][2]int
	start := 0
	depth := 0
	inClosureParams := false
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if inClosureParams {
			if ch == '|' {
				inClosureParams = false
			}
			continue
		}
		switch ch {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '|':
			if depth == 0 && (i+1 >= len(inner) || inner[i+1] != '|') {
				prefix := strings.TrimSpace(inner[start:i])
				if prefix == "" || prefix == "move" || prefix == "async" || prefix == "async move" {
					inClosureParams = true
				}
			} else if depth == 0 && i+1 < len(inner) && inner[i+1] == '|' {
				i++ // skip `||`
			}
		case ',':
			if depth == 0 {
				spans = append(spans, [2]int{openParenIdx + 1 + start, openParenIdx + 1 + i})
				start = i + 1
			}
		}
	}
	spans = append(spans, [2]int{openParenIdx + 1 + start, end - 1})
	return spans
}

func (s *hintScope) childCallback(extraRecvs map[string]tauriReceiver) *hintScope {
	recvs := maps.Clone(s.recvs)
	if recvs == nil {
		recvs = map[string]tauriReceiver{}
	}
	for k, v := range extraRecvs {
		recvs[k] = v
	}
	return &hintScope{
		appExpr:           s.appExpr,
		setup:             true,
		inSpawn:           true,
		inCallback:        true,
		allowHandleMethod: true,
		stateHint:         s.stateHint,
		recvs:             recvs,
		declared:          maps.Clone(s.declared),
		evVar:             s.evVar,
		pathVar:           s.pathVar,
		winVars:           maps.Clone(s.winVars),
		winEvVars:         maps.Clone(s.winEvVars),
		dirVars:           s.dirVars,
		seenHint:          map[string]bool{},
		noHintSeen:        s.noHintSeen,
		noHintList:        s.noHintList,
		indent:            s.indent + "\t",
	}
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
	inCallback        bool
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
		recvs:             maps.Clone(s.recvs),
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
		if label != "" && !s.inCallback {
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

	bindings := collectTopLevelBindings(rawBody, masked)
	bIdx := 0
	for _, m := range reAnyIdentCall.FindAllStringSubmatchIndex(masked, -1) {
		nameStart, nameEnd := m[2], m[3]
		for bIdx < len(bindings) && bindings[bIdx].pos <= nameStart {
			applyReceiverBinding(s.recvs, bindings[bIdx].raw, bindings[bIdx].mask, s.allowHandleMethod)
			bIdx++
		}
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
		// In setup mode, intercept any non-listen/once closure argument so calls
		// inside event/UI/iterator callbacks are never hoisted to startup code.
		if s.setup && !(isTauri && (method == "listen" || method == "once")) {
			spans := argSpans(masked, openParen)
			handledClosure := false
			for _, sp := range spans {
				params, cRaw, cMask, isClosure := parseClosureArg(rawBody[sp[0]:sp[1]], masked[sp[0]:sp[1]])
				if !isClosure {
					continue
				}
				calls := collectClosureTauriCalls(params, cRaw, cMask, s.recvs, s.allowHandleMethod)
				if len(calls) > 0 || isTauri || isKnownCallbackMethod(method) {
					msg := fmt.Sprintf("// %s callback, port by hand (runs on the event, not at startup)", method)
					if len(calls) > 0 {
						msg += ": " + strings.Join(calls, ", ")
					}
					fmt.Fprintf(buf, "\t// %s%s\n", s.indent, msg)
					handledClosure = true
				}
				if sp[1] > skipUntil {
					skipUntil = sp[1]
				}
			}
			if handledClosure {
				skipUntil = callEnd
				continue
			}
		}
		if !isTauri {
			continue
		}
		args, _ := callArgs(rawBody, openParen)

		// Skip Rust plumbing / receiver chaining helpers.
		switch method {
		case "clone", "to_owned", "unwrap", "expect", "ok", "unwrap_or_default", "unwrap_or",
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
			var targetEvVar string
			var idVar string
			if r.isWindowLike() {
				wVar := s.ensureWinVar(r, &lines)
				targetEvVar = s.ensureWinEvents(wVar, &lines)
				idVar = wVar + "ID"
			} else {
				targetEvVar = s.ensureEvents(&lines)
				idVar = "id"
			}
			// Check if the callback argument contains Tauri calls to place inside func(e gourirt.Event).
			var cbBuf bytes.Buffer
			spans := argSpans(masked, openParen)
			if len(spans) >= 2 {
				if _, cRaw, cMask, isClosure := parseClosureArg(rawBody[spans[1][0]:spans[1][1]], masked[spans[1][0]:spans[1][1]]); isClosure {
					skipUntil = callEnd
					cbScope := s.childCallback(nil)
					cbScope.evVar = s.evVar
					cbScope.walk(&cbBuf, cRaw, cMask)
				}
			}
			if cbBuf.Len() == 0 {
				lines = append(lines,
					fmt.Sprintf("%s %s.%s(%s, func(e gourirt.Event) { _ = e.Payload() })%s", s.assign(idVar, "err"), targetEvVar, goMethod, evName, note),
					s.errCheck(method),
					fmt.Sprintf("_ = %s", idVar),
				)
				s.emit(buf, method+" (register before first emit so the listener receives it)", lines...)
			} else {
				s.emit(buf, method+" (register before first emit so the listener receives it)", lines...)
				fmt.Fprintf(buf, "\t// %s%s %s.%s(%s, func(e gourirt.Event) {%s\n", s.indent, s.assign(idVar, "err"), targetEvVar, goMethod, evName, note)
				buf.Write(cbBuf.Bytes())
				fmt.Fprintf(buf, "\t// %s})\n", s.indent)
				fmt.Fprintf(buf, "\t// %s%s\n", s.indent, s.errCheck(method))
				fmt.Fprintf(buf, "\t// %s_ = %s\n", s.indent, idVar)
			}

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
				baseDir, n2 := resolveBaseDirArg(argAt(subArgs, 1))
				if !s.setup {
					if s.seenHint["path_resolve"] {
						continue
					}
					s.seenHint["path_resolve"] = true
					s.emit(buf, "path().resolve",
						fmt.Sprintf("p, err := gourirt.PathFor(%s)", s.appExpr),
						s.errCheck("path"),
						fmt.Sprintf("resolved, err := p.Resolve(rel, %s)%s", baseDir, formatRustNotes(n2)),
					)
					continue
				}
				rel, n1 := hintArg(argAt(subArgs, 0), "rel", false)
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
	for bIdx < len(bindings) {
		applyReceiverBinding(s.recvs, bindings[bIdx].raw, bindings[bIdx].mask, s.allowHandleMethod)
		bIdx++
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
	recvs := map[string]tauriReceiver{}
	for _, ip := range cmd.InjectedParams {
		switch ip.injectedKind {
		case "AppHandle":
			recvs[ip.RustName] = tauriReceiver{kind: "app"}
		case "Window", "WebviewWindow", "Webview":
			recvs[ip.RustName] = tauriReceiver{kind: ip.injectedKind}
		}
	}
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
	recvs := map[string]tauriReceiver{s.setupApp: {kind: "app"}}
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

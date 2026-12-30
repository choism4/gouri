package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	setupInvocation    = regexp.MustCompile(`\.\s*setup\s*\(`)
	listenerInvocation = regexp.MustCompile(`\.\s*(?:listen|listen_any|once|once_any|unlisten|on_open_url|emit(?:_str)?(?:_to|_filter)?)\s*\(`)
)

func mentionsSetupListener(masked string) bool {
	for _, call := range setupInvocation.FindAllStringIndex(masked, -1) {
		end, _ := matchBalanced(masked, call[1]-1, '(', ')')
		if end > call[1] && listenerInvocation.MatchString(masked[call[1]:end]) {
			return true
		}
	}
	return false
}

var registerOpenURL = regexp.MustCompile(`^([a-zA-Z_]\w*(?:\s*\.\s*handle\s*\(\s*\))?)\s*\.\s*deep_link\s*\(\s*\)\s*\.\s*on_open_url\s*\(`)

var registerEvent = regexp.MustCompile(`^([a-zA-Z_]\w*(?:\s*\.\s*handle\s*\(\s*\))?)\s*\.\s*(listen|listen_any|once|once_any)\s*\(`)

// Recognize a whole registration, including an optional immediately
// preceding AppHandle clone captured by the callback. Window clones are
// already tracked by the enclosing block. Emitting and unlistening use
// the shared manager, but the registration itself must keep its target.
func (p *menuParser) nativeListener(stmt, rest, masked string, lookup func(string) *setupStep) (string, int) {
	consumed := 0
	next := func() string {
		n := setupTerminator(masked[consumed:])
		if n < 0 {
			return ""
		}
		s := strings.TrimSpace(rest[consumed : consumed+n])
		consumed += n + 1
		return s
	}
	capture := ""
	clone := p.app + ".handle().clone()"
	if p.pluginConfig != nil {
		clone = p.app + ".clone()"
	}
	if decl := setupLet.FindStringSubmatch(stmt); decl != nil && strings.Join(strings.Fields(stmt[len(decl[0]):]), "") == clone {
		capture = decl[1]
		if capture == "_" || capture == p.app || lookup(capture) != nil {
			return "", 0
		}
		stmt = next()
	}
	id := ""
	if decl := setupLet.FindStringSubmatch(stmt); decl != nil {
		id = decl[1]
		if id == p.app || lookup(id) != nil || id == capture {
			return "", 0
		}
		stmt = stmt[len(decl[0]):]
	}
	subscription := func(target string) (string, string) {
		// Keep a named ID if the following statement removes this registration.
		// A later unsupported use causes the entire setup to stay manual.
		assign, cancel := "_,err=", ""
		if id != "" && id != "_" {
			start := consumed
			unlisten := strings.Join(strings.Fields(next()), "")
			via, ok := strings.CutSuffix(unlisten, ".unlisten("+id+")")
			if ok && (p.appRef(via) || lookup(via) != nil) {
				assign, cancel = "subscription,err:=", target+".Unlisten(subscription)\n"
			} else {
				consumed = start
			}
		}
		return assign, cancel
	}
	if m := registerOpenURL.FindStringSubmatch(stmt); m != nil {
		if !p.deepLinks || capture == "" || !p.appRef(m[1]) && m[1] != capture {
			return "", 0
		}
		open := len(m[0]) - 1
		end, _ := matchBalanced(stmt, open, '(', ')')
		if end != len(stmt) || stmt[end-1] != ')' {
			return "", 0
		}
		args := menuArgs(stmt[open+1 : end-1])
		if len(args) != 1 {
			return "", 0
		}
		cb := eventClosure.FindStringSubmatch(args[0])
		if cb == nil || cb[2] != "" || cb[1] == capture {
			return "", 0
		}
		body := strings.TrimSpace(args[0][len(cb[0]):])
		if matchesOuterDelim(body, '{', '}') {
			body = strings.TrimSpace(body[1 : len(body)-1])
		}
		h := launchListener{pluginBuilder: p.pluginBuilder, app: capture, links: cb[1]}
		actions := h.block(body, "")
		if actions == "" {
			return "", 0
		}
		assign, cancel := subscription("handle")
		return fmt.Sprintf(`{
 handle,err:=gourirt.AppHandleFor(app)
 if err!=nil{return fmt.Errorf("get app handle for deep links: %%w",err)}
 %stauriplugin.ListenOpenURLs(handle,func(link tauriplugin.OpenURLEvent){
 app:=handle
 %s})
 if err!=nil{return fmt.Errorf("register deep link listener: %%w",err)}
 %s}
`, assign, actions, cancel), consumed
	}
	m := registerEvent.FindStringSubmatch(stmt)
	if m == nil {
		return "", 0
	}
	win := lookup(m[1])
	if win == nil && !p.appRef(m[1]) && m[1] != capture {
		return "", 0
	}
	open := len(m[0]) - 1
	end, _ := matchBalanced(stmt, open, '(', ')')
	if end != len(stmt) || stmt[end-1] != ')' {
		return "", 0
	}
	args := menuArgs(stmt[open+1 : end-1])
	if len(args) != 2 {
		return "", 0
	}
	name := p.label(args[0])
	closure := eventClosure.FindStringSubmatch(args[1])
	if name == "" || closure == nil || closure[2] != "" {
		return "", 0
	}
	body := strings.TrimSpace(args[1][len(closure[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	h := desktopListener{pluginBuilder: p.pluginBuilder, app: capture, event: closure[1], native: lookup}
	actions := h.nativeActions(body)
	if actions == "" {
		return "", 0
	}
	assign, cancel := subscription("events")
	src := "app"
	if win != nil {
		src = win.use()
	}
	return fmt.Sprintf(`{
 events,err:=gourirt.EventsFor(%s)
 if err!=nil{return fmt.Errorf("get event handle in setup: %%w",err)}
 %sevents.%s(%s,func(event gourirt.Event){
 %s})
 if err!=nil{return fmt.Errorf("register event in setup: %%w",err)}
 %s}
`, src, assign, rustIdentToGoPascal(m[2]), name, actions, cancel), consumed
}

// Resolve an if-let inside the callback each time. Keeping a setup-time
// handle would miss windows created or replaced after registration.
func (h desktopListener) nativeActions(body string) string {
	m := setupIfLet.FindStringSubmatch(body)
	if m == nil {
		return h.statements(body, "")
	}
	if m[1] != "Some" || m[2] == "_" || m[2] == h.event || h.app == "" || h.app == h.event {
		return ""
	}
	expr := body[len(m[0]):]
	p := setupParser{pluginBuilder: h.pluginBuilder, app: h.app}
	method := "GetWebviewWindow"
	label, end := p.lookup(expr)
	if match := nativeLookup.FindStringSubmatch(expr); match != nil && match[1] == h.app {
		arg, stop := setupArguments(expr, len(match[0])-1)
		method, label, end = rustIdentToGoPascal(match[2]), h.label(arg), stop
	}
	if label == "" || end == 0 {
		return ""
	}
	inside, tail, ok := eventBlock(strings.TrimSpace(expr[end:]))
	if !ok || tail != "" && tail != ";" {
		return ""
	}
	// Setup variables start at 1. Reserve window0 for this local binding.
	local := &setupStep{nativeView: method == "GetWebview"}
	outer := h.native
	h.native = func(name string) *setupStep {
		if name == m[2] {
			return local
		}
		return outer(name)
	}
	actions := h.statements(inside, "")
	if actions == "" {
		return ""
	}
	handle := local.handle
	if handle == "" {
		handle = "_"
	}
	return fmt.Sprintf("if %s,ok:=gourirt.%s(app,%s);ok{\n%s}\n", handle, method, label, actions)
}

// The receiver of listen selects the event target. Emissions and unlisten
// share a registry, but window actions must use the original captured handle.
func (h desktopListener) nativeAction(receiver, expr string) (string, bool) {
	if receiver == h.event || receiver == "_" {
		return "", false
	}
	win := h.native(receiver)
	if win == nil && receiver != h.app {
		return "", false
	}
	if h.event != "_" && strings.Join(strings.Fields(expr), "") == ".unlisten("+h.event+".id())" {
		return "events.Unlisten(event.ID())", true
	}
	if win == nil && receiver == h.app {
		if method, arg, end := setupNextMethod(expr, 0); (method == "request_restart" || method == "restart") && arg == "" && end == len(expr) {
			return "gourirt." + rustIdentToGoPascal(method) + "(app)", true
		}
	}
	if win != nil && !win.nativeView {
		if method, arg, end := setupNextMethod(expr, 0); method == "set_title" && h.nativePayload(arg, true) == "event.Payload()" {
			if tail, drop, ok := setupResult(expr, end); ok && tail == "" {
				return win.use() + ".SetTitle(event.Payload())", drop
			}
			return "", false
		}
		if call, drop := h.positionerCall(expr, win); call != "" {
			return call, drop
		}
		if call, drop := h.eventWindowAction(expr); call != "" {
			return win.use() + "." + call, drop
		}
	}
	return h.receiverCall("events", expr)
}

// Native event payloads are serialized JSON. Passing one to emit sends a
// string, whereas emit_str forwards the serialized value without quoting it.
func (h desktopListener) nativePayload(expr string, raw bool) string {
	if rest, ok := strings.CutPrefix(strings.Join(strings.Fields(expr), ""), h.event); ok && h.event != "_" {
		switch rest {
		case ".payload()", ".payload().to_owned()", ".payload().to_string()", ".payload().into()":
			return "event.Payload()"
		case ".id()":
			if !raw {
				return "event.ID()"
			}
		}
	}
	if !raw {
		if expr == "()" {
			return "nil"
		}
		if menuBool(expr) {
			return expr
		}
	}
	return h.label(expr)
}

var setupEmitter = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*(?:\.\s*handle\s*\(\s*\)\s*)?(\.\s*emit(?:_str)?(?:_to|_filter)?\s*\()`)

// Preserve the position of each emission in setup. In particular, an
// app listener installed afterward must not receive an earlier payload.
func (p *setupParser) setupEmission(stmt string, bindings map[string]*setupStep) string {
	if decl := setupLet.FindStringSubmatch(stmt); decl != nil && decl[1] == "_" {
		stmt = strings.TrimSpace(stmt[len(decl[0]):])
	}
	m := setupEmitter.FindStringSubmatchIndex(stmt)
	if m == nil {
		return ""
	}
	receiver, tail := stmt[m[2]:m[3]], stmt[m[4]:]
	target := "app"
	h := desktopListener{pluginBuilder: p.pluginBuilder, app: receiver, event: "_", boundValue: func(expr string) string {
		if value := p.configValue(expr, "emit"); value != "" {
			return value
		}
		return setupURLValue(expr, bindings, false)
	}}
	if receiver != p.app {
		step := bindings[receiver]
		if step == nil || step.openedURLs || strings.TrimSpace(stmt[m[3]:m[4]]) != "" {
			return ""
		}
		target = step.use()
		h.boundLabel = target + ".Label()"
	}
	// The generated setup receives a core.App. Resolve its native event
	// registry for methods that do not belong to the core interface.
	emitter := target
	if name := stmt[m[4]:m[5]]; strings.Contains(name, "emit_str") || strings.Contains(name, "_filter") {
		emitter = "events"
	}
	call, discard := h.receiverCall(emitter, tail)
	if call == "" {
		return ""
	}
	if discard {
		call = "_=" + call + "\n"
	} else {
		call = "if err:=" + call + ";err!=nil{return err}\n"
	}
	if emitter == "events" {
		return fmt.Sprintf("{events,err:=gourirt.EventsFor(%s);if err!=nil{return err}\n%s}\n", target, call)
	}
	return call
}

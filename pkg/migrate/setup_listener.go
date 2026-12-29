package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	setupInvocation    = regexp.MustCompile(`\.\s*setup\s*\(`)
	listenerInvocation = regexp.MustCompile(`\.\s*(?:listen|listen_any|once|once_any|unlisten|on_open_url|emit|emit_to)\s*\(`)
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
func (p *menuParser) nativeListener(stmt, rest, masked string, bindings map[string]*setupStep) (string, int) {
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
	if decl := setupLet.FindStringSubmatch(stmt); decl != nil && strings.Join(strings.Fields(stmt[len(decl[0]):]), "") == p.app+".handle().clone()" {
		capture = decl[1]
		if capture == "_" || capture == p.app || bindings[capture] != nil {
			return "", 0
		}
		stmt = next()
	}
	id := ""
	if decl := setupLet.FindStringSubmatch(stmt); decl != nil {
		id = decl[1]
		if id == p.app || bindings[id] != nil || id == capture {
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
			if ok && (p.appRef(via) || bindings[via] != nil) {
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
	win := bindings[m[1]]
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
	if decl := setupLet.FindStringSubmatch(body); decl != nil && decl[1] == "_" {
		body = body[len(decl[0]):]
	}
	receiver, _ := readIdent(body, 0)
	if receiver == "" || receiver == closure[1] || (receiver != capture && bindings[receiver] == nil) {
		return "", 0
	}
	h := desktopListener{pluginBuilder: p.pluginBuilder, app: receiver, event: closure[1], native: true}
	actions := h.statements(body, "")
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

// Native event payloads are serialized JSON. Passing one to emit sends a
// string, whereas emit_str forwards the serialized value without quoting it.
func (h desktopListener) nativePayload(expr string, raw bool) string {
	if h.event != "_" {
		switch strings.TrimPrefix(strings.Join(strings.Fields(expr), ""), h.event) {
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

var setupEmitter = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*(?:\.\s*handle\s*\(\s*\)\s*)?(\.\s*emit(?:_to)?\s*\()`)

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
	call, discard := h.receiverCall(target, tail)
	if call == "" {
		return ""
	}
	if discard {
		return "_=" + call + "\n"
	}
	return "if err:=" + call + ";err!=nil{return err}\n"
}

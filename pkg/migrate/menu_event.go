package migrate

import (
	"fmt"
	"strconv"
	"strings"
)

// Translate whole listeners only. ID selection must refer to the incoming
// menu, tray or native event. Actions must use the callback receiver,
// a captured handle or a window obtained from the app handle.
type desktopListener struct {
	*pluginBuilder
	app, event  string
	window      bool
	tray, icon  bool
	itemKind    string
	run         bool
	native      func(string) *setupStep
	boundValue  func(string) string
	boundLabel  string
	sourceLabel string
}

func (b *pluginBuilder) menuHandler(expr string, window bool) string {
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	m := eventClosure.FindStringSubmatch(expr)
	if m == nil || m[1] == "_" || m[2] == "" || m[1] == m[2] {
		return ""
	}
	h := desktopListener{pluginBuilder: b, app: m[1], event: m[2], window: window}
	body := strings.TrimSpace(expr[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	body = strings.TrimSpace(strings.TrimSuffix(body, ";"))
	code := h.menuActions(body)
	if code == "" {
		return ""
	}
	if window {
		return "func(window gourirt.MenuWindow,id string){\n" + code + "\n}"
	}
	return "func(app gourirt.MenuApp,id string){\n" + code + "\n}"
}

func (h desktopListener) menuActions(body string) string {
	var code string
	switch {
	case strings.HasPrefix(body, "match "):
		code = h.switchID(body[len("match "):])
	case h.window && visibilityTest.MatchString(body):
		code = h.actions(body)
	case strings.HasPrefix(body, "if ") && !setupIfLet.MatchString(body):
		code = h.ifID(body[len("if "):])
	default:
		code = h.actions(body)
	}
	return code
}

func (h desktopListener) isID(s string) bool {
	if h.event == "_" {
		return false
	}
	compact := strings.Join(strings.Fields(s), "")
	switch strings.TrimPrefix(compact, h.event) {
	case ".id", ".id()", ".id.as_ref()", ".id().as_ref()", ".id.0", ".id().0", ".id.0.as_str()", ".id().0.as_str()", ".id.0.clone()", ".id().0.clone()", ".id.clone()", ".id().clone()":
		return strings.HasPrefix(compact, h.event)
	}
	return false
}

func (h desktopListener) ifID(expr string) string {
	open := strings.IndexByte(maskRustLiterals(expr), '{')
	if open < 0 {
		return ""
	}
	condition, rest, ok := eventBlock(expr[open:])
	if !ok || rest != "" {
		return ""
	}
	guard := h.idGuard(expr[:open])
	if guard == "" {
		return ""
	}
	actions := h.actions(condition)
	if actions == "" {
		return ""
	}
	return fmt.Sprintf("if %s{\n%s}\n", guard, actions)
}

func (h desktopListener) idGuard(expr string) string {
	for _, op := range []string{"==", "!="} {
		lhs, rhs, ok := strings.Cut(expr, op)
		if !ok || !h.isID(lhs) {
			continue
		}
		if key := h.label(rhs); key != "" {
			return "id" + op + key
		}
	}
	return ""
}

func (h desktopListener) switchID(expr string) string {
	pos := strings.IndexByte(maskRustLiterals(expr), '{')
	if pos < 0 || !h.isID(expr[:pos]) {
		return ""
	}
	arms, rest, ok := eventBlock(expr[pos:])
	if !ok || rest != "" {
		return ""
	}
	var cases strings.Builder
	seen := map[string]bool{}
	for arms != "" {
		split := strings.Index(maskRustLiterals(arms), "=>")
		if split < 0 {
			return ""
		}
		key := strings.TrimSpace(arms[:split])
		arms = strings.TrimSpace(arms[split+2:])
		var body string
		if strings.HasPrefix(arms, "{") {
			body, arms, ok = eventBlock(arms)
			if !ok {
				return ""
			}
			arms = strings.TrimSpace(strings.TrimPrefix(arms, ","))
		} else {
			parts := splitTopLevel(arms, ',')
			if len(parts) == 0 {
				return ""
			}
			body = strings.TrimSpace(parts[0])
			arms = strings.TrimSpace(strings.Join(parts[1:], ","))
		}
		if key == "_" {
			if arms != "" || (body != "" && body != "()") || cases.Len() == 0 {
				return ""
			}
			return "switch id {\n" + cases.String() + "}\n"
		}
		label := h.label(key)
		code := h.actions(body)
		if label == "" || seen[label] || code == "" {
			return ""
		}
		seen[label] = true
		fmt.Fprintf(&cases, "case %s:\n%s\n", label, code)
	}
	return ""
}

// Resolve the window on delivery. An icon-specific callback first needs
// tray.app_handle(), whereas a global callback already has an AppHandle.
func (h desktopListener) callbackWindow(expr string) (label, tail string) {
	if h.icon {
		receiver, pos := readIdent(expr, 0)
		match := trayHandle.FindStringIndex(expr[pos:])
		if receiver != h.app || match == nil {
			return "", ""
		}
		expr = h.app + expr[pos+match[1]:]
	}
	p := setupParser{pluginBuilder: h.pluginBuilder, app: h.app}
	label, end := p.lookup(expr)
	return label, strings.TrimSpace(expr[end:])
}

func (h desktopListener) requiredWindow(expr string) (label, tail string) {
	label, tail = h.callbackWindow(expr)
	if label == "" || !strings.HasPrefix(tail, ".") {
		return "", ""
	}
	stop, ok := consumeBuilderResult(tail, 0)
	if !ok {
		return "", ""
	}
	return label, strings.TrimSpace(tail[stop:])
}

func (h desktopListener) requiredWindowCode(label string) string {
	if h.run {
		return "window,ok:=app.GetWebviewWindow(" + label + ")\nif !ok{panic(\"missing event window\")}\n_ = window\n"
	}
	return "window:=app.WebviewWindow(" + label + ")\nif window==nil{panic(\"missing event window\")}\n"
}

func (h desktopListener) callbackWindowCall(expr string) (string, bool) {
	if method, drop := h.eventWindowAction(expr); method != "" {
		return "window." + method, drop
	}
	if h.window {
		return h.receiverCall("window", expr)
	}
	if call, drop := h.positionerCall(expr, nil); call != "" {
		return call, drop
	}
	// Emissions use the app's registry, only after the window lookup.
	if m := setupMethod.FindStringSubmatch(expr); m != nil && desktopEmission(m[1]) {
		return h.receiverCall("app", expr)
	}
	return "", false
}

func (h desktopListener) actions(body string) string {
	if h.window {
		return h.windowActions(body, h.app)
	}
	if decl := setupLet.FindStringSubmatch(body); decl != nil && decl[1] != "_" {
		label, tail := h.requiredWindow(body[len(decl[0]):])
		if label == "" || !strings.HasPrefix(tail, ";") || decl[1] == h.event || decl[1] == h.app {
			return ""
		}
		code := h.windowActions(strings.TrimSpace(tail[1:]), decl[1])
		if code == "" {
			return ""
		}
		return "{\n" + h.requiredWindowCode(label) + code + "\n}\n"
	}
	if m := setupIfLet.FindStringSubmatch(body); m != nil {
		if m[1] != "Some" || m[2] == "_" {
			return ""
		}
		label, rest := h.callbackWindow(body[len(m[0]):])
		block, tail, ok := eventBlock(rest)
		if label == "" || !ok || tail != "" {
			return ""
		}
		code := h.windowActions(block, m[2])
		if code == "" {
			return ""
		}
		if h.run {
			return fmt.Sprintf("if window,ok:=app.GetWebviewWindow(%s);ok{\n_ = window\n%s}\n", label, code)
		}
		return fmt.Sprintf("if window:=app.WebviewWindow(%s);window!=nil{\n%s}\n", label, code)
	}
	return h.statements(body, "")
}

func (h desktopListener) statements(body, window string) string {
	var b strings.Builder
	for _, stmt := range splitTopLevel(body, ';') {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if decl := setupLet.FindStringSubmatch(stmt); decl != nil {
			if decl[1] != "_" {
				return ""
			}
			stmt = stmt[len(decl[0]):]
		}
		receiver, pos := readIdent(stmt, 0)
		if receiver == "" {
			return ""
		}
		expr := strings.TrimSpace(stmt[pos:])
		var call string
		direct := false
		var discard bool
		if h.native != nil {
			call, discard = h.nativeAction(receiver, expr)
			if call == "" {
				return ""
			}
			if discard {
				// A bare call also works for Unlisten, which returns no value.
				fmt.Fprintln(&b, call)
				continue
			}
		} else if window != "" {
			if receiver != window {
				return ""
			}
			call, discard = h.callbackWindowCall(expr)
			if call == "" {
				return ""
			}
		} else if label, tail := h.requiredWindow(stmt); label != "" {
			call, discard = h.callbackWindowCall(tail)
			if call == "" {
				return ""
			}
			b.WriteString("{\n" + h.requiredWindowCode(label))
			direct = true
		} else {
			if receiver != h.app {
				return ""
			}
			if h.icon {
				if m := trayHandle.FindStringIndex(expr); m != nil {
					call, discard = h.receiverCall("app", expr[m[1]:])
				} else if h.itemKind != "" {
					call, discard = h.itemAction(expr)
				}
			} else {
				call, discard = h.receiverCall("app", expr)
			}
			if call == "" {
				return ""
			}
		}
		if discard {
			fmt.Fprintf(&b, "_ = %s\n", call)
		} else {
			fmt.Fprintf(&b, "if err:=%s;err!=nil{panic(err)}\n", call)
		}
		if direct {
			b.WriteString("}\n")
		}
	}
	return b.String()
}

func (h desktopListener) isBoundLabel(expr string) bool {
	if h.boundLabel == "" {
		return false
	}
	s := strings.TrimSuffix(strings.TrimSuffix(strings.Join(strings.Fields(expr), ""), ".to_string()"), ".to_owned()")
	return s == h.app+".label()"
}

func desktopEmission(method string) bool {
	switch method {
	case "emit", "emit_to", "emit_str", "emit_str_to", "emit_filter", "emit_str_filter":
		return true
	}
	return false
}

// Menu, tray and lifecycle callbacks can receive narrower handle interfaces.
// Keep the call's error behavior and look up the registry at dispatch time.
func registryCall(receiver, method string, args ...string) string {
	call := method + "(" + strings.Join(args, ",") + ")"
	if receiver == "events" {
		return "events." + call
	}
	return "func()error{events,err:=gourirt.EventsFor(" + receiver + ");if err!=nil{return err};return events." + call + "}()"
}

func (h desktopListener) receiverCall(receiver, expr string) (string, bool) {
	m := setupMethod.FindStringSubmatch(expr)
	if m == nil {
		return "", false
	}
	open := len(m[0]) - 1
	end, _ := matchBalanced(expr, open, '(', ')')
	if end <= open+1 || expr[end-1] != ')' {
		return "", false
	}
	a := menuArgs(expr[open+1 : end-1])
	switch m[1] {
	case "request_restart", "restart":
		if receiver == "app" && len(a) == 0 && end == len(expr) {
			return "gourirt." + rustIdentToGoPascal(m[1]) + "(app)", true
		}
	case "exit":
		if receiver == "app" && len(a) == 1 && end == len(expr) {
			if code, err := strconv.ParseInt(a[0], 10, 32); err == nil {
				return fmt.Sprintf("app.Exit(%d)", code), true
			}
		}
	default:
		if !desktopEmission(m[1]) {
			return "", false
		}
		raw := strings.HasPrefix(m[1], "emit_str")
		filtered := strings.HasSuffix(m[1], "_filter")
		var filter string
		if filtered {
			if len(a) != 3 {
				return "", false
			}
			filter = h.eventFilter(a[2])
			if filter == "" {
				return "", false
			}
			a = a[:2]
		}
		var target string
		if strings.HasSuffix(m[1], "_to") {
			if len(a) != 3 {
				return "", false
			}
			target = h.eventTarget(a[0])
			if h.isBoundLabel(a[0]) {
				target = h.boundLabel
			}
			if runLabel(a[0], h.sourceLabel) {
				target = "delivery.Label"
			}
			if target == "" {
				return "", false
			}
			a = a[1:]
		}
		tail, discard, ok := setupResult(expr, end)
		if !ok || tail != "" || len(a) != 2 {
			return "", false
		}
		event := h.label(a[0])
		if event == "" {
			return "", false
		}
		payload := a[1]
		var value string
		if h.boundValue != nil && !raw {
			value = h.boundValue(payload)
		}
		switch {
		case raw && h.native == nil:
			payload = h.label(payload)
		case h.isBoundLabel(payload):
			payload = h.boundLabel
		case value != "":
			payload = value
		case h.native != nil:
			payload = h.nativePayload(payload, raw)
		case h.tray && h.event != "_" && (payload == h.event || payload == "&"+h.event || payload == h.event+".clone()"):
			payload = "event"
		case h.isID(payload):
			payload = "id"
			if h.tray {
				payload = "event.ID"
			}
		case payload == "()":
			payload = "nil"
		case menuBool(payload):
		default:
			payload = h.label(payload)
		}
		if payload != "" {
			if filtered {
				return registryCall(receiver, rustIdentToGoPascal(m[1]), event, payload, filter), discard
			}
			if raw {
				if target == "" {
					return registryCall(receiver, "EmitStr", event, payload), discard
				}
				if strings.HasPrefix(target, `"`) || target == h.boundLabel || target == "delivery.Label" {
					target = "gourirt.EventTarget{Kind:gourirt.TargetAnyLabel,Label:" + target + "}"
				}
				return registryCall(receiver, "EmitStrTo", target, event, payload), discard
			}
			if target != "" {
				return fmt.Sprintf("gourirt.EmitTo(%s,%s,%s,%s)", receiver, target, event, payload), discard
			}
			return fmt.Sprintf("%s.Emit(%s,%s)", receiver, event, payload), discard
		}
	}
	return "", false
}

// Setup listeners run after the entire builder has been evaluated. Only a
// call on the application or its handle has the app-wide listener lifetime.
func (p *menuParser) setupListener(stmt string, lookup func(string) *setupStep) (string, *setupStep) {
	match := appMenuListener.FindStringIndex(stmt)
	if match == nil {
		return "", nil
	}
	target := strings.TrimSpace(stmt[:match[0]])
	win := lookup(target)
	if win == nil && !p.appRef(target) {
		return "", nil
	}
	open := match[1] - 1
	end, _ := matchBalanced(stmt, open, '(', ')')
	if end <= open+1 || stmt[end-1] != ')' || strings.TrimSpace(stmt[end:]) != "" {
		return "", nil
	}
	return p.menuHandler(stmt[open+1:end-1], win != nil), win
}

// Drop only app-wide listeners if a separate app handler in the builder is
// unresolved. The other startup work still has to run in its own order.
func withoutMenuListeners(steps []*setupStep) []*setupStep {
	kept := steps[:0]
	for _, step := range steps {
		if step.menuHandler != "" && step.handle == "" {
			continue
		}
		if step.tray != nil {
			step.tray.menuHandler = ""
		}
		step.present = withoutMenuListeners(step.present)
		step.absent = withoutMenuListeners(step.absent)
		kept = append(kept, step)
	}
	return kept
}

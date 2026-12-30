package migrate

import (
	"regexp"
	"strings"
)

var (
	trayEventCall = regexp.MustCompile(`\.\s*on_tray_icon_event\s*\(`)
	trayHandle    = regexp.MustCompile(`^\s*\.\s*app_handle\s*\(\s*\)\s*`)
)

// A tray callback's first parameter is the icon. In a callback on the
// app, that parameter is the AppHandle itself. Keep these receivers
// distinct, including when a block binds the icon's handle to a local.
func (b *pluginBuilder) trayHandler(expr string, icon bool) string {
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	args := eventClosure.FindStringSubmatch(expr)
	if args == nil || args[1] == "_" || args[2] == "" || args[1] == args[2] {
		return ""
	}
	body := strings.TrimSpace(expr[len(args[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	body = strings.TrimSpace(strings.TrimSuffix(body, ";"))
	h := desktopListener{pluginBuilder: b, app: args[1], event: args[2], tray: true, icon: icon}
	code := h.trayActions(body)
	if code == "" {
		return ""
	}
	return "func(app gourirt.TrayApp,event gourirt.TrayIconEvent){\n" + code + "\n}"
}

func (h desktopListener) trayActions(body string) string {
	body = h.bindTrayApp(body)
	before, body := h.trayPosition(body)
	if body == "" {
		return before
	}
	var condition string
	if pat, ok := singleEventPattern(body, h.event); ok {
		if h.event == "_" {
			return ""
		}
		condition = h.trayCondition(pat)
		if condition == "" {
			return ""
		}
		body = h.bindTrayApp(pat.body)
	}
	inside, body := h.trayPosition(body)
	code := inside
	if body != "" {
		actions := h.actions(body)
		if actions == "" {
			return ""
		}
		code += actions
	}
	if code == "" {
		return ""
	}
	if condition != "" {
		code = "if " + condition + "{\n" + code + "\n}\n"
	}
	return before + code
}

// A positioner update can precede a click filter or be conditional on it.
// Resolve both arguments. Replacing a call on another app or event would
// move later windows relative to the wrong icon.
func (h desktopListener) trayPosition(body string) (prefix, rest string) {
	if h.event == "_" || h.event == "" {
		return "", body
	}
	m := rustPluginCall.FindStringSubmatch(body)
	if m == nil || !strings.HasPrefix(body, m[0]) || h.scope.pluginPath(m[1]) != "tauri_plugin_positioner::on_tray_event" {
		return "", body
	}
	raw, end := setupArguments(body, len(m[0])-1)
	parts := menuArgs(raw)
	if end == 0 || len(parts) != 2 {
		return "", body
	}
	app := h.app
	if h.icon {
		app += ".app_handle()"
	}
	first := strings.Join(strings.Fields(parts[0]), "")
	second := strings.Join(strings.Fields(parts[1]), "")
	if strings.TrimPrefix(first, "&") != app || second != "&"+h.event {
		return "", body
	}
	tail := strings.TrimSpace(body[end:])
	if tail != "" && !strings.HasPrefix(tail, ";") {
		return "", body
	}
	return "if err:=tauriplugin.OnTrayEvent(app,event);err!=nil{panic(err)}\n", strings.TrimSpace(strings.TrimPrefix(tail, ";"))
}

// Recognize exactly one leading let app = tray.app_handle() binding.
// Never replace an identifier in a literal, an unrelated call, or a
// method on a different icon.
func (h *desktopListener) bindTrayApp(body string) string {
	if !h.icon {
		return body
	}
	decl := setupLet.FindStringSubmatch(body)
	if decl == nil || decl[1] == "_" || decl[1] == h.event {
		return body
	}
	expr, rest, ok := strings.Cut(body[len(decl[0]):], ";")
	if !ok {
		return body
	}
	s := strings.Join(strings.Fields(expr), "")
	if s != h.app+".app_handle()" && s != h.app+".app_handle().clone()" {
		return body
	}
	h.app, h.icon = decl[1], false
	return strings.TrimSpace(rest)
}

// Only match literal event variants and fields. An unhandled binding
// or guard could turn a right click or a mouse-down into an activation.
func (b *pluginBuilder) trayCondition(p eventPattern) string {
	path := b.scope.trayPath(p.variant)
	name, ok := strings.CutPrefix(path, "tauri::tray::TrayIconEvent::")
	if !ok {
		return ""
	}
	switch name {
	case "Click", "DoubleClick", "Enter", "Move", "Leave":
	default:
		return ""
	}
	tests := []string{"event.Type==gourirt.TrayIconEvent" + name}
	fields := menuArgs(p.fields)
	if len(fields) == 0 || fields[len(fields)-1] != ".." {
		return ""
	}
	seen := map[string]bool{}
	for _, f := range fields[:len(fields)-1] {
		key, raw, ok := strings.Cut(f, ":")
		key = strings.TrimSpace(key)
		if !ok || seen[key] {
			return ""
		}
		seen[key] = true
		value := b.scope.trayPath(strings.TrimSpace(raw))
		switch key {
		case "button":
			if name != "Click" && name != "DoubleClick" {
				return ""
			}
			v, ok := strings.CutPrefix(value, "tauri::tray::MouseButton::")
			if !ok || (v != "Left" && v != "Right" && v != "Middle") {
				return ""
			}
			tests = append(tests, "event.Button==gourirt.MouseButton"+v)
		case "button_state":
			if name != "Click" {
				return ""
			}
			v, ok := strings.CutPrefix(value, "tauri::tray::MouseButtonState::")
			if !ok || (v != "Up" && v != "Down") {
				return ""
			}
			tests = append(tests, "event.ButtonState==gourirt.MouseButtonState"+v)
		default:
			return ""
		}
	}
	return strings.Join(tests, " && ")
}

func (p *menuParser) setupTrayListener(stmt string) string {
	match := trayEventCall.FindStringIndex(stmt)
	if match == nil || !p.appRef(strings.TrimSpace(stmt[:match[0]])) {
		return ""
	}
	open := match[1] - 1
	end, _ := matchBalanced(stmt, open, '(', ')')
	if end <= open+1 || stmt[end-1] != ')' || strings.TrimSpace(stmt[end:]) != "" {
		return ""
	}
	return p.trayHandler(stmt[open+1:end-1], false)
}

func withoutTrayListeners(steps []*setupStep) []*setupStep {
	kept := steps[:0]
	for _, step := range steps {
		if step.trayHandler != "" {
			continue
		}
		if step.tray != nil {
			step.tray.eventHandler = ""
		}
		step.present = withoutTrayListeners(step.present)
		step.absent = withoutTrayListeners(step.absent)
		kept = append(kept, step)
	}
	return kept
}

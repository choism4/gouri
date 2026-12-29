package migrate

import (
	"fmt"
	"strings"
)

func runLabel(expr, name string) bool {
	if name == "" || name == "_" {
		return false
	}
	s := strings.TrimPrefix(strings.Join(strings.Fields(expr), ""), "&")
	return s == name || s == name+".as_str()" || s == name+".clone()" || s == name+".to_string()" || s == name+".to_owned()"
}

// Interpret the label as the one supplied with the event. A lookup by
// another (literal) label may intentionally address a different window.
func (b *pluginBuilder) runLabelCondition(expr, name string) string {
	for _, op := range []string{"==", "!="} {
		left, right, ok := strings.Cut(expr, op)
		if !ok || !runLabel(left, name) {
			continue
		}
		if label := b.label(right); label != "" {
			return "delivery.Label" + op + label
		}
	}
	return ""
}

func (b *pluginBuilder) runLabelBlock(body, label string) (string, string, bool) {
	if runIf.FindStringIndex(body) == nil || eventIfLet.MatchString(body) {
		return "", body, true
	}
	at := strings.IndexByte(maskRustLiterals(body), '{')
	if at < 0 {
		return "", "", false
	}
	cond := b.runLabelCondition(strings.TrimSpace(body[2:at]), label)
	block, tail, ok := eventBlock(body[at:])
	return cond, block, cond != "" && ok && (tail == "" || tail == ";")
}

func runDesktopFields(pattern eventPattern, app string) (label, value string, ok bool) {
	if pattern.form != '{' {
		return "", "", false
	}
	fields := menuArgs(strings.TrimSuffix(pattern.fields, ","))
	for i, field := range fields {
		if field == ".." && i == len(fields)-1 {
			break
		}
		key, name, renamed := strings.Cut(field, ":")
		key = strings.TrimSpace(key)
		if !renamed {
			key = strings.TrimSpace(strings.TrimPrefix(key, "ref "))
			name = key
		}
		name = strings.TrimSpace(name)
		if rest, ref := strings.CutPrefix(name, "ref "); ref {
			name = strings.TrimSpace(rest)
		}
		if name == "" || name == app && app != "_" {
			return "", "", false
		}
		switch key {
		case "label":
			if label != "" || !eventBinding.MatchString(name) {
				return "", "", false
			}
			label = name
		case "event":
			if value != "" {
				return "", "", false
			}
			value = name
		default:
			return "", "", false
		}
	}
	return label, value, value != "" && value != label && value != "_"
}

// A direct WindowEvent pattern selects the outer arm only when its
// inner event matches. Binding the whole event and matching it inside
// the body selects the outer arm even if the nested match does nothing.
func (b *pluginBuilder) runDesktopEvent(kind string, pattern eventPattern, app string) string {
	label, field, ok := runDesktopFields(pattern, app)
	if !ok {
		return ""
	}
	guard := ""
	if pattern.cfg != "" {
		guard += " && " + pattern.cfg
	}
	if pattern.guard != "" {
		cond := b.runLabelCondition(pattern.guard, label)
		if cond == "" {
			return ""
		}
		guard += " && " + cond
	}
	var code strings.Builder
	fmt.Fprintf(&code, "if delivery,ok:=event.(gourirt.RunEvent%s);ok%s{\n", kind, guard)
	nested := eventBinding.MatchString(field)
	var branches []eventPattern
	var inside string
	if nested {
		cond, body, ok := b.runLabelBlock(pattern.body, label)
		if !ok {
			return ""
		}
		inside = cond
		branches = eventArms(body, field)
		if len(branches) == 0 {
			return ""
		}
		if inside != "" {
			fmt.Fprintf(&code, "if %s{\n", inside)
		}
	} else {
		v, tail, ok := parseEventVariant(field)
		if !ok || tail != "" {
			return ""
		}
		v.body = pattern.body
		branches = []eventPattern{v}
	}
	for _, branch := range branches {
		arm, ok := b.desktopPattern(branch, kind == "WebviewEvent")
		if !ok || arm.api != "" && arm.api != "_" && (arm.api == app || arm.api == label) {
			return ""
		}
		if arm.values[app] != "" || arm.values[label] != "" {
			return ""
		}
		cond, body, ok := b.runLabelBlock(branch.body, label)
		if !ok {
			return ""
		}
		h := launchListener{pluginBuilder: b, app: app, args: "_", cwd: "_", sourceLabel: label, desktop: arm}
		actions := h.block(body, "")
		if actions == "" && body != "" {
			return ""
		}
		arm.writeMatch(&code, "delivery.Event", "", cond, actions, true)
	}
	if nested {
		if inside != "" {
			code.WriteString("}\n")
		}
		code.WriteString("return\n")
	}
	code.WriteString("}\n")
	return code.String()
}

// A match guard selects the outer run event. A check inside its body
// runs after selection, so a failed check must still consume the event.
func (b *pluginBuilder) runMenuEvent(kind string, pattern eventPattern, app string) string {
	if pattern.form != '(' || app == "_" {
		return ""
	}
	name := strings.TrimSpace(strings.TrimSuffix(pattern.fields, ","))
	if name == app {
		return ""
	}
	h := desktopListener{pluginBuilder: b, app: app, event: name, run: true, tray: kind == "TrayIconEvent"}
	var guards []string
	if !eventBinding.MatchString(name) {
		if !h.tray {
			return ""
		}
		nested, tail, ok := parseEventVariant(name)
		if !ok || nested.form != '{' || tail != "" {
			return ""
		}
		test := b.trayCondition(nested)
		if test == "" {
			return ""
		}
		guards = append(guards, test)
		h.event = "_"
	}
	if pattern.guard != "" {
		test := h.idGuard(pattern.guard)
		if test == "" {
			return ""
		}
		guards = append(guards, test)
	}
	body := strings.TrimSpace(strings.TrimSuffix(pattern.body, ";"))
	var actions string
	if h.tray {
		actions = h.trayActions(body)
	} else {
		actions = h.menuActions(body)
	}
	if actions == "" && body != "" {
		return ""
	}
	var code strings.Builder
	cfg := ""
	if pattern.cfg != "" {
		cfg = " && " + pattern.cfg
	}
	fmt.Fprintf(&code, "if delivery,ok:=event.(gourirt.RunEvent%s);ok%s{\n", kind, cfg)
	if h.tray {
		code.WriteString("event:=delivery.Event\nid:=event.ID\n")
	} else {
		code.WriteString("id:=delivery.ID\n")
	}
	code.WriteString("_ = id\n")
	if len(guards) > 0 {
		fmt.Fprintf(&code, "if %s{\n", strings.Join(guards, " && "))
	}
	code.WriteString(actions)
	code.WriteString("\nreturn\n")
	if len(guards) > 0 {
		code.WriteString("}\n")
	}
	code.WriteString("}\n")
	return code.String()
}

package migrate

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/globalhotkey"
)

func (b *pluginBuilder) shortcutOption(method, arg string) (string, bool) {
	switch method {
	case "with_shortcut":
		if value := b.shortcutName(arg); value != "" {
			return "tauriplugin.Shortcuts(" + value + ")", true
		}
	case "with_shortcuts":
		if list, ok := listValues(arg, b.shortcutName); ok {
			return "tauriplugin.Shortcuts(" + strings.Join(list, ", ") + ")", true
		}
	case "with_handler":
		if callback := b.shortcutCallback(arg); callback != "" {
			return "tauriplugin.OnShortcutEvent(" + callback + ")", true
		}
		b.shortcutHandler = true
		return "", arg != ""
	}
	return "", false
}

// The plugin's state belongs to the manager. Keep the operation in its
// original setup branch, after any plugin installed during that callback.
var shortcutSetupCall = regexp.MustCompile(`\.\s*global_shortcut\s*\(`)

func (p *setupParser) shortcutMethod(expr string) (string, string, int) {
	if !p.hasShortcuts {
		return "", "", 0
	}
	root := setupPluginReceiver.FindStringSubmatch(expr)
	if root == nil || root[1] != p.app {
		return "", "", 0
	}
	method, arg, end := setupNextMethod(expr, len(root[0]))
	if method != "global_shortcut" || arg != "" {
		return "", "", 0
	}
	return setupNextMethod(expr, end)
}

func (p *setupParser) shortcutStatement(stmt string) string {
	method, arg, end := p.shortcutMethod(stmt)
	if end == 0 {
		return ""
	}
	tail, drop, ok := setupResult(stmt, end)
	if !ok || tail != "" {
		return ""
	}
	var call string
	switch method {
	case "register", "unregister":
		key := p.shortcutName(arg)
		if key == "" {
			return ""
		}
		if method == "register" {
			call = "RegisterShortcut(app," + key + ",nil)"
		} else {
			call = "UnregisterShortcut(app," + key + ")"
		}
	case "register_multiple", "unregister_multiple":
		list, ok := listValues(arg, p.shortcutName)
		if !ok {
			return ""
		}
		keys := "[]string{" + strings.Join(list, ",") + "}"
		if method == "register_multiple" {
			call = "RegisterShortcuts(app," + keys + ",nil)"
		} else {
			call = "UnregisterShortcuts(app," + keys + ")"
		}
	case "on_shortcut", "on_shortcuts":
		// Only the first top-level comma separates the key from the
		// closure. A bitwise OR of modifiers can precede the closure bars.
		parts := splitTopLevel(arg, ',')
		if len(parts) < 2 {
			return ""
		}
		comma := len(parts[0])
		name := strings.TrimSpace(parts[0])
		var names []string
		if method == "on_shortcut" {
			key := p.shortcutName(name)
			if key == "" {
				return ""
			}
			names = []string{key}
		} else {
			list, ok := listValues(name, p.shortcutName)
			if !ok {
				return ""
			}
			names = list
		}
		callback := p.shortcutCallback(arg[comma+1:])
		if callback == "" {
			return ""
		}
		call = "RegisterShortcutEvents(app,[]string{" + strings.Join(names, ",") + "}," + callback + ")"
	case "unregister_all":
		if arg != "" {
			return ""
		}
		call = "UnregisterAllShortcuts(app)"
	default:
		return ""
	}
	if drop {
		return "_=tauriplugin." + call + "\n"
	}
	return "if err:=tauriplugin." + call + ";err!=nil{return err}\n"
}

func (p *setupParser) shortcutCondition(expr string, step *setupStep) bool {
	expr, negate := strings.CutPrefix(strings.TrimSpace(expr), "!")
	expr = strings.TrimSpace(expr)
	method, arg, end := p.shortcutMethod(expr)
	if method != "is_registered" || end != len(expr) {
		return false
	}
	key := p.shortcutName(arg)
	if key == "" {
		return false
	}
	name := "registered" + strconv.Itoa(step.id)
	step.guardSetup = name + ",err:=tauriplugin.IsShortcutRegistered(app," + key + ");if err!=nil{return err}\n"
	step.guard = name
	if negate {
		step.guard = "!" + name
	}
	return true
}

// Resolve the app and windows when the OS delivers the shortcut. A
// per-key handler runs before the plugin-wide handler for the same event.
type shortcutListener struct{ key, event string }

func (b *pluginBuilder) shortcutCallback(expr string) string {
	expr = strings.TrimSpace(expr)
	m := instanceClosure.FindStringSubmatch(expr)
	if m == nil || m[1] == "_" || m[1] == m[2] || m[1] == m[3] || m[2] != "_" && m[2] == m[3] {
		return ""
	}
	body := strings.TrimSpace(expr[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	h := launchListener{pluginBuilder: b, app: m[1], args: "_", cwd: "_", shortcut: &shortcutListener{key: m[2], event: m[3]}}
	actions := h.block(body, "")
	if actions == "" {
		return ""
	}
	return `func(manager tauriplugin.Manager,shortcut tauriplugin.ShortcutEvent){
 app,err:=gourirt.AppHandleFor(manager)
 if err!=nil{panic(err)}
 ` + actions + "\n}"
}

const shortcutCrate = "tauri_plugin_global_shortcut::"

// Shortcut::new and Shortcut::matches both receive a keyboard_types Code.
// A text shortcut can use "K" for KeyK, but a Code must be the enum
// variant itself. Reuse the runtime parser for ordering and spelling.
func (b *pluginBuilder) typedShortcut(modifiers, code string) string {
	code = strings.TrimPrefix(strings.TrimSpace(code), "&")
	path := strings.TrimPrefix(b.scope.pluginPath(strings.TrimSpace(code)), "::")
	key, ok := strings.CutPrefix(path, shortcutCrate+"Code::")
	if !ok || key == "" {
		return ""
	}
	var parts []string
	modifiers = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(modifiers), "&"))
	if modifiers != "" {
		for _, piece := range strings.Split(modifiers, "|") {
			part := strings.TrimPrefix(b.scope.pluginPath(strings.TrimSpace(piece)), "::")
			name, ok := strings.CutPrefix(part, shortcutCrate+"Modifiers::")
			if !ok {
				return ""
			}
			switch name {
			case "empty()":
			case "CONTROL", "ALT", "SHIFT", "SUPER":
				parts = append(parts, name)
			default:
				return ""
			}
		}
	}
	hotkey, err := globalhotkey.Parse(strings.Join(append(parts, key), "+"))
	if err != nil || hotkey.Key.String() != key {
		return ""
	}
	return strconv.Quote(hotkey.String())
}

func (b *pluginBuilder) shortcutName(expr string) string {
	if name := b.label(expr); name != "" {
		return name
	}
	constructor, arg, ok := b.call(strings.TrimSpace(expr))
	if !ok || strings.TrimPrefix(constructor, "::") != shortcutCrate+"Shortcut::new" {
		return ""
	}
	args := menuArgs(arg)
	if len(args) != 2 {
		return ""
	}
	mods := ""
	if args[0] != "None" {
		name, value, ok := b.call(args[0])
		if !ok || name != "Some" || value == "" {
			return ""
		}
		mods = value
	}
	return b.typedShortcut(mods, args[1])
}

func (h launchListener) shortcutTest(expr string) string {
	var conditions []string
	for _, part := range strings.Split(expr, "&&") {
		test := h.shortcutPredicate(strings.TrimSpace(part))
		if test == "" {
			return ""
		}
		conditions = append(conditions, test)
	}
	return strings.Join(conditions, " && ")
}

func (h launchListener) shortcutPredicate(expr string) string {
	if name, pos := readIdent(expr, 0); name != "" && name != "_" && name == h.shortcut.key {
		method, arg, end := setupNextMethod(expr, pos)
		args := menuArgs(arg)
		if method != "matches" || end != len(expr) || len(args) != 2 {
			return ""
		}
		if key := h.typedShortcut(args[0], args[1]); key != "" {
			return "shortcut.Shortcut==" + key
		}
		return ""
	}

	if h.shortcut.event == "_" {
		return ""
	}
	lhs, rhs, negated := strings.Cut(expr, "!=")
	if !negated {
		var ok bool
		lhs, rhs, ok = strings.Cut(expr, "==")
		if !ok {
			return ""
		}
	}
	s := strings.Join(strings.Fields(lhs), "")
	if s != h.shortcut.event+".state()" && s != h.shortcut.event+".state" {
		return ""
	}
	state := strings.TrimPrefix(h.scope.pluginPath(strings.TrimSpace(rhs)), "::")
	switch state {
	case "tauri_plugin_global_shortcut::ShortcutState::Pressed", "tauri_plugin_global_shortcut::ShortcutState::Released":
		if strings.HasSuffix(state, "::Released") != negated {
			return "!shortcut.Pressed"
		}
		return "shortcut.Pressed"
	}
	return ""
}

func (h launchListener) shortcutValue(expr string) string {
	s := strings.TrimPrefix(strings.Join(strings.Fields(expr), ""), "&")
	if key := h.shortcut.key; key != "_" {
		switch s {
		case key + ".to_string()":
			return "shortcut.Shortcut"
		case key + ".id()":
			return "shortcut.ID"
		}
	}
	if e := h.shortcut.event; e != "_" && (s == e+".id" || s == e+".id()") {
		return "shortcut.ID"
	}
	if v := h.shortcutTest(expr); v != "" {
		return v
	}
	if menuBool(expr) {
		return expr
	}
	return h.label(expr)
}

func (h launchListener) shortcutBranch(body, window string) (string, string) {
	open := strings.IndexByte(maskRustLiterals(body), '{')
	if open < 0 {
		return "", ""
	}
	test := h.shortcutTest(strings.TrimSpace(body[2:open]))
	then, rest, ok := eventBlock(body[open:])
	if !ok || test == "" {
		return "", ""
	}
	yes := h.block(then, window)
	if yes == "" {
		return "", ""
	}
	code := "if " + test + "{\n" + yes + "}"
	if tail, found := strings.CutPrefix(rest, "else"); found {
		other, after, valid := eventBlock(strings.TrimSpace(tail))
		if !valid {
			return "", ""
		}
		no := h.block(other, window)
		if no == "" {
			return "", ""
		}
		code += "else{\n" + no + "}"
		rest = after
	}
	return code + "\n", strings.TrimSpace(strings.TrimPrefix(rest, ";"))
}

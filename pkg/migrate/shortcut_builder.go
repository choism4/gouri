package migrate

import (
	"regexp"
	"strconv"
	"strings"
)

func (b *pluginBuilder) shortcutOption(method, arg string) (string, bool) {
	switch method {
	case "with_shortcut":
		if value := b.label(arg); value != "" {
			return "tauriplugin.Shortcuts(" + value + ")", true
		}
	case "with_shortcuts":
		if list := b.listOption("Shortcuts", arg); list != "" {
			return list, true
		}
	case "with_handler":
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
		key := p.label(arg)
		if key == "" {
			return ""
		}
		if method == "register" {
			call = "RegisterShortcut(app," + key + ",nil)"
		} else {
			call = "UnregisterShortcut(app," + key + ")"
		}
	case "register_multiple", "unregister_multiple":
		list, ok := p.listValues(arg)
		if !ok {
			return ""
		}
		keys := "[]string{" + strings.Join(list, ",") + "}"
		if method == "register_multiple" {
			call = "RegisterShortcuts(app," + keys + ",nil)"
		} else {
			call = "UnregisterShortcuts(app," + keys + ")"
		}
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
	key := p.label(arg)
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

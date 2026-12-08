package linux

import (
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

func cloneMenuItems(items []core.MenuItem) []core.MenuItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]core.MenuItem, len(items))
	for i, item := range items {
		out[i] = item
		if item.Enabled != nil {
			v := *item.Enabled
			out[i].Enabled = &v
		}
		if len(item.Submenu) > 0 {
			out[i].Submenu = cloneMenuItems(item.Submenu)
		}
	}
	return out
}

// parseGTKAccelerator converts a cross-platform Gouri accelerator string
// (e.g., "CmdOrCtrl+S", "Shift+Ctrl+Z", "Alt+F4") into a GTK accelerator string
// suitable for gtk_accelerator_parse (e.g., "<Control>s", "<Shift><Control>z").
func parseGTKAccelerator(accel string) string {
	trimmed := strings.TrimSpace(accel)
	if trimmed == "" {
		return ""
	}

	var modTokens []string
	var keyToken string

	switch {
	case trimmed == "+":
		keyToken = "+"
	case strings.HasSuffix(trimmed, "++"):
		prefix := strings.TrimSuffix(trimmed, "++")
		if prefix != "" {
			modTokens = strings.Split(prefix, "+")
		}
		keyToken = "+"
	default:
		parts := strings.Split(trimmed, "+")
		if len(parts) > 1 {
			modTokens = parts[:len(parts)-1]
		}
		keyToken = parts[len(parts)-1]
	}

	var b strings.Builder
	var seenCtrl, seenShift, seenAlt, seenSuper bool
	for _, tok := range modTokens {
		switch strings.ToLower(strings.TrimSpace(tok)) {
		case "cmdorctrl", "commandorcontrol", "ctrl", "control", "cmd", "command":
			if !seenCtrl {
				b.WriteString("<Control>")
				seenCtrl = true
			}
		case "shift":
			if !seenShift {
				b.WriteString("<Shift>")
				seenShift = true
			}
		case "alt", "option":
			if !seenAlt {
				b.WriteString("<Alt>")
				seenAlt = true
			}
		case "super", "meta":
			if !seenSuper {
				b.WriteString("<Super>")
				seenSuper = true
			}
		}
	}

	key := normalizeGTKKeyName(keyToken)
	if key == "" {
		return ""
	}
	b.WriteString(key)
	return b.String()
}

func normalizeGTKKeyName(token string) string {
	t := strings.TrimSpace(token)
	if t == "" {
		return ""
	}
	lower := strings.ToLower(t)
	switch lower {
	case "enter", "return":
		return "Return"
	case "escape", "esc":
		return "Escape"
	case "backspace":
		return "BackSpace"
	case "delete", "del":
		return "Delete"
	case "tab":
		return "Tab"
	case "space":
		return "space"
	case "up", "arrowup":
		return "Up"
	case "down", "arrowdown":
		return "Down"
	case "left", "arrowleft":
		return "Left"
	case "right", "arrowright":
		return "Right"
	case "home":
		return "Home"
	case "end":
		return "End"
	case "pageup":
		return "Page_Up"
	case "pagedown":
		return "Page_Down"
	case "plus", "+":
		return "plus"
	case "minus", "-":
		return "minus"
	case "comma", ",":
		return "comma"
	case "period", ".":
		return "period"
	case "slash", "/":
		return "slash"
	}
	if strings.HasPrefix(lower, "f") && len(lower) >= 2 && len(lower) <= 3 {
		return strings.ToUpper(lower)
	}
	if len(t) == 1 {
		return strings.ToLower(t)
	}
	return t
}

// gtkEditingCommand maps an edit menu role to the WebKit editing command the
// item runs on its window's web view. GTK 3 has no undo/redo key binding for
// a web view and no action for edit menu items, so muda runs
// webkit_web_view_execute_editing_command for all of them.
func gtkEditingCommand(role string) (string, bool) {
	switch role {
	case "undo":
		return "Undo", true
	case "redo":
		return "Redo", true
	case "cut":
		return "Cut", true
	case "copy":
		return "Copy", true
	case "paste":
		return "Paste", true
	case "selectall":
		return "SelectAll", true
	}
	return "", false
}

// gtkMenuItemAccelerator returns the GTK accelerator for a menu item and
// whether it must be registered on the window's accel group. Copy, Cut, Paste
// and SelectAll only display their accelerator: the web view already handles
// those keys, and a registered accelerator would re-activate the item for the
// key sequence it sends (muda's predefined edit items do the same). Undo and
// Redo have no web view key binding on GTK 3, so they are registered.
func gtkMenuItemAccelerator(role, accelerator string) (gtkAccel string, register bool) {
	if strings.TrimSpace(accelerator) == "" {
		switch role {
		case "undo":
			accelerator = "CmdOrCtrl+Z"
		case "redo":
			accelerator = "CmdOrCtrl+Y"
		case "cut":
			accelerator = "CmdOrCtrl+X"
		case "copy":
			accelerator = "CmdOrCtrl+C"
		case "paste":
			accelerator = "CmdOrCtrl+V"
		case "selectall":
			accelerator = "CmdOrCtrl+A"
		case "minimize":
			accelerator = "CmdOrCtrl+M"
		}
	}
	gtkAccel = parseGTKAccelerator(accelerator)
	if gtkAccel == "" {
		return "", false
	}
	switch role {
	case "cut", "copy", "paste", "selectall":
		return gtkAccel, false
	}
	return gtkAccel, true
}

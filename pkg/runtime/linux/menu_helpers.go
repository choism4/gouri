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
// item runs on its window's web view. GTK 3 gives a web view no undo/redo key
// binding and edit menu items no action of their own. muda leaves Undo and
// Redo unsupported on Linux; Gouri runs them, like Cut/Copy/Paste/SelectAll,
// through webkit_web_view_execute_editing_command so the roles work in the
// page.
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

// linuxMenuActionRoles are the roles dispatchMenuAction performs on Linux.
// The rest (about, hide, hideOthers, showAll, services, ...) are macOS
// application-menu roles with no GTK equivalent; muda creates no item for
// them on GTK.
var linuxMenuActionRoles = map[string]bool{
	"quit": true, "close": true, "minimize": true, "zoom": true, "togglefullscreen": true,
	"undo": true, "redo": true, "cut": true, "copy": true, "paste": true, "selectall": true,
}

// gtkMenuItemAccelerator returns the GTK accelerator for a menu item and
// whether it must be registered on the window's accel group. Items whose
// role does nothing on Linux (and that carry no ID for the menu handler)
// get none, so DefaultMenu's Cmd+H / Alt+Cmd+H do not swallow Ctrl+H and
// Alt+Ctrl+H from the page. Copy, Cut, Paste and SelectAll only display
// their accelerator: the web view already handles those keys, and a
// registered accelerator would re-activate the item for the key sequence it
// sends. Undo and Redo have no web view key binding on GTK 3, so they are
// registered.
func gtkMenuItemAccelerator(role, accelerator string, hasID bool) (gtkAccel string, register bool) {
	if role != "" && !linuxMenuActionRoles[role] && !hasID {
		return "", false
	}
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

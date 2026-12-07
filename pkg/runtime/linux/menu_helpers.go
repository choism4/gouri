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

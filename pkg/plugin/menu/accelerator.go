package menu

import (
	"strconv"
	"strings"
)

// Modifiers represents platform-neutral keyboard modifier flags for a menu accelerator.
type Modifiers uint32

const (
	ModShift Modifiers = 1 << iota
	ModControl
	ModAlt
	ModSuper
	ModCommandOrControl
)

// ParsedAccelerator holds the normalized modifier bitmask and key token parsed
// from a Tauri-style accelerator string such as "CommandOrControl+Shift+S".
type ParsedAccelerator struct {
	Raw       string
	Modifiers Modifiers
	Key       string
}

// ParseAccelerator parses a cross-platform accelerator string (e.g. "CmdOrCtrl+S",
// "CommandOrControl+Shift+Z", "Alt+F4", "Cmd++") into modifiers and a normalized key token.
func ParseAccelerator(accel string) ParsedAccelerator {
	trimmed := strings.TrimSpace(accel)
	if trimmed == "" {
		return ParsedAccelerator{}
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

	var mods Modifiers
	for _, tok := range modTokens {
		switch strings.ToLower(strings.TrimSpace(tok)) {
		case "cmdorctrl", "commandorcontrol":
			mods |= ModCommandOrControl
		case "cmd", "command", "super", "meta":
			mods |= ModSuper
		case "shift":
			mods |= ModShift
		case "alt", "option":
			mods |= ModAlt
		case "ctrl", "control":
			mods |= ModControl
		}
	}

	return ParsedAccelerator{
		Raw:       trimmed,
		Modifiers: mods,
		Key:       normalizeKeyToken(keyToken),
	}
}

func normalizeKeyToken(token string) string {
	t := strings.TrimSpace(token)
	if t == "" {
		return ""
	}
	lower := strings.ToLower(t)
	switch lower {
	case "enter", "return":
		return "Enter"
	case "escape", "esc":
		return "Escape"
	case "backspace":
		return "Backspace"
	case "delete", "del":
		return "Delete"
	case "tab":
		return "Tab"
	case "space", " ":
		return "Space"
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
		return "PageUp"
	case "pagedown":
		return "PageDown"
	case "plus":
		return "+"
	case "minus":
		return "-"
	case "comma":
		return ","
	case "period":
		return "."
	case "slash":
		return "/"
	}
	if strings.HasPrefix(lower, "f") && len(lower) >= 2 && len(lower) <= 3 {
		if n, err := strconv.Atoi(lower[1:]); err == nil && n >= 1 && n <= 24 {
			return "F" + strconv.Itoa(n)
		}
	}
	if len(t) == 1 {
		return strings.ToUpper(t)
	}
	return t
}

package windows

import (
	"fmt"
	"strings"
)

// MenuAccelerator is a menu shortcut expressed as a Win32 virtual key plus modifiers.
type MenuAccelerator struct {
	Ctrl  bool
	Shift bool
	Alt   bool
	VK    uint16
}

// ACCEL.fVirt flags (winuser.h).
const (
	accelFVirtKey = 0x01
	accelFShift   = 0x04
	accelFControl = 0x08
	accelFAlt     = 0x10
	vkControl     = 0x11
	vkShift       = 0x10
	vkMenu        = 0x12
	accelMaxCmdID = 0xFFFF
)

// FVirt returns the ACCEL.fVirt bits for a.
func (a MenuAccelerator) FVirt() byte {
	f := byte(accelFVirtKey)
	if a.Ctrl {
		f |= accelFControl
	}
	if a.Shift {
		f |= accelFShift
	}
	if a.Alt {
		f |= accelFAlt
	}
	return f
}

// ParseMenuAccelerator parses a Tauri accelerator string ("CmdOrCtrl+Shift+K",
// "Alt+F4", "Ctrl+=") into a Win32 accelerator, following muda's Windows mapping:
// CmdOrCtrl/CommandOrControl and Ctrl/Control map to Ctrl. Windows accelerator
// tables cannot express the Windows key, so Super/Cmd/Meta are rejected.
func ParseMenuAccelerator(accel string) (MenuAccelerator, error) {
	raw := strings.TrimSpace(accel)
	if raw == "" {
		return MenuAccelerator{}, fmt.Errorf("empty accelerator")
	}
	var mods []string
	var key string
	if strings.HasSuffix(raw, "++") || raw == "+" {
		key = "+"
		if prefix := strings.TrimSuffix(strings.TrimSuffix(raw, "+"), "+"); prefix != "" {
			mods = strings.Split(prefix, "+")
		}
	} else {
		parts := strings.Split(raw, "+")
		key = parts[len(parts)-1]
		mods = parts[:len(parts)-1]
	}
	var out MenuAccelerator
	for _, m := range mods {
		switch strings.ToLower(strings.TrimSpace(m)) {
		case "cmdorctrl", "commandorcontrol", "ctrl", "control":
			out.Ctrl = true
		case "shift":
			out.Shift = true
		case "alt", "option":
			out.Alt = true
		case "cmd", "command", "super", "meta", "win":
			return MenuAccelerator{}, fmt.Errorf("accelerator %q: the %s modifier is not supported in Windows menus", raw, strings.TrimSpace(m))
		default:
			return MenuAccelerator{}, fmt.Errorf("accelerator %q: unknown modifier %q", raw, strings.TrimSpace(m))
		}
	}
	vk, ok := acceleratorKeyVK(strings.TrimSpace(key))
	if !ok {
		return MenuAccelerator{}, fmt.Errorf("accelerator %q: unsupported key %q", raw, key)
	}
	out.VK = vk
	return out, nil
}

func acceleratorKeyVK(key string) (uint16, bool) {
	if key == "" {
		return 0, false
	}
	upper := strings.ToUpper(key)
	upper = strings.TrimPrefix(upper, "KEY")
	if len(upper) == 1 {
		c := upper[0]
		switch {
		case c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			return uint16(c), true
		}
	}
	if strings.HasPrefix(upper, "DIGIT") && len(upper) == 6 && upper[5] >= '0' && upper[5] <= '9' {
		return uint16(upper[5]), true
	}
	if len(upper) >= 2 && upper[0] == 'F' {
		n := 0
		for _, ch := range upper[1:] {
			if ch < '0' || ch > '9' {
				n = -1
				break
			}
			n = n*10 + int(ch-'0')
		}
		if n >= 1 && n <= 24 {
			return uint16(0x70 + n - 1), true
		}
	}
	switch upper {
	case "ENTER", "RETURN":
		return 0x0D, true
	case "ESCAPE", "ESC":
		return 0x1B, true
	case "BACKSPACE":
		return 0x08, true
	case "DELETE", "DEL":
		return 0x2E, true
	case "INSERT":
		return 0x2D, true
	case "TAB":
		return 0x09, true
	case "SPACE":
		return 0x20, true
	case "UP", "ARROWUP":
		return 0x26, true
	case "DOWN", "ARROWDOWN":
		return 0x28, true
	case "LEFT", "ARROWLEFT":
		return 0x25, true
	case "RIGHT", "ARROWRIGHT":
		return 0x27, true
	case "HOME":
		return 0x24, true
	case "END":
		return 0x23, true
	case "PAGEUP":
		return 0x21, true
	case "PAGEDOWN":
		return 0x22, true
	case "+", "=", "PLUS", "EQUAL":
		return 0xBB, true // VK_OEM_PLUS
	case "-", "MINUS":
		return 0xBD, true
	case ",", "COMMA":
		return 0xBC, true
	case ".", "PERIOD":
		return 0xBE, true
	case ";", "SEMICOLON":
		return 0xBA, true
	case "/", "SLASH":
		return 0xBF, true
	case "`", "BACKQUOTE":
		return 0xC0, true
	case "[", "BRACKETLEFT":
		return 0xDB, true
	case "\\", "BACKSLASH":
		return 0xDC, true
	case "]", "BRACKETRIGHT":
		return 0xDD, true
	case "'", "QUOTE":
		return 0xDE, true
	}
	return 0, false
}

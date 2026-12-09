package windows

import "fmt"

// FLASHWINFO dwFlags.
const (
	flashwStop      = 0x0
	flashwCaption   = 0x1
	flashwTray      = 0x2
	flashwAll       = flashwCaption | flashwTray
	flashwTimerNoFG = 0xC
)

// ComputeFlashInfo maps a plugin.WindowAttentionController kind to the
// FlashWindowEx flags and count tao uses: "critical" flashes caption and
// taskbar button until the window comes to the foreground, "informational"
// flashes the taskbar button until then, and "" stops flashing.
func ComputeFlashInfo(kind string) (flags, count uint32, err error) {
	switch kind {
	case "":
		return flashwStop, 0, nil
	case "critical":
		return flashwAll | flashwTimerNoFG, ^uint32(0), nil
	case "informational":
		return flashwTray | flashwTimerNoFG, 0, nil
	default:
		return 0, 0, fmt.Errorf("windows: unknown user attention kind %q", kind)
	}
}

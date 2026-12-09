package windows

import (
	"fmt"
	"log/slog"
	"math"
	"strings"
)

// DragDropPosition represents a 2D cursor position during a native OS file drag-and-drop operation.
type DragDropPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// DragDropPayload is the standardized event payload emitted for tauri://drag-drop events.
type DragDropPayload struct {
	Paths    []string         `json:"paths"`
	Position DragDropPosition `json:"position"`
}

// ParseWMSize extracts client width and height from a Win32 WM_SIZE message
// and indicates whether a tauri://resize event should be emitted.
func ParseWMSize(wParam, lParam uintptr) (width, height int, emit bool) {
	if wParam == SIZE_MINIMIZED {
		return 0, 0, false
	}
	width = int(uint16(lParam & 0xFFFF))
	height = int(uint16((lParam >> 16) & 0xFFFF))
	if width <= 0 || height <= 0 {
		return width, height, false
	}
	return width, height, true
}

// ParseWMMove extracts signed client-area screen coordinates (x, y) from a Win32 WM_MOVE lParam.
func ParseWMMove(lParam uintptr) (x, y int) {
	x = int(int16(uint16(lParam & 0xFFFF)))
	y = int(int16(uint16((lParam >> 16) & 0xFFFF)))
	return x, y
}

// WindowChrome holds the window flags that decide the Win32 frame style, as
// tao's WindowFlags do: each flag is independent, so a fixed-size window can
// still be maximizable.
type WindowChrome struct {
	Decorated   bool
	Resizable   bool
	Maximizable bool
	Minimizable bool
}

// ComputeChromeStyle returns style with the frame bits set from c. A decorated
// window gets a caption and system menu, plus a sizing border and minimize /
// maximize boxes per flag. An undecorated window is a borderless popup.
func ComputeChromeStyle(style uint32, c WindowChrome) uint32 {
	chromeMask := uint32(WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX | WS_MAXIMIZEBOX | WS_THICKFRAME)
	if !c.Decorated {
		return (style &^ chromeMask) | WS_POPUP
	}
	next := (style &^ (WS_POPUP | chromeMask)) | WS_CAPTION | WS_SYSMENU
	if c.Resizable {
		next |= WS_THICKFRAME
	}
	if c.Maximizable {
		next |= WS_MAXIMIZEBOX
	}
	if c.Minimizable {
		next |= WS_MINIMIZEBOX
	}
	return next
}

// ComputeCenteredPosition computes the top-left coordinates to center a (winW x winH) window
// inside the given monitor work-area rectangle.
func ComputeCenteredPosition(workLeft, workTop, workRight, workBottom, winW, winH int32) (int32, int32) {
	areaW := workRight - workLeft
	areaH := workBottom - workTop
	x := workLeft + (areaW-winW)/2
	y := workTop + (areaH-winH)/2
	return x, y
}

// NormalizeWindowTheme validates and normalizes a window theme string ("dark", "light", or "").
// Returns darkMode=1 for dark, darkMode=0 for light/system default.
func NormalizeWindowTheme(theme string) (darkMode uint32, normalized string, err error) {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "dark":
		return 1, "dark", nil
	case "light":
		return 0, "light", nil
	case "":
		return 0, "", nil
	default:
		return 0, "", fmt.Errorf("windows: invalid window theme %q (want \"dark\", \"light\", or \"\")", theme)
	}
}

// ScaleFactorFromDPI converts a Win32 window DPI value into a display scale factor (defaulting to 1.0).
func ScaleFactorFromDPI(dpi uint32) float64 {
	if dpi == 0 {
		return 1.0
	}
	return float64(dpi) / 96.0
}

func callBoolCallbackSafe(logger *slog.Logger, event string, fallback bool, fn func() bool) (res bool) {
	res = fallback
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Error(event, "panic", fmt.Sprintf("%v", r))
			}
			res = fallback
		}
	}()
	return fn()
}

// LogicalToPhysical converts a logical (96-DPI) length into physical pixels at dpi,
// rounding to the nearest pixel. Creation-time WindowOptions sizes are logical and
// are scaled with this; runtime getters, setters and events are physical pixels.
func LogicalToPhysical(v int, dpi uint32) int {
	if dpi == 0 || dpi == 96 {
		return v
	}
	return int(math.Round(float64(v) * float64(dpi) / 96.0))
}

// PhysicalToLogical converts physical pixels at dpi back into logical (96-DPI) units.
func PhysicalToLogical(v int, dpi uint32) int {
	if dpi == 0 || dpi == 96 {
		return v
	}
	return int(math.Round(float64(v) * 96.0 / float64(dpi)))
}

// ParseWMDPIChanged extracts the new DPI from a WM_DPICHANGED wParam (LOWORD = X DPI).
func ParseWMDPIChanged(wParam uintptr) uint32 {
	return uint32(wParam & 0xFFFF)
}

// MakePointsLParam packs screen coordinates into an LPARAM the way MAKELPARAM does
// for WM_NC* mouse messages (low word X, high word Y, each a signed 16-bit value).
func MakePointsLParam(x, y int32) uintptr {
	return uintptr(uint32(uint16(int16(x))) | uint32(uint16(int16(y)))<<16)
}

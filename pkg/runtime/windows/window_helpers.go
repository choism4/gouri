package windows

import (
	"fmt"
	"log/slog"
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

// ComputeNextResizableStyle updates Win32 window style flags to enable or disable resizing.
func ComputeNextResizableStyle(style uint32, resizable bool) uint32 {
	if resizable {
		return style | WS_THICKFRAME | WS_MAXIMIZEBOX
	}
	return style &^ (WS_THICKFRAME | WS_MAXIMIZEBOX)
}

// ComputeNextDecorationsStyle updates Win32 window style flags to enable or disable native window chrome.
func ComputeNextDecorationsStyle(style uint32, decorations bool, resizable bool) uint32 {
	chromeMask := uint32(WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX | WS_MAXIMIZEBOX | WS_THICKFRAME)
	if decorations {
		next := (style &^ WS_POPUP) | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX
		if resizable {
			next |= WS_THICKFRAME | WS_MAXIMIZEBOX
		} else {
			next &^= (WS_THICKFRAME | WS_MAXIMIZEBOX)
		}
		return next
	}
	return (style &^ chromeMask) | WS_POPUP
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

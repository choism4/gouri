package linux

import (
	"fmt"
	"log/slog"
	"net/url"
	"strings"
)

const (
	// GDK window state bitmask flags (gdk/gdkevents.h).
	gdkWindowStateWithdrawn  uint32 = 1 << 0
	gdkWindowStateIconified  uint32 = 1 << 1
	gdkWindowStateMaximized  uint32 = 1 << 2
	gdkWindowStateSticky     uint32 = 1 << 3
	gdkWindowStateFullscreen uint32 = 1 << 4

	// GTK drag-and-drop constants.
	gtkDestDefaultAll int32 = 7 // GTK_DEST_DEFAULT_MOTION | HIGHLIGHT | DROP
	gdkActionCopy     int32 = 1 << 1

	// GLib G_TYPE_BOOLEAN fundamental type (5 << 2 = 20).
	gTypeBoolean uintptr = 5 << 2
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

// ParseTextURIList parses an RFC 2483 text/uri-list payload (as delivered by GTK3
// drag-data-received) into local filesystem paths. Comments (#) and non-file URIs are ignored.
func ParseTextURIList(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	lines := strings.Split(string(raw), "\n")
	paths := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		u, err := url.Parse(trimmed)
		if err != nil || !strings.EqualFold(u.Scheme, "file") {
			continue
		}
		p := u.Path
		if p == "" {
			continue
		}
		if unescaped, uErr := url.PathUnescape(p); uErr == nil {
			p = unescaped
		}
		paths = append(paths, p)
	}
	return paths
}

// NormalizeWindowTheme validates and normalizes a window theme string ("dark", "light", or "").
// Returns (preferDark, isDefault, err).
func NormalizeWindowTheme(theme string) (preferDark bool, isDefault bool, err error) {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "dark":
		return true, false, nil
	case "light":
		return false, false, nil
	case "":
		return false, true, nil
	default:
		return false, false, fmt.Errorf("linux: invalid window theme %q (want \"dark\", \"light\", or \"\")", theme)
	}
}

// DecodeGDKWindowState decodes GdkWindowState flags into (minimized, maximized, fullscreen).
func DecodeGDKWindowState(state uint32) (minimized, maximized, fullscreen bool) {
	return (state & gdkWindowStateIconified) != 0,
		(state & gdkWindowStateMaximized) != 0,
		(state & gdkWindowStateFullscreen) != 0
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

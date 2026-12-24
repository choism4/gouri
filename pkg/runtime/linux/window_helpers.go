package linux

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/url"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

const (
	// GDK window state bitmask flags (gdk/gdkevents.h).
	gdkWindowStateIconified  uint32 = 1 << 1
	gdkWindowStateMaximized  uint32 = 1 << 2
	gdkWindowStateFullscreen uint32 = 1 << 4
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

// DragOverPayload is the standardized event payload emitted for tauri://drag-over events.
type DragOverPayload struct {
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

// ResolveLinuxAppIdentity returns the normalized GLib prgname (identifier) and
// human-readable application name (productName) applied on Linux startup via
// g_set_prgname / g_set_application_name.
func ResolveLinuxAppIdentity(cfg core.Config) (prgname, appName string) {
	return strings.TrimSpace(cfg.Identifier), strings.TrimSpace(cfg.ProductName)
}

// EncodeIconRGBAToPNG validates tightly-packed 32-bit top-down RGBA pixel bytes
// and encodes them as PNG bytes suitable for gdk_pixbuf_loader.
func EncodeIconRGBAToPNG(rgba []byte, width, height int) ([]byte, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("linux: icon dimensions must be positive (got %dx%d)", width, height)
	}
	pixelCount := int64(width) * int64(height)
	if pixelCount <= 0 || pixelCount > (1<<24) {
		return nil, fmt.Errorf("linux: icon dimensions out of range (%dx%d)", width, height)
	}
	wantBytes := pixelCount * 4
	if int64(len(rgba)) != wantBytes {
		return nil, fmt.Errorf("linux: icon RGBA buffer length %d does not match %dx%d*4 (%d)", len(rgba), width, height, wantBytes)
	}
	img := &image.NRGBA{
		Pix:    rgba,
		Stride: width * 4,
		Rect:   image.Rect(0, 0, width, height),
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("linux: encode icon PNG: %w", err)
	}
	return buf.Bytes(), nil
}

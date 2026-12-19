package linux

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"math"
	"net/url"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

const (
	// GDK window state bitmask flags (gdk/gdkevents.h).
	gdkWindowStateWithdrawn  uint32 = 1 << 0
	gdkWindowStateIconified  uint32 = 1 << 1
	gdkWindowStateMaximized  uint32 = 1 << 2
	gdkWindowStateSticky     uint32 = 1 << 3
	gdkWindowStateFullscreen uint32 = 1 << 4

	// GTK_ACCEL_VISIBLE: show the accelerator in the menu item label.
	gtkAccelVisible int32 = 1 << 0

	// GLib G_TYPE_BOOLEAN fundamental type (5 << 2 = 20).
	gTypeBoolean uintptr = 5 << 2
)

// logicalToPhysical converts a GTK logical coordinate to physical pixels.
func logicalToPhysical(v int, scale float64) int {
	if scale <= 0 {
		scale = 1
	}
	return int(math.Round(float64(v) * scale))
}

// physicalToLogical converts physical pixels to the GTK logical coordinate
// GTK setters take, rounding like tao's to_logical::<i32>.
func physicalToLogical(v int, scale float64) int32 {
	if scale <= 0 {
		scale = 1
	}
	return int32(math.Round(float64(v) / scale))
}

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

type dragControllerState int

const (
	dragStateLeft dragControllerState = iota
	dragStateEntered
	dragStateLeaving
)

// dragDropEvent is one tauri://drag-* event the controller wants emitted.
type dragDropEvent struct {
	Name    string
	Payload any
}

// dragDropController tracks one WebKitWebView's file drag session from GTK
// drag signals. It mirrors wry's webkitgtk drag_drop.rs: WebKit's own drop
// target fetches the dragged data while the pointer moves, drag-data-received
// with a uri-list starts the session (drag-enter), drag-motion reports
// drag-over, and GTK emits drag-leave before drag-drop, so leave is only
// reported from an idle callback when no drop followed. All methods run on the
// GTK main thread; positions are already scaled to physical pixels.
type dragDropController struct {
	state    dragControllerState
	paths    []string
	position DragDropPosition
}

// dataReceived handles drag-data-received carrying the dragged file paths.
func (c *dragDropController) dataReceived(paths []string) []dragDropEvent {
	if len(paths) == 0 {
		return nil
	}
	c.state = dragStateEntered
	c.paths = append([]string(nil), paths...)
	return []dragDropEvent{{Name: "tauri://drag-enter", Payload: DragDropPayload{Paths: append([]string(nil), paths...), Position: c.position}}}
}

// motion handles drag-motion. The return value of the GTK handler stays FALSE
// so WebKit keeps driving its own drop target.
func (c *dragDropController) motion(pos DragDropPosition) []dragDropEvent {
	c.position = pos
	if c.state != dragStateEntered {
		return nil
	}
	return []dragDropEvent{{Name: "tauri://drag-over", Payload: DragOverPayload{Position: pos}}}
}

// leave handles drag-leave and reports whether an idle check must be scheduled.
func (c *dragDropController) leave() bool {
	if c.state == dragStateLeft {
		return false
	}
	c.state = dragStateLeaving
	return true
}

// leaveIdle runs from the idle callback scheduled by leave.
func (c *dragDropController) leaveIdle() []dragDropEvent {
	if c.state != dragStateLeaving {
		return nil
	}
	c.state = dragStateLeft
	c.paths = nil
	return []dragDropEvent{{Name: "tauri://drag-leave", Payload: nil}}
}

// drop handles drag-drop. handled=true means the GTK handler must finish the
// drop itself and return TRUE so WebKit does not navigate to the dropped file.
func (c *dragDropController) drop(pos DragDropPosition) (handled bool, events []dragDropEvent) {
	if c.state != dragStateLeaving || len(c.paths) == 0 {
		return false, nil
	}
	paths := c.paths
	c.paths = nil
	c.state = dragStateLeft
	c.position = pos
	return true, []dragDropEvent{{Name: "tauri://drag-drop", Payload: DragDropPayload{Paths: paths, Position: pos}}}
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

package windows

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/png"
	"log/slog"
	"math"
	"strings"

	"github.com/choism4/gouri/pkg/core"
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


// AdjustMaximizedUndecoratedRect clamps a maximized undecorated window's client
// rectangle to workArea (preventing overlap with the taskbar) and reserves a
// 1px strip on any edge with an auto-hide taskbar so the taskbar can reveal.
func AdjustMaximizedUndecoratedRect(workArea RECT, autoHide AutoHideTaskbarEdges) RECT {
	rc := workArea
	if autoHide.Bottom && rc.Bottom > rc.Top+1 {
		rc.Bottom--
	}
	if autoHide.Left && rc.Left < rc.Right-1 {
		rc.Left++
	}
	if autoHide.Top && rc.Top < rc.Bottom-1 {
		rc.Top++
	}
	if autoHide.Right && rc.Right > rc.Left+1 {
		rc.Right--
	}
	return rc
}

// HitTestUndecoratedBorder returns the Win32 HT* resize hit-test result when
// screen coordinate (cx, cy) lies inside the outer resize border of rc, or
// (0, false) for interior/outside points so callers fall through to DefWindowProcW.
func HitTestUndecoratedBorder(rc RECT, cx, cy, borderX, borderY int32) (uintptr, bool) {
	if cx < rc.Left || cx >= rc.Right || cy < rc.Top || cy >= rc.Bottom {
		return 0, false
	}
	if borderX <= 0 && borderY <= 0 {
		return 0, false
	}
	const (
		edgeLeft   = 1 << 0
		edgeRight  = 1 << 1
		edgeTop    = 1 << 2
		edgeBottom = 1 << 3
	)
	mask := 0
	if borderX > 0 {
		if cx < rc.Left+borderX {
			mask |= edgeLeft
		} else if cx >= rc.Right-borderX {
			mask |= edgeRight
		}
	}
	if borderY > 0 {
		if cy < rc.Top+borderY {
			mask |= edgeTop
		} else if cy >= rc.Bottom-borderY {
			mask |= edgeBottom
		}
	}
	switch mask {
	case edgeLeft:
		return HTLEFT, true
	case edgeRight:
		return HTRIGHT, true
	case edgeTop:
		return HTTOP, true
	case edgeBottom:
		return HTBOTTOM, true
	case edgeTop | edgeLeft:
		return HTTOPLEFT, true
	case edgeTop | edgeRight:
		return HTTOPRIGHT, true
	case edgeBottom | edgeLeft:
		return HTBOTTOMLEFT, true
	case edgeBottom | edgeRight:
		return HTBOTTOMRIGHT, true
	default:
		return 0, false
	}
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

// querySystemDarkMode is overridden on Windows in win32_windows.go init() to
// query HKCU\...\Personalize\AppsUseLightTheme via advapi32.dll RegGetValueW.
var querySystemDarkMode = func() bool { return false }

// ResolveWindowTheme validates and normalizes a window theme string ("dark",
// "light", "auto", "system", or "") using osDark when the theme follows the OS.
// Returns darkMode=1 for dark and darkMode=0 for light, plus normalized "" for
// auto/system tracking.
func ResolveWindowTheme(theme string, osDark func() bool) (darkMode uint32, normalized string, err error) {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "dark":
		return 1, "dark", nil
	case "light":
		return 0, "light", nil
	case "", "auto", "system":
		if osDark != nil && osDark() {
			return 1, "", nil
		}
		return 0, "", nil
	default:
		return 0, "", fmt.Errorf("windows: invalid window theme %q (want \"dark\", \"light\", \"auto\", \"system\", or \"\")", theme)
	}
}

// NormalizeWindowTheme validates and normalizes a window theme string ("dark",
// "light", "auto", "system", or ""). Empty/"auto"/"system" resolves against the
// current Windows OS dark mode preference.
func NormalizeWindowTheme(theme string) (darkMode uint32, normalized string, err error) {
	return ResolveWindowTheme(theme, querySystemDarkMode)
}

// IsThemeSettingChange reports whether a WM_SETTINGCHANGE lParam string
// indicates an OS light/dark theme change ("ImmersiveColorSet").
func IsThemeSettingChange(param string) bool {
	return strings.EqualFold(strings.TrimSpace(param), "ImmersiveColorSet")
}

// RGBAFloatToUint8 clamps a normalized [0, 1] color channel to [0, 255].
func RGBAFloatToUint8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return uint8(math.Round(v * 255.0))
}

// WebView2ColorFromRGBA converts normalized sRGB float channels in [0, 1] into
// a COREWEBVIEW2_COLOR, rejecting NaN or infinite inputs.
func WebView2ColorFromRGBA(r, g, b, a float64) (COREWEBVIEW2_COLOR, error) {
	for _, ch := range []float64{r, g, b, a} {
		if math.IsNaN(ch) || math.IsInf(ch, 0) {
			return COREWEBVIEW2_COLOR{}, fmt.Errorf("windows: background color channels must be finite (got %v, %v, %v, %v)", r, g, b, a)
		}
	}
	return COREWEBVIEW2_COLOR{
		A: RGBAFloatToUint8(a),
		R: RGBAFloatToUint8(r),
		G: RGBAFloatToUint8(g),
		B: RGBAFloatToUint8(b),
	}, nil
}

// ColorRefFromRGB encodes 8-bit RGB channels as a Win32 GDI COLORREF (0x00BBGGRR).
func ColorRefFromRGB(r, g, b uint8) uint32 {
	return uint32(r) | (uint32(g) << 8) | (uint32(b) << 16)
}

// Default Windows dark/light window erase backdrop colors used when no custom
// background color is configured.
const (
	defaultDarkBackdropRGB  uint32 = 0x001E1E1E
	defaultLightBackdropRGB uint32 = 0x00FFFFFF
)

// ResolveEraseBackground selects the Win32 COLORREF to paint during
// WM_ERASEBKGND, or paint=false when the window should remain transparent
// (still returning 1 from WM_ERASEBKGND to avoid white flashes).
func ResolveEraseBackground(transparent, hasCustomBG bool, customBG COREWEBVIEW2_COLOR, darkMode bool) (colorRef uint32, paint bool) {
	if hasCustomBG {
		if customBG.A == 0 {
			return 0, false
		}
		return ColorRefFromRGB(customBG.R, customBG.G, customBG.B), true
	}
	if transparent {
		return 0, false
	}
	if darkMode {
		return defaultDarkBackdropRGB, true
	}
	return defaultLightBackdropRGB, true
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


// DecodeIconRGBA decodes PNG (or PNG-payload ICO) bytes into tightly-packed
// top-down straight-alpha RGBA bytes and pixel dimensions.
func DecodeIconRGBA(data []byte) (rgba []byte, width, height int, err error) {
	if len(data) == 0 {
		return nil, 0, 0, errors.New("windows: icon data is empty")
	}
	if pngPayload, ok := extractLargestPNGFromICO(data); ok {
		data = pngPayload
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("windows: decode icon image: %w", err)
	}
	bounds := img.Bounds()
	width, height = bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil, 0, 0, fmt.Errorf("windows: decoded icon has invalid dimensions %dx%d", width, height)
	}
	nrgba := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(nrgba, nrgba.Bounds(), img, bounds.Min, draw.Src)
	return nrgba.Pix, width, height, nil
}

// extractLargestPNGFromICO inspects an ICO container and returns the largest
// PNG-encoded icon entry payload, if any.
func extractLargestPNGFromICO(data []byte) ([]byte, bool) {
	if len(data) < 6 {
		return nil, false
	}
	if binary.LittleEndian.Uint16(data[0:2]) != 0 || binary.LittleEndian.Uint16(data[2:4]) != 1 {
		return nil, false
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count == 0 || len(data) < 6+16*count {
		return nil, false
	}
	pngSig := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	var best []byte
	bestArea := -1
	for i := 0; i < count; i++ {
		e := data[6+16*i : 6+16*(i+1)]
		size := binary.LittleEndian.Uint32(e[8:12])
		off := binary.LittleEndian.Uint32(e[12:16])
		if uint64(off)+uint64(size) > uint64(len(data)) {
			continue
		}
		payload := data[off : off+size]
		if !bytes.HasPrefix(payload, pngSig) {
			continue
		}
		w := int(e[0])
		if w == 0 {
			w = 256
		}
		h := int(e[1])
		if h == 0 {
			h = 256
		}
		if area := w * h; area > bestArea {
			bestArea = area
			best = payload
		}
	}
	return best, len(best) > 0
}


// WebView2ColorFromHex parses a CSS hex color (#RGB/#RGBA/#RRGGBB/#RRGGBBAA)
// into a COREWEBVIEW2_COLOR.
func WebView2ColorFromHex(raw string) (COREWEBVIEW2_COLOR, bool) {
	r, g, b, a, ok := core.ParseHexColor(raw)
	if !ok {
		return COREWEBVIEW2_COLOR{}, false
	}
	return COREWEBVIEW2_COLOR{A: a, R: r, G: g, B: b}, true
}


// ComputeCreateWindowParams computes Win32 extended style and initial top-left
// coordinates for CreateWindowExW. Both normal and smoke-test modes use a real
// standard overlapped top-level window (exStyle=0) at valid non-negative screen
// coordinates so WebView2's CreateCoreWebView2Controller never rejects the HWND
// with ERROR_INVALID_WINDOW_HANDLE (0x80070578).
func ComputeCreateWindowParams(_ bool, outerW, outerH, screenW, screenH int) (exStyle uint32, x, y int32) {
	if screenW > 0 && outerW > 0 {
		if cx := (screenW - outerW) / 2; cx > 0 {
			x = int32(cx)
		}
	}
	if screenH > 0 && outerH > 0 {
		if cy := (screenH - outerH) / 2; cy > 0 {
			y = int32(cy)
		}
	}
	return 0, x, y
}

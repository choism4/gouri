// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/util.rs.
//
// Not translated here: CursorIcon::to_windows_cursor.
// Not translated (Go/platform helpers): has_flag, get_function_impl,
// get_function!, SetWindowLongPtrW, GetWindowLongPtrW, GET_WHEEL_DELTA_WPARAM,
// GET_XBUTTON_WPARAM, PRIMARYLANGID.
//
// Departure from upstream panics: windowRect, clientRect, setInnerSizePhysical,
// calculateWindowInsets and windowSizeOffsets return errors instead of
// panicking when a Win32 call fails.

package windows

import (
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

func encodeWide(s string) []uint16 {
	return append(utf16.Encode([]rune(s)), 0)
}

func wcharToString(wchar []uint16) string {
	return string(utf16.Decode(wchar))
}

// osStringFromWide is OsString::from_wide. Rust keeps a surrogate without its partner,
// which a file name on Windows can have; so does this, in the same encoding (WTF-8).
func osStringFromWide(wide []uint16) string {
	var b []byte
	for i := 0; i < len(wide); i++ {
		r := rune(wide[i])
		if !utf16.IsSurrogate(r) {
			b = utf8.AppendRune(b, r)
			continue
		}
		if i+1 < len(wide) {
			if pair := utf16.DecodeRune(r, rune(wide[i+1])); pair != utf8.RuneError {
				b = utf8.AppendRune(b, pair)
				i++
				continue
			}
		}
		b = append(b, 0xE0|byte(r>>12), 0x80|byte(r>>6)&0xBF, 0x80|byte(r)&0xBF)
	}
	return string(b)
}

func getWindowRect(hwnd HWND) (RECT, bool) {
	return sys.GetWindowRect(hwnd)
}

func getClientRect(hwnd HWND) (RECT, error) {
	topLeft, ok := sys.ClientToScreen(hwnd, POINT{})
	if !ok {
		return RECT{}, errors.New("ClientToScreen failed")
	}
	rect, ok := sys.GetClientRect(hwnd)
	if !ok {
		return RECT{}, errors.New("GetClientRect failed")
	}

	rect.Left += topLeft.X
	rect.Top += topLeft.Y
	rect.Right += topLeft.X
	rect.Bottom += topLeft.Y

	return rect, nil
}

func adjustSize(hwnd HWND, size tao.PhysicalSize, isDecorated bool) tao.PhysicalSize {
	rect := RECT{
		Left:   0,
		Right:  int32(size.Width),
		Top:    0,
		Bottom: int32(size.Height),
	}
	if adjusted, ok := adjustWindowRect(hwnd, rect, isDecorated); ok {
		rect = adjusted
	}
	return tao.PhysicalSize{
		Width:  uint32(rect.Right - rect.Left),
		Height: uint32(rect.Bottom - rect.Top),
	}
}

func absI32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// setInnerSizePhysical also takes open, which reports whether the window has not been
// closed: resizing it runs handlers.
func setInnerSizePhysical(window HWND, x, y int32, isDecorated bool, open func() bool) error {
	rect, ok := adjustWindowRect(
		window,
		RECT{
			Top:    0,
			Left:   0,
			Bottom: y,
			Right:  x,
		},
		isDecorated,
	)
	if !ok {
		return errors.New("adjust_window_rect failed")
	}

	outerX := absI32(rect.Right - rect.Left)
	outerY := absI32(rect.Top - rect.Bottom)
	sys.SetWindowPos(
		window,
		0,
		0,
		0,
		outerX,
		outerY,
		SWP_ASYNCWINDOWPOS|SWP_NOZORDER|SWP_NOREPOSITION|SWP_NOMOVE|SWP_NOACTIVATE,
	)
	if !open() {
		return ErrWindowClosed
	}
	sys.InvalidateRgn(window)
	return nil
}

func adjustWindowRect(hwnd HWND, rect RECT, isDecorated bool) (RECT, bool) {
	style := sys.GetWindowLong(hwnd, GWL_STYLE)
	// If the window isn't decorated, remove WS_SIZEBOX and WS_CAPTION so
	// AdjustWindowRect* doesn't account for the hidden caption and borders and
	// calculates a correct size for the client area.
	if !isDecorated {
		style &^= WS_CAPTION | WS_SIZEBOX
	}
	styleEx := sys.GetWindowLong(hwnd, GWL_EXSTYLE)
	return adjustWindowRectWithStyles(hwnd, style, styleEx, rect)
}

func adjustWindowRectWithStyles(hwnd HWND, style, styleEx uint32, rect RECT) (RECT, bool) {
	bMenu := sys.GetMenu(hwnd) != 0

	if sys.HasAdjustWindowRectExForDPI() {
		if dpi, supported := sys.GetDpiForWindow(hwnd); supported {
			return sys.AdjustWindowRectExForDPI(rect, style, bMenu, styleEx, dpi)
		}
	}
	adjusted, err := sys.AdjustWindowRectEx(rect, style, bMenu, styleEx)
	return adjusted, err == nil
}

var cursorHidden atomic.Bool

func setCursorHidden(hidden bool) {
	if cursorHidden.Swap(hidden) != hidden {
		sys.ShowCursor(!hidden)
	}
}

func getCursorClip() (RECT, error) {
	rect, ok := sys.GetClipCursor()
	if !ok {
		return RECT{}, errors.New("GetClipCursor failed")
	}
	return rect, nil
}

// setCursorClip sets the cursor's clip rect, nil to remove it.
//
// Note that calling this will automatically dispatch a WM_MOUSEMOVE event.
func setCursorClip(rect *RECT) error {
	if !sys.ClipCursor(rect) {
		return errors.New("ClipCursor failed")
	}
	return nil
}

func getDesktopRect() RECT {
	left := sys.GetSystemMetrics(SM_XVIRTUALSCREEN)
	top := sys.GetSystemMetrics(SM_YVIRTUALSCREEN)
	return RECT{
		Left:   left,
		Top:    top,
		Right:  left + sys.GetSystemMetrics(SM_CXVIRTUALSCREEN),
		Bottom: top + sys.GetSystemMetrics(SM_CYVIRTUALSCREEN),
	}
}

func isFocused(window HWND) bool { return window == sys.GetActiveWindow() }

func isVisible(window HWND) bool { return sys.IsWindowVisible(window) }

func isMaximized(window HWND) (bool, error) {
	placement, ok := sys.GetWindowPlacement(window)
	if !ok {
		return false, errors.New("GetWindowPlacement failed")
	}
	return placement.ShowCmd == uint32(SW_MAXIMIZE), nil
}

func loword(dword uint32) uint16 { return uint16(dword & 0xFFFF) }

func hiword(dword uint32) uint16 { return uint16((dword & 0xFFFF0000) >> 16) }

func getXLParam(lparam uintptr) int16 { return int16(uint16(lparam & 0xFFFF)) }

func getYLParam(lparam uintptr) int16 { return int16(uint16((lparam & 0xFFFF0000) >> 16)) }

func makeLParam(x, y int16) uintptr {
	return uintptr(uint32(uint16(x)) | (uint32(uint16(y)) << 16))
}

func rgb(r, g, b uint8) uint32 {
	return uint32(r) | (uint32(g) << 8) | (uint32(b) << 16)
}

func getInstanceHandle() HINSTANCE {
	return sys.GetInstanceHandle()
}

var (
	winVersionOnce  sync.Once
	winVersionBuild uint32
)

func winBuildVersion() uint32 {
	winVersionOnce.Do(func() {
		winVersionBuild = sys.GetWindowsBuildVersion()
	})
	return winVersionBuild
}

// cursorPosition is cursor_position.
func cursorPosition() (dpi.PhysicalPositionF64, error) {
	pt, err := sys.GetCursorPos()
	if err != nil {
		return dpi.PhysicalPositionF64{}, err
	}
	return dpi.PhysicalPositionF64{X: float64(pt.X), Y: float64(pt.Y)}, nil
}

func getFrameThickness(dpi uint32) int32 {
	resizeFrameThickness := getSystemMetricsForDPI(SM_CXSIZEFRAME, dpi)
	paddingThickness := getSystemMetricsForDPI(SM_CXPADDEDBORDER, dpi)
	return resizeFrameThickness + paddingThickness
}

func calculateInsetsForDPI(dpi uint32) RECT {
	// - On Windows 10
	// The top inset must be zero, since if there is any nonclient area, Windows will draw
	// a full native titlebar outside the client area. (This doesn't occur in the maximized
	// case.)
	//
	// - On Windows 11
	// The top inset is calculated using an empirical formula derived by upstream.
	// Without this, the top 1-2 rows of pixels in the window would be obscured.
	frameThickness := getFrameThickness(dpi)

	var topInset int32
	if winBuildVersion() >= 22000 {
		// Upstream uses f32 division then f32::round as i32.
		topInset = castI32(math.Round(float64(float32(dpi) / float32(USER_DEFAULT_SCREEN_DPI))))
	}

	return RECT{
		Left:   frameThickness,
		Top:    topInset,
		Right:  frameThickness,
		Bottom: frameThickness,
	}
}

func calculateWindowInsets(window HWND) (RECT, error) {
	dpi, err := HwndDPI(window)
	if err != nil {
		return RECT{}, err
	}
	return calculateInsetsForDPI(dpi), nil
}

func windowSizeOffsets(hwnd HWND) (int32, int32, error) {
	cRect, err := clientRect(hwnd)
	if err != nil {
		return 0, 0, err
	}
	wRect, err := windowRect(hwnd)
	if err != nil {
		return 0, 0, err
	}
	return (wRect.Right - wRect.Left) - (cRect.Right - cRect.Left),
		(wRect.Bottom - wRect.Top) - (cRect.Bottom - cRect.Top),
		nil
}

func windowRect(hwnd HWND) (RECT, error) {
	rect, ok := sys.GetWindowRect(hwnd)
	if !ok {
		return RECT{}, errors.New("Unexpected GetWindowRect failure: please report this error to tauri-apps/tao")
	}
	return rect, nil
}

func clientRect(hwnd HWND) (RECT, error) {
	rect, ok := sys.GetClientRect(hwnd)
	if !ok {
		return RECT{}, errors.New("Unexpected GetClientRect failure: please report this error to tauri-apps/tao")
	}
	return rect, nil
}

func getSystemMetricsForDPI(index int32, dpi uint32) int32 {
	if val, supported := sys.GetSystemMetricsForDPI(index, dpi); supported {
		return val
	}
	return sys.GetSystemMetrics(index)
}

// toWindowsCursor is CursorIcon::to_windows_cursor.
func toWindowsCursor(cursor tao.CursorIcon) uint16 {
	switch cursor {
	case tao.CursorIconArrow, tao.CursorIconDefault:
		return IDC_ARROW
	case tao.CursorIconHand:
		return IDC_HAND
	case tao.CursorIconCrosshair:
		return IDC_CROSS
	case tao.CursorIconText, tao.CursorIconVerticalText:
		return IDC_IBEAM
	case tao.CursorIconNotAllowed, tao.CursorIconNoDrop:
		return IDC_NO
	case tao.CursorIconGrab, tao.CursorIconGrabbing, tao.CursorIconMove, tao.CursorIconAllScroll:
		return IDC_SIZEALL
	case tao.CursorIconEResize, tao.CursorIconWResize, tao.CursorIconEwResize, tao.CursorIconColResize:
		return IDC_SIZEWE
	case tao.CursorIconNResize, tao.CursorIconSResize, tao.CursorIconNsResize, tao.CursorIconRowResize:
		return IDC_SIZENS
	case tao.CursorIconNeResize, tao.CursorIconSwResize, tao.CursorIconNeswResize:
		return IDC_SIZENESW
	case tao.CursorIconNwResize, tao.CursorIconSeResize, tao.CursorIconNwseResize:
		return IDC_SIZENWSE
	case tao.CursorIconWait:
		return IDC_WAIT
	case tao.CursorIconProgress:
		return IDC_APPSTARTING
	case tao.CursorIconHelp:
		return IDC_HELP
	}
	return IDC_ARROW // use arrow for the missing cases.
}

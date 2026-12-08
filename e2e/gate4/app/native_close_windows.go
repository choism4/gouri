//go:build windows

package main

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

var (
	dwmapi                    = syscall.NewLazyDLL("dwmapi.dll")
	procDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
	procGetWindowRect         = syscall.NewLazyDLL("user32.dll").NewProc("GetWindowRect")
)

type winRect struct{ Left, Top, Right, Bottom int32 }

// closeButton returns the centre of window label's title-bar close button in
// physical screen pixels. DWM reports the caption-button group bounds relative
// to the window rect; the close button is the rightmost of its three buttons.
func (h *harness) closeButton(label string) (x, y float64, err error) {
	app, ok := h.app.(*winrt.App)
	if !ok {
		return 0, 0, fmt.Errorf("runtime app is %T, not the Windows runtime", h.app)
	}
	win, ok := app.WindowByLabel(label)
	if !ok {
		return 0, 0, fmt.Errorf("no window %q", label)
	}
	hwnd := win.HWND()
	if hwnd == 0 {
		return 0, 0, fmt.Errorf("window %q has no HWND", label)
	}
	var wr winRect
	if r, _, e := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); r == 0 {
		return 0, 0, fmt.Errorf("GetWindowRect: %v", e)
	}
	const dwmwaCaptionButtonBounds = 5
	var cb winRect
	if hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaCaptionButtonBounds, uintptr(unsafe.Pointer(&cb)), unsafe.Sizeof(cb)); hr != 0 {
		return 0, 0, fmt.Errorf("DwmGetWindowAttribute(DWMWA_CAPTION_BUTTON_BOUNDS) = 0x%x", uint32(hr))
	}
	if cb.Right <= cb.Left || cb.Bottom <= cb.Top {
		return 0, 0, errors.New("window has no caption buttons")
	}
	group := float64(cb.Right - cb.Left)
	x = float64(wr.Left) + float64(cb.Right) - group/6
	y = float64(wr.Top) + float64(cb.Top+cb.Bottom)/2
	return x, y, nil
}

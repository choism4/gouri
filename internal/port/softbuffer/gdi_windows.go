// SPDX-License-Identifier: MIT
package softbuffer

import (
	"github.com/choism4/gouri/internal/port/sys/win32"
	"unsafe"
)

var (
	getDC        = win32.User32DLL.NewProc("GetDC")
	releaseDC    = win32.User32DLL.NewProc("ReleaseDC")
	validateRect = win32.User32DLL.NewProc("ValidateRect")
	compatibleDC = win32.Gdi32DLL.NewProc("CreateCompatibleDC")
	deleteDC     = win32.Gdi32DLL.NewProc("DeleteDC")
	selectBitmap = win32.Gdi32DLL.NewProc("SelectObject")
	bitBlt       = win32.Gdi32DLL.NewProc("BitBlt")
	gdiFlush     = win32.Gdi32DLL.NewProc("GdiFlush")
)

func New(hwnd uintptr) (*Surface, error) {
	return newSurface(&api{
		get:          func(w uintptr) uintptr { p, _, _ := getDC.Call(w); return p },
		compatible:   func(dc uintptr) uintptr { p, _, _ := compatibleDC.Call(dc); return p },
		release:      func(w, dc uintptr) { releaseDC.Call(w, dc) },
		deleteDC:     func(dc uintptr) { deleteDC.Call(dc) },
		deleteBitmap: func(b uintptr) { win32.ProcDeleteObject.Call(b) },
		selectObject: func(dc, b uintptr) uintptr { v, _, _ := selectBitmap.Call(dc, b); return v },
		dib: func(dc uintptr, info *bitmapInfo) (uintptr, *uint32) {
			var pixels *uint32
			bitmap, _, _ := win32.ProcCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(info)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
			return bitmap, pixels
		},
		blit: func(dst, src uintptr, w, h int32) {
			bitBlt.Call(dst, 0, 0, uintptr(w), uintptr(h), src, 0, 0, 0xcc0020)
		},
		validate: func(hwnd uintptr) { validateRect.Call(hwnd, 0) },
		flush:    func() bool { v, _, _ := gdiFlush.Call(); return v != 0 },
	}, hwnd)
}

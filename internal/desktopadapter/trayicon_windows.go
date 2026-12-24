// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"fmt"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/internal/port/tauri/image"
)

var (
	gdi32        = syscall.NewLazyDLL("gdi32.dll")
	getDIBits    = gdi32.NewProc("GetDIBits")
	deleteObject = gdi32.NewProc("DeleteObject")
	getIconInfo  = win32.User32DLL.NewProc("GetIconInfo")
	getDC        = win32.User32DLL.NewProc("GetDC")
	releaseDC    = win32.User32DLL.NewProc("ReleaseDC")
)

type iconInfo struct {
	icon         int32
	xHot, yHot   uint32
	mask, colors uintptr
}

type bitmapInfo struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	compression   uint32
	imageSize     uint32
	perMeter      [2]int32
	used, needed  uint32
	colors        [3]uint32
}

// stockTrayImage is the icon that Windows has for an application, IDI_APPLICATION. The port takes no HICON.
func stockTrayImage() (*image.Image, error) {
	const application = 32512
	icon, _, err := win32.ProcLoadIconW.Call(0, application) // belongs to the system
	if icon == 0 {
		return nil, fmt.Errorf("LoadIconW(IDI_APPLICATION): %w", err)
	}
	var info iconInfo
	if ok, _, err := getIconInfo.Call(icon, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return nil, fmt.Errorf("GetIconInfo: %w", err)
	}
	defer deleteObject.Call(info.mask)
	defer deleteObject.Call(info.colors)
	dc, _, _ := getDC.Call(0)
	defer releaseDC.Call(0, dc)
	head := bitmapInfo{size: 40}
	if ok, _, err := getDIBits.Call(dc, info.colors, 0, 0, 0, uintptr(unsafe.Pointer(&head)), 0); ok == 0 || head.width <= 0 || head.height == 0 {
		return nil, fmt.Errorf("GetDIBits: %w", err)
	}
	if head.height < 0 {
		head.height = -head.height
	}
	width, height := head.width, head.height
	head = bitmapInfo{size: 40, width: width, height: -height, planes: 1, bits: 32} // from the top
	pixels := make([]byte, int(width)*int(height)*4)
	if lines, _, err := getDIBits.Call(dc, info.colors, 0, uintptr(height), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&head)), 0); int32(lines) != height {
		return nil, fmt.Errorf("GetDIBits: %d of %d lines: %w", lines, height, err)
	}
	for i := 0; i < len(pixels); i += 4 {
		pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
	}
	out := image.NewOwned(pixels, uint32(width), uint32(height))
	return &out, nil
}

func nativePNG([]byte) ([]byte, bool) { return nil, false }

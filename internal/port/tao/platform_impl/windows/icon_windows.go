// SPDX-License-Identifier: Apache-2.0 OR MIT
package windows

import (
	"runtime"
	"syscall"
	"unsafe"
)

var (
	createIconProc  = user32DLL.NewProc("CreateIcon")
	loadIconProc    = user32DLL.NewProc("LoadImageW")
	destroyIconProc = user32DLL.NewProc("DestroyIcon")
)

func NativeIcons() IconBackend {
	return IconBackend{iconAPI{
		create: func(w, h uint32, mask, bgra []byte) (HICON, error) {
			p, _, e := createIconProc.Call(0, uintptr(w), uintptr(h), 1, 32, uintptr(unsafe.Pointer(&mask[0])), uintptr(unsafe.Pointer(&bgra[0])))
			return p, e
		},
		load: func(path *string, id uint16, w, h int32) (HICON, error) {
			const imageIcon, defaultSize, fromFile = 1, 0x40, 0x10
			flags := uintptr(defaultSize)
			instance, name := uintptr(0), uintptr(id)
			var text *uint16
			if path == nil {
				instance = getInstanceHandle()
			} else {
				var err error
				text, err = syscall.UTF16PtrFromString(*path)
				if err != nil {
					return 0, err
				}
				name = uintptr(unsafe.Pointer(text))
				flags |= fromFile
			}
			p, _, e := loadIconProc.Call(instance, name, imageIcon, uintptr(w), uintptr(h), flags)
			runtime.KeepAlive(text)
			return p, e
		},
		destroy: func(h HICON) { destroyIconProc.Call(h) },
	}}
}

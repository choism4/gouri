// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build darwin && !ios

package desktopadapter

import (
	"unsafe"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tauri/image"
)

func stockTrayImage() (*image.Image, error) { return nil, nil }

// nativePNG converts an image that only AppKit can read, for example TIFF or PDF.
func nativePNG(data []byte) (png []byte, ok bool) {
	if objc.LoadFrameworks() != nil {
		return nil, false
	}
	objc.AutoreleasePool(func() {
		img := pureobjc.ID(objc.Class("NSImage")).Send(objc.Sel("alloc")).Send(objc.Sel("initWithData:"), objc.NSData(data))
		if img == 0 {
			return
		}
		defer objc.Release(img)
		tiff := img.Send(objc.Sel("TIFFRepresentation"))
		if tiff == 0 {
			return
		}
		rep := pureobjc.ID(objc.Class("NSBitmapImageRep")).Send(objc.Sel("imageRepWithData:"), tiff)
		if rep == 0 {
			return
		}
		const pngFile = 4 // NSBitmapImageFileTypePNG
		none := pureobjc.ID(objc.Class("NSDictionary")).Send(objc.Sel("dictionary"))
		out := rep.Send(objc.Sel("representationUsingType:properties:"), uintptr(pngFile), none)
		if out == 0 {
			return
		}
		n := pureobjc.Send[uintptr](out, objc.Sel("length"))
		p := pureobjc.Send[unsafe.Pointer](out, objc.Sel("bytes"))
		if p != nil && n > 0 {
			png, ok = append([]byte(nil), unsafe.Slice((*byte)(p), n)...), true
		}
	})
	return png, ok
}

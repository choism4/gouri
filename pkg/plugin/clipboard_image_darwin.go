//go:build darwin

package plugin

import (
	"context"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsPasteboardTypeTIFF = "public.tiff"
	nsPasteboardTypePNG  = "public.png"
	// NSBitmapImageFileTypePNG
	nsBitmapImageFileTypePNG = 4
)

// ReadImage reads the pasteboard image like arboard: the TIFF data AppKit
// keeps for any image on the pasteboard, decoded to RGBA. Go has no TIFF
// decoder, so NSBitmapImageRep re-encodes it as PNG first (pixel values are
// kept, as with the image crate's TIFF decoder). A pasteboard that offers
// only PNG is read too, where arboard reports no image.
func (b *darwinClipboardBackend) ReadImage(_ context.Context) (*Image, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return nil, codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}
	var (
		data    []byte
		readErr error
	)
	objc.DispatchMainSync(func() {
		objc.AutoreleasePool(func() {
			pb, err := b.resolvePasteboard()
			if err != nil {
				readErr = err
				return
			}
			if tiff := pb.Send(objc.Sel("dataForType:"), objc.NSString(nsPasteboardTypeTIFF)); tiff != 0 {
				rep := pureobjc.ID(objc.Class("NSBitmapImageRep")).Send(objc.Sel("imageRepWithData:"), tiff)
				if rep == 0 {
					readErr = codedErr(ErrCodeInternal, "clipboard image: the TIFF data could not be read")
					return
				}
				props := pureobjc.ID(objc.Class("NSDictionary")).Send(objc.Sel("dictionary"))
				png := rep.Send(objc.Sel("representationUsingType:properties:"), uintptr(nsBitmapImageFileTypePNG), props)
				if png == 0 {
					readErr = codedErr(ErrCodeInternal, "clipboard image: conversion to PNG failed")
					return
				}
				data = objc.GoBytes(png)
				return
			}
			if png := pb.Send(objc.Sel("dataForType:"), objc.NSString(nsPasteboardTypePNG)); png != 0 {
				data = objc.GoBytes(png)
				return
			}
			readErr = errClipboardContentNotAvailable()
		})
	})
	if readErr != nil {
		return nil, readErr
	}
	img, err := DecodeImage(data)
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "clipboard image: %v", err)
	}
	return img, nil
}

// WriteImage replaces the pasteboard contents with an NSImage of img, which
// AppKit offers as TIFF (and converts on demand), as arboard's
// writeObjects:[NSImage] does.
func (b *darwinClipboardBackend) WriteImage(_ context.Context, img *Image) error {
	png, err := encodeImagePNG(img)
	if err != nil {
		return codedErrf(ErrCodeInvalidArgs, "clipboard image: %v", err)
	}
	if err := objc.LoadFrameworks(); err != nil {
		return codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}
	var writeErr error
	objc.DispatchMainSync(func() {
		objc.AutoreleasePool(func() {
			pb, err := b.resolvePasteboard()
			if err != nil {
				writeErr = err
				return
			}
			nsImage := pureobjc.ID(objc.Class("NSImage")).Send(objc.Sel("alloc")).Send(objc.Sel("initWithData:"), objc.NSData(png))
			if nsImage == 0 {
				writeErr = codedErr(ErrCodeInternal, "clipboard image: NSImage initWithData: returned nil")
				return
			}
			defer objc.Release(nsImage)
			pb.Send(objc.Sel("clearContents"))
			if ok := pb.Send(objc.Sel("writeObjects:"), objc.NSArray(nsImage)); uint8(ok) == 0 {
				writeErr = codedErr(ErrCodeInternal, "Failed to write the image to the pasteboard (`writeObjects` returned NO).")
			}
		})
	})
	return writeErr
}

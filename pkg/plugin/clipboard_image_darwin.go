//go:build darwin

package plugin

import (
	"context"
	"fmt"
	"sync"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	"github.com/ebitengine/purego"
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
// kept, as with the image crate's TIFF decoder), after tiffToPNG has checked
// the dimensions against the allocation limit. A pasteboard that offers only
// PNG is read too, where arboard reports no image.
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
				data, readErr = tiffToPNG(tiff)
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

// tiffToPNG converts the TIFF NSData tiff to PNG bytes with NSBitmapImageRep.
// The dimensions the TIFF declares are read from its header with ImageIO and
// checked against MaxImageAlloc first, as the image crate checks its limits
// before decoding: AppKit would otherwise allocate the full bitmap of a small
// compressed TIFF that declares a huge size. It must run inside an
// autorelease pool.
func tiffToPNG(tiff pureobjc.ID) ([]byte, error) {
	width, height, bytesPerPixel, err := tiffDimensions(tiff)
	if err != nil {
		return nil, err
	}
	if err := checkImageAlloc(width, height, bytesPerPixel); err != nil {
		return nil, codedErrf(ErrCodeInternal, "clipboard image: %v", err)
	}
	rep := pureobjc.ID(objc.Class("NSBitmapImageRep")).Send(objc.Sel("imageRepWithData:"), tiff)
	if rep == 0 {
		return nil, codedErr(ErrCodeInternal, "clipboard image: the TIFF data could not be read")
	}
	props := pureobjc.ID(objc.Class("NSDictionary")).Send(objc.Sel("dictionary"))
	png := rep.Send(objc.Sel("representationUsingType:properties:"), uintptr(nsBitmapImageFileTypePNG), props)
	if png == 0 {
		return nil, codedErr(ErrCodeInternal, "clipboard image: conversion to PNG failed")
	}
	return objc.GoBytes(png), nil
}

var imageIO struct {
	once                  sync.Once
	err                   error
	createWithData        func(data, options uintptr) uintptr
	copyPropertiesAtIndex func(src, index, options uintptr) uintptr
	cfRelease             func(ref uintptr)
}

func loadImageIO() error {
	imageIO.once.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/ImageIO.framework/ImageIO", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			imageIO.err = fmt.Errorf("dlopen ImageIO: %w", err)
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			imageIO.err = fmt.Errorf("dlopen CoreFoundation: %w", err)
			return
		}
		purego.RegisterLibFunc(&imageIO.createWithData, lib, "CGImageSourceCreateWithData")
		purego.RegisterLibFunc(&imageIO.copyPropertiesAtIndex, lib, "CGImageSourceCopyPropertiesAtIndex")
		purego.RegisterLibFunc(&imageIO.cfRelease, cf, "CFRelease")
	})
	return imageIO.err
}

// tiffDimensions reads the size of the first image of the TIFF NSData tiff
// (the one NSBitmapImageRep imageRepWithData: decodes) from its header,
// without decoding pixels, and the bytes per pixel decoding it takes: the
// TIFF's own samples at their declared depth, but at least the 4 of the RGBA8
// image it ends up as.
func tiffDimensions(tiff pureobjc.ID) (width, height, bytesPerPixel uint64, err error) {
	if err := loadImageIO(); err != nil {
		return 0, 0, 0, codedErrf(ErrCodeInternal, "clipboard image: %v", err)
	}
	src := imageIO.createWithData(uintptr(tiff), 0)
	if src == 0 {
		return 0, 0, 0, codedErr(ErrCodeInternal, "clipboard image: the TIFF data could not be read")
	}
	defer imageIO.cfRelease(src)
	props := imageIO.copyPropertiesAtIndex(src, 0, 0)
	if props == 0 {
		return 0, 0, 0, codedErr(ErrCodeInternal, "clipboard image: the TIFF data could not be read")
	}
	defer imageIO.cfRelease(props)
	dict := pureobjc.ID(props)
	number := func(key string) (int64, bool) {
		v := dict.Send(objc.Sel("objectForKey:"), objc.NSString(key))
		if v == 0 {
			return 0, false
		}
		return int64(v.Send(objc.Sel("longLongValue"))), true
	}
	w, okW := number("PixelWidth")
	h, okH := number("PixelHeight")
	if !okW || !okH || w <= 0 || h <= 0 {
		return 0, 0, 0, codedErr(ErrCodeInternal, "clipboard image: the TIFF data declares no image size")
	}
	// Unknown layouts count as the widest TIFF sample: four 32-bit channels.
	channels, bytesPerSample := uint64(4), uint64(4)
	if depth, ok := number("Depth"); ok && depth > 0 && depth <= 64 {
		bytesPerSample = uint64(depth+7) / 8
	}
	model := dict.Send(objc.Sel("objectForKey:"), objc.NSString("ColorModel"))
	if model != 0 {
		switch objc.GoString(model) {
		case "Gray":
			channels = 1
		case "RGB", "Lab":
			channels = 3
		case "CMYK":
			channels = 4
		}
		if alpha := dict.Send(objc.Sel("objectForKey:"), objc.NSString("HasAlpha")); alpha != 0 && uint8(alpha.Send(objc.Sel("boolValue"))) != 0 {
			channels++
		}
	}
	bytesPerPixel = max(channels*bytesPerSample, 4)
	return uint64(w), uint64(h), bytesPerPixel, nil
}

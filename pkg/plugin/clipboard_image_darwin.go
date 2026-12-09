//go:build darwin

package plugin

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsPasteboardTypeTIFF = "public.tiff"
	nsPasteboardTypePNG  = "public.png"
)

// ReadImage reads the pasteboard image like arboard: the TIFF data AppKit
// keeps for any image on the pasteboard, decoded to RGBA by decodeTIFF. A
// pasteboard that offers only PNG is read too, where arboard reports no image.
func (b *darwinClipboardBackend) ReadImage(_ context.Context) (*Image, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return nil, codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}
	var (
		img     *Image
		png     []byte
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
				img, readErr = decodeTIFF(tiff)
				return
			}
			if data := pb.Send(objc.Sel("dataForType:"), objc.NSString(nsPasteboardTypePNG)); data != 0 {
				png = objc.GoBytes(data)
				return
			}
			readErr = errClipboardContentNotAvailable()
		})
	})
	if readErr != nil || img != nil {
		return img, readErr
	}
	img, err := DecodeImage(png)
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

// decodeTIFF decodes the first image of the TIFF NSData tiff to RGBA8, as
// arboard does with the image crate. Its size and sample layout are read
// from the header first, and the buffer ImageIO decodes it into (its samples
// at their own depth) together with the RGBA8 result must fit in
// MaxImageAlloc before anything is decoded; the image crate checks only its
// decode buffer, before arboard's to_rgba8 copy. ImageIO then draws it once,
// uncached, into a bitmap context over a Go buffer of exactly w*h*4 bytes,
// with no PNG round trip. ImageIO always materialises the decoded image (a
// cropped draw and CGDataProviderCopyData both peak higher), and may hold a
// single strip's inflated samples besides, so the peak stays below twice the
// budget. Core Graphics only draws into premultiplied RGBA8, so colours are
// un-premultiplied afterwards; a pixel with partial alpha may differ from the
// stored value by the rounding of that step. Orientation is not applied, as
// the image crate does not apply it either.
func decodeTIFF(tiff pureobjc.ID) (*Image, error) {
	if err := loadImageIO(); err != nil {
		return nil, codedErrf(ErrCodeInternal, "clipboard image: %v", err)
	}
	noCache := pureobjc.ID(objc.Class("NSDictionary")).Send(objc.Sel("dictionaryWithObject:forKey:"),
		pureobjc.ID(objc.Class("NSNumber")).Send(objc.Sel("numberWithBool:"), false),
		objc.NSString("kCGImageSourceShouldCache"))
	src := cg.imageSourceCreateWithData(uintptr(tiff), uintptr(noCache))
	if src == 0 {
		return nil, errTIFFUnreadable
	}
	defer cg.cfRelease(src)
	width, height, nativeBytesPerPixel, err := tiffDimensions(src)
	if err != nil {
		return nil, err
	}
	if err := checkImageAlloc(width, height, nativeBytesPerPixel+4); err != nil {
		return nil, codedErrf(ErrCodeInternal, "clipboard image: %v", err)
	}
	cgImage := cg.imageSourceCreateImageAtIndex(src, 0, uintptr(noCache))
	if cgImage == 0 {
		return nil, errTIFFUnreadable
	}
	defer cg.cfRelease(cgImage)
	// The header and the image agree, but the buffer is sized from the image.
	w, h := uint64(cg.imageGetWidth(cgImage)), uint64(cg.imageGetHeight(cgImage))
	if w != width || h != height || w == 0 || h == 0 {
		return nil, errTIFFUnreadable
	}

	rgba := make([]byte, w*h*4)
	ctx := uintptr(0)
	// An RGB image is drawn in its own colour space so its values are kept;
	// grey, CMYK and Lab ones, and those whose space cannot back an 8-bit
	// context (extended-range float), are converted to device RGB.
	if space := cg.imageGetColorSpace(cgImage); space != 0 && cg.colorSpaceGetModel(space) == cgColorSpaceModelRGB {
		ctx = cg.bitmapContextCreate(unsafe.Pointer(&rgba[0]), uintptr(w), uintptr(h), 8, uintptr(w*4), space, cgImageAlphaPremultipliedLast)
	}
	if ctx == 0 {
		space := cg.colorSpaceCreateDeviceRGB()
		ctx = cg.bitmapContextCreate(unsafe.Pointer(&rgba[0]), uintptr(w), uintptr(h), 8, uintptr(w*4), space, cgImageAlphaPremultipliedLast)
		cg.cfRelease(space)
	}
	if ctx == 0 {
		return nil, codedErr(ErrCodeInternal, "clipboard image: could not create a bitmap context")
	}
	cg.contextSetBlendMode(ctx, cgBlendModeCopy)
	cg.contextSetInterpolationQuality(ctx, cgInterpolationNone)
	cg.contextDrawImage(ctx, objc.NSRect{Size: objc.NSSize{Width: float64(w), Height: float64(h)}}, cgImage)
	cg.cfRelease(ctx)
	runtime.KeepAlive(rgba)
	unpremultiply(rgba)
	return &Image{RGBA: rgba, Width: uint32(w), Height: uint32(h)}, nil
}

// unpremultiply turns premultiplied RGBA8 into straight RGBA8 in place.
func unpremultiply(rgba []byte) {
	for i := 0; i+3 < len(rgba); i += 4 {
		a := uint32(rgba[i+3])
		if a == 0 || a == 255 {
			continue
		}
		for c := i; c < i+3; c++ {
			rgba[c] = byte(min((uint32(rgba[c])*255+a/2)/a, 255))
		}
	}
}

var errTIFFUnreadable = codedErr(ErrCodeInternal, "clipboard image: the TIFF data could not be read")

const (
	cgColorSpaceModelRGB          = 1
	cgImageAlphaPremultipliedLast = 1
	cgBlendModeCopy               = 17
	cgInterpolationNone           = 1
)

var cg struct {
	once                           sync.Once
	err                            error
	imageSourceCreateWithData      func(data, options uintptr) uintptr
	imageSourceCopyProperties      func(src, index, options uintptr) uintptr
	imageSourceCreateImageAtIndex  func(src, index, options uintptr) uintptr
	imageGetWidth                  func(img uintptr) uintptr
	imageGetHeight                 func(img uintptr) uintptr
	imageGetColorSpace             func(img uintptr) uintptr
	colorSpaceGetModel             func(space uintptr) int32
	colorSpaceCreateDeviceRGB      func() uintptr
	bitmapContextCreate            func(data unsafe.Pointer, width, height, bitsPerComponent, bytesPerRow, space uintptr, bitmapInfo uint32) uintptr
	contextSetBlendMode            func(ctx uintptr, mode int32)
	contextSetInterpolationQuality func(ctx uintptr, quality int32)
	contextDrawImage               func(ctx uintptr, rect objc.NSRect, img uintptr)
	cfRelease                      func(ref uintptr)
}

func loadImageIO() error {
	cg.once.Do(func() {
		open := func(path string) uintptr {
			if cg.err != nil {
				return 0
			}
			lib, err := purego.Dlopen(path, purego.RTLD_GLOBAL|purego.RTLD_NOW)
			if err != nil {
				cg.err = fmt.Errorf("dlopen %s: %w", path, err)
			}
			return lib
		}
		imageIO := open("/System/Library/Frameworks/ImageIO.framework/ImageIO")
		graphics := open("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
		cf := open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
		if cg.err != nil {
			return
		}
		purego.RegisterLibFunc(&cg.imageSourceCreateWithData, imageIO, "CGImageSourceCreateWithData")
		purego.RegisterLibFunc(&cg.imageSourceCopyProperties, imageIO, "CGImageSourceCopyPropertiesAtIndex")
		purego.RegisterLibFunc(&cg.imageSourceCreateImageAtIndex, imageIO, "CGImageSourceCreateImageAtIndex")
		purego.RegisterLibFunc(&cg.imageGetWidth, graphics, "CGImageGetWidth")
		purego.RegisterLibFunc(&cg.imageGetHeight, graphics, "CGImageGetHeight")
		purego.RegisterLibFunc(&cg.imageGetColorSpace, graphics, "CGImageGetColorSpace")
		purego.RegisterLibFunc(&cg.colorSpaceGetModel, graphics, "CGColorSpaceGetModel")
		purego.RegisterLibFunc(&cg.colorSpaceCreateDeviceRGB, graphics, "CGColorSpaceCreateDeviceRGB")
		purego.RegisterLibFunc(&cg.bitmapContextCreate, graphics, "CGBitmapContextCreate")
		purego.RegisterLibFunc(&cg.contextSetBlendMode, graphics, "CGContextSetBlendMode")
		purego.RegisterLibFunc(&cg.contextSetInterpolationQuality, graphics, "CGContextSetInterpolationQuality")
		purego.RegisterLibFunc(&cg.contextDrawImage, graphics, "CGContextDrawImage")
		purego.RegisterLibFunc(&cg.cfRelease, cf, "CFRelease")
	})
	return cg.err
}

// tiffDimensions reads the size of the first image of the image source src
// from its header, without decoding pixels, and the bytes per pixel of the
// buffer ImageIO decodes it into: its samples at their declared depth, three
// padded to four. Unknown layouts count as four 32-bit samples.
func tiffDimensions(src uintptr) (width, height, bytesPerPixel uint64, err error) {
	props := cg.imageSourceCopyProperties(src, 0, 0)
	if props == 0 {
		return 0, 0, 0, errTIFFUnreadable
	}
	defer cg.cfRelease(props)
	dict := pureobjc.ID(props)
	value := func(key string) pureobjc.ID {
		return dict.Send(objc.Sel("objectForKey:"), objc.NSString(key))
	}
	number := func(key string) (int64, bool) {
		v := value(key)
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
	channels, bytesPerSample := uint64(4), uint64(4)
	if depth, ok := number("Depth"); ok && depth > 0 && depth <= 64 {
		bytesPerSample = uint64(depth+7) / 8
	}
	if model := value("ColorModel"); model != 0 {
		switch objc.GoString(model) {
		case "Gray":
			channels = 1
		case "RGB", "Lab":
			channels = 3
		case "CMYK":
			channels = 4
		}
		if alpha := value("HasAlpha"); alpha != 0 && uint8(alpha.Send(objc.Sel("boolValue"))) != 0 {
			channels++
		}
	}
	if channels == 3 {
		channels = 4
	}
	return uint64(w), uint64(h), channels * bytesPerSample, nil
}

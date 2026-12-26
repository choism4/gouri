//go:build darwin && !ios

// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Copyright 2022 The Arboard contributors
//
// Translated from arboard 3.7.0, src/platform/osx.rs.

package arboard

import (
	"runtime"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

const (
	typeString    = "public.utf8-plain-text"
	typeHTML      = "public.html"
	typeTIFF      = "public.tiff"
	typeConcealed = "org.nspasteboard.ConcealedType" // not official; see http://nspasteboard.org/
)

// Clipboard is the general pasteboard. As in arboard, its functions do not go to the main thread.
type Clipboard struct{ pasteboard pureobjc.ID }

// New returns the clipboard of the session. Some background programs have none.
func New() (*Clipboard, error) {
	return open(func(class pureobjc.ID) pureobjc.ID { return class.Send(objc.Sel("generalPasteboard")) })
}

func open(get func(class pureobjc.ID) pureobjc.ID) (*Clipboard, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return nil, unknown(err.Error())
	}
	var c *Clipboard
	objc.AutoreleasePool(func() {
		if class := pureobjc.ID(objc.Class("NSPasteboard")); class != 0 {
			if p := get(class); p != 0 {
				c = &Clipboard{objc.Retain(p)}
			}
		}
	})
	if c == nil {
		return nil, ErrClipboardNotSupported
	}
	return c, nil
}

// Close lets the pasteboard go. What the application has put there stays.
func (c *Clipboard) Close() {
	objc.Release(c.pasteboard)
	c.pasteboard = 0
}

// Clear empties the clipboard.
func (c *Clipboard) Clear() error {
	objc.AutoreleasePool(c.clear)
	return nil
}

func (c *Clipboard) clear() { c.pasteboard.Send(objc.Sel("clearContents")) }

// goText is objc.GoString for a text that can have a NUL in it.
func goText(s pureobjc.ID) string {
	const encodingUTF8 = 4
	return string(objc.GoBytes(s.Send(objc.Sel("dataUsingEncoding:"), uintptr(encodingUTF8))))
}

func yes(id pureobjc.ID) bool { return byte(id) != 0 }

func (c *Clipboard) setString(text, kind string) bool {
	return yes(c.pasteboard.Send(objc.Sel("setString:forType:"), objc.NSString(text), objc.NSString(kind)))
}

// Text returns the text of the first item that has one. stringForType: of the pasteboard would join those of all items.
func (c *Clipboard) Text() (text string, err error) {
	objc.AutoreleasePool(func() {
		items := c.pasteboard.Send(objc.Sel("pasteboardItems"))
		if items == 0 {
			err = unknown("NSPasteboard#pasteboardItems errored")
			return
		}
		kind := objc.NSString(typeString)
		for i := range objc.SendUintptr(items, objc.Sel("count")) {
			if s := items.Send(objc.Sel("objectAtIndex:"), i).Send(objc.Sel("stringForType:"), kind); s != 0 {
				text = goText(s)
				return
			}
		}
		err = ErrContentNotAvailable
	})
	return text, err
}

// SetText puts text on the clipboard.
func (c *Clipboard) SetText(text string) error { return c.setText(text, false) }

// SetSecret is SetText and asks the programs that keep a history of the clipboard to leave the text out.
func (c *Clipboard) SetSecret(text string) error { return c.setText(text, true) }

func (c *Clipboard) setText(text string, secret bool) (err error) {
	objc.AutoreleasePool(func() {
		c.clear()
		if !yes(c.pasteboard.Send(objc.Sel("writeObjects:"), objc.NSArray(objc.NSString(strings.ToValidUTF8(text, "\uFFFD"))))) {
			err = unknown("NSPasteboard#writeObjects: returned false")
		}
		if secret {
			c.setString("", typeConcealed)
		}
	})
	return err
}

// SetHTML puts a piece of a page on the clipboard, and alt for the programs that want only text.
func (c *Clipboard) SetHTML(html string, alt *string) (err error) {
	objc.AutoreleasePool(func() {
		c.clear()
		html := strings.ToValidUTF8(html, "\uFFFD")
		if !c.setString(appleHTML(html), typeHTML) || alt != nil && !c.setString(strings.ToValidUTF8(*alt, "\uFFFD"), typeString) {
			err = unknown("NSPasteboard#writeObjects: returned false")
		}
	})
	return err
}

// Image returns the image on the clipboard. macOS makes a TIFF file of every kind of image that it knows.
func (c *Clipboard) Image() (ImageData, error) {
	var tiff []byte
	objc.AutoreleasePool(func() {
		tiff = objc.GoBytes(c.pasteboard.Send(objc.Sel("dataForType:"), objc.NSString(typeTIFF)))
	})
	if tiff == nil {
		return ImageData{}, ErrContentNotAvailable
	}
	return decodeTIFF(tiff)
}

// SetImage puts an image on the clipboard.
func (c *Clipboard) SetImage(img ImageData) error {
	if !img.valid() {
		return ErrConversionFailure
	}
	g, err := graphics()
	if err != nil {
		return unknown(err.Error())
	}
	err = ErrConversionFailure
	objc.AutoreleasePool(func() {
		nsImage := g.image(img)
		if nsImage == 0 {
			return
		}
		defer objc.Release(nsImage)
		c.clear()
		if yes(c.pasteboard.Send(objc.Sel("writeObjects:"), objc.NSArray(nsImage))) {
			err = nil
		} else {
			err = unknown("Failed to write the image to the pasteboard (`writeObjects` returned NO).")
		}
	})
	return err
}

type coreGraphics struct {
	providerCreate func(data pureobjc.ID) uintptr
	spaceCreate    func() uintptr
	imageCreate    func(width, height, bitsPerComponent, bitsPerPixel, bytesPerRow, space uintptr, info uint32, provider, decode uintptr, interpolate bool, intent int32) uintptr
	release        func(uintptr)
}

var graphics = sync.OnceValues(func() (*coreGraphics, error) {
	g := new(coreGraphics)
	for path, names := range map[string]map[string]any{
		"/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics": {
			"CGDataProviderCreateWithCFData": &g.providerCreate,
			"CGColorSpaceCreateDeviceRGB":    &g.spaceCreate,
			"CGImageCreate":                  &g.imageCreate,
		},
		"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation": {"CFRelease": &g.release},
	} {
		lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return nil, err
		}
		for name, fn := range names {
			p, err := purego.Dlsym(lib, name)
			if err != nil {
				return nil, err
			}
			purego.RegisterFunc(fn, p)
		}
	}
	return g, nil
})

// image is image_from_pixels. The caller releases the NSImage, which is 0 if the system cannot make it.
func (g *coreGraphics) image(img ImageData) pureobjc.ID {
	provider := g.providerCreate(objc.NSData(img.Bytes))
	runtime.KeepAlive(img.Bytes)
	space := g.spaceCreate()
	if provider == 0 || space == 0 {
		return 0
	}
	defer g.release(provider)
	defer g.release(space)
	const alphaLast = 3
	w, h := uintptr(img.Width), uintptr(img.Height)
	cg := g.imageCreate(w, h, 8, 32, 4*w, space, alphaLast, provider, 0, false, 0)
	if cg == 0 {
		return 0
	}
	defer g.release(cg)
	return pureobjc.ID(objc.Class("NSImage")).Send(objc.Sel("alloc")).Send(objc.Sel("initWithCGImage:size:"), cg,
		objc.NSSize{Width: float64(img.Width), Height: float64(img.Height)})
}

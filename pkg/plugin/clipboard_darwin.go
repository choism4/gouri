//go:build darwin && !ios

package plugin

import (
	"context"

	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsPasteboardTypeString = "public.utf8-plain-text"
	nsPasteboardTypeHTML   = "public.html"
	// nsPasteboardTypeConcealed is the nspasteboard.org marker clipboard
	// managers honour; arboard's exclude_from_history sets it.
	nsPasteboardTypeConcealed = "org.nspasteboard.ConcealedType"
)

type darwinClipboardBackend struct {
	pasteboardID pureobjc.ID
}

func newDefaultClipboardBackend() ClipboardBackend {
	return &darwinClipboardBackend{}
}

// newUniquePasteboardBackend creates an isolated named NSPasteboard for testing
// without modifying the user's generalPasteboard.
func newUniquePasteboardBackend() (*darwinClipboardBackend, func(), error) {
	if err := objc.LoadFrameworks(); err != nil {
		return nil, nil, codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}

	var pb pureobjc.ID
	objc.DispatchMainSync(func() {
		cls := objc.Class("NSPasteboard")
		if cls == 0 {
			return
		}
		raw := pureobjc.ID(cls).Send(objc.Sel("pasteboardWithUniqueName"))
		if raw != 0 {
			pb = objc.Retain(raw)
		}
	})
	if pb == 0 {
		return nil, nil, codedErr(ErrCodeInternal, "[NSPasteboard pasteboardWithUniqueName] returned nil")
	}

	cleanup := func() {
		objc.DispatchMainSync(func() {
			pb.Send(objc.Sel("releaseGlobally"))
			objc.Release(pb)
		})
	}
	return &darwinClipboardBackend{pasteboardID: pb}, cleanup, nil
}

func (b *darwinClipboardBackend) WriteText(_ context.Context, text string) error {
	if err := objc.LoadFrameworks(); err != nil {
		return codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}

	var writeErr error
	objc.DispatchMainSync(func() {
		pb, err := b.resolvePasteboard()
		if err != nil {
			writeErr = err
			return
		}
		pb.Send(objc.Sel("clearContents"))
		ret := pb.Send(objc.Sel("setString:forType:"), objc.NSString(text), objc.NSString(nsPasteboardTypeString))
		if uint8(ret) == 0 {
			writeErr = codedErr(ErrCodeInternal, "NSPasteboard setString:forType: returned NO")
		}
	})
	return writeErr
}

// Clear empties the pasteboard (arboard clear: clearContents).
func (b *darwinClipboardBackend) Clear(_ context.Context) error {
	if err := objc.LoadFrameworks(); err != nil {
		return codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}
	var clearErr error
	objc.DispatchMainSync(func() {
		pb, err := b.resolvePasteboard()
		if err != nil {
			clearErr = err
			return
		}
		pb.Send(objc.Sel("clearContents"))
	})
	return clearErr
}

// WriteSecret writes text plus an empty org.nspasteboard.ConcealedType
// entry, like arboard's set().exclude_from_history().text().
func (b *darwinClipboardBackend) WriteSecret(_ context.Context, text string) error {
	if err := objc.LoadFrameworks(); err != nil {
		return codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}
	var writeErr error
	objc.DispatchMainSync(func() {
		pb, err := b.resolvePasteboard()
		if err != nil {
			writeErr = err
			return
		}
		pb.Send(objc.Sel("clearContents"))
		if uint8(pb.Send(objc.Sel("setString:forType:"), objc.NSString(text), objc.NSString(nsPasteboardTypeString))) == 0 {
			writeErr = codedErr(ErrCodeInternal, "NSPasteboard setString:forType: returned NO")
			return
		}
		if uint8(pb.Send(objc.Sel("setString:forType:"), objc.NSString(""), objc.NSString(nsPasteboardTypeConcealed))) == 0 {
			writeErr = codedErr(ErrCodeInternal, "NSPasteboard setString:forType: (concealed) returned NO")
		}
	})
	return writeErr
}

func (b *darwinClipboardBackend) WriteHTML(_ context.Context, html, altText string) error {
	if err := objc.LoadFrameworks(); err != nil {
		return codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}

	var writeErr error
	objc.DispatchMainSync(func() {
		pb, err := b.resolvePasteboard()
		if err != nil {
			writeErr = err
			return
		}
		pb.Send(objc.Sel("clearContents"))
		ret := pb.Send(objc.Sel("setString:forType:"), objc.NSString(html), objc.NSString(nsPasteboardTypeHTML))
		if uint8(ret) == 0 {
			writeErr = codedErr(ErrCodeInternal, "NSPasteboard setString:forType: (html) returned NO")
			return
		}
		if altText != "" {
			_ = pb.Send(objc.Sel("setString:forType:"), objc.NSString(altText), objc.NSString(nsPasteboardTypeString))
		}
	})
	return writeErr
}

func (b *darwinClipboardBackend) ReadText(_ context.Context) (string, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return "", codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}

	var (
		text    string
		readErr error
	)
	objc.DispatchMainSync(func() {
		pb, err := b.resolvePasteboard()
		if err != nil {
			readErr = err
			return
		}
		// Like arboard, read the first pasteboard item that has a string instead of
		// stringForType:, which concatenates every item's text.
		items := pb.Send(objc.Sel("pasteboardItems"))
		if items == 0 {
			readErr = codedErr(ErrCodeInternal, "[NSPasteboard pasteboardItems] returned nil")
			return
		}
		typ := objc.NSString(nsPasteboardTypeString)
		count := objc.SendUintptr(items, objc.Sel("count"))
		for i := uintptr(0); i < count; i++ {
			item := items.Send(objc.Sel("objectAtIndex:"), i)
			if strID := item.Send(objc.Sel("stringForType:"), typ); strID != 0 {
				text = objc.GoString(strID)
				return
			}
		}
		readErr = errClipboardContentNotAvailable()
	})
	if readErr != nil {
		return "", readErr
	}
	return text, nil
}

func (b *darwinClipboardBackend) resolvePasteboard() (pureobjc.ID, error) {
	if b.pasteboardID != 0 {
		return b.pasteboardID, nil
	}
	cls := objc.Class("NSPasteboard")
	if cls == 0 {
		return 0, codedErr(ErrCodeInternal, "NSPasteboard class unavailable")
	}
	pb := pureobjc.ID(cls).Send(objc.Sel("generalPasteboard"))
	if pb == 0 {
		return 0, codedErr(ErrCodeInternal, "[NSPasteboard generalPasteboard] returned nil")
	}
	return pb, nil
}

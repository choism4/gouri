//go:build darwin && !ios

package desktopadapter

import (
	"errors"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/core"
)

// SystemNative is the Native of this system.
func SystemNative() Native {
	return Native{
		AttachChild: func(window, webview, child uintptr, order core.NativeZOrder) error {
			if window == 0 || webview == 0 {
				return ErrWindowClosed
			}
			view := pureobjc.ID(window)
			// With layers the order on the screen is that of the views.
			view.Send(objc.Sel("setWantsLayer:"), true)
			position := 1 // NSWindowAbove
			if order == core.NativeZOrderBelow {
				position = -1 // NSWindowBelow
			}
			view.Send(objc.Sel("addSubview:positioned:relativeTo:"), pureobjc.ID(child), position, pureobjc.ID(webview))
			return nil
		},
		DetachChild: func(child uintptr) error {
			pureobjc.ID(child).Send(objc.Sel("removeFromSuperview"))
			return nil
		},
		SetDockIcon: func(data []byte) error {
			app := sharedApplication()
			if app == 0 {
				return errors.New("darwin: NSApplication unavailable")
			}
			if len(data) == 0 {
				app.Send(objc.Sel("setApplicationIconImage:"), pureobjc.ID(0))
				return nil
			}
			var err error
			objc.AutoreleasePool(func() {
				image := pureobjc.ID(objc.Class("NSImage")).Send(objc.Sel("alloc")).Send(objc.Sel("initWithData:"), objc.NSData(data))
				if image == 0 {
					err = errors.New("darwin: NSImage initWithData: failed")
					return
				}
				defer objc.Release(image)
				app.Send(objc.Sel("setApplicationIconImage:"), image)
			})
			return err
		},
		LoadHTML: func(view tauri.PlatformWebview, html, base string) error {
			webview := pureobjc.ID(address(view.Inner))
			if webview == 0 {
				return ErrWindowClosed
			}
			objc.AutoreleasePool(func() {
				var url pureobjc.ID
				if base != "" {
					url = objc.NSURL(base)
				}
				webview.Send(objc.Sel("loadHTMLString:baseURL:"), objc.NSString(html), url)
			})
			return nil
		},
		ActivationPolicy: func() int {
			app := sharedApplication()
			if app == 0 {
				return 0
			}
			return int(objc.SendUintptr(app, objc.Sel("activationPolicy")))
		},
	}
}

func sharedApplication() pureobjc.ID {
	return pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
}

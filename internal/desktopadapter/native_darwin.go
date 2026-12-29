//go:build darwin && !ios

package desktopadapter

import (
	"errors"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/core"
)

var loadingKey byte // its address is the key

var setAssociatedObject = sync.OnceValue(func() (set func(object pureobjc.ID, key uintptr, value pureobjc.ID, policy uintptr)) {
	purego.RegisterLibFunc(&set, purego.RTLD_DEFAULT, "objc_setAssociatedObject")
	return set
})

// SystemNative is the Native of this system.
func SystemNative() Native {
	return Native{
		Application: macos.MakeApplication,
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
		LoadHTML: func(view tauri.PlatformWebview, html, base string) (navigation uint64, err error) {
			webview := pureobjc.ID(address(view.Inner))
			if webview == 0 {
				return 0, ErrWindowClosed
			}
			objc.AutoreleasePool(func() {
				var url pureobjc.ID
				if base != "" {
					url = objc.NSURL(base)
				}
				loading := webview.Send(objc.Sel("loadHTMLString:baseURL:"), objc.NSString(html), url)
				if loading == 0 {
					err = ErrWindowClosed
					return
				}
				// The web view keeps it until the next one, so that no other navigation gets its address.
				setAssociatedObject()(webview, uintptr(unsafe.Pointer(&loadingKey)), loading, 1) // OBJC_ASSOCIATION_RETAIN_NONATOMIC
				navigation = uint64(loading)
			})
			return navigation, err
		},
		ActivationPolicy: func() int {
			app := sharedApplication()
			if app == 0 {
				return 0
			}
			return int(objc.SendUintptr(app, objc.Sel("activationPolicy")))
		},
		LiveResize: watchLiveResize,
	}
}

// watchLiveResize observes all windows of the process. The observer stays until the process ends, as the application does.
func watchLiveResize(tell func(window uintptr, resizing bool)) error {
	told := func(resizing bool) func(pureobjc.ID, pureobjc.SEL, pureobjc.ID) {
		return func(_ pureobjc.ID, _ pureobjc.SEL, notification pureobjc.ID) {
			tell(uintptr(notification.Send(objc.Sel("object"))), resizing)
		}
	}
	class, err := pureobjc.RegisterClass("GouriLiveResizeObserver", pureobjc.GetClass("NSObject"), nil, nil, []pureobjc.MethodDef{
		{Cmd: objc.Sel("began:"), Fn: told(true)},
		{Cmd: objc.Sel("ended:"), Fn: told(false)},
	})
	if err != nil {
		return err
	}
	observer := pureobjc.ID(class).Send(objc.Sel("new"))
	center := pureobjc.ID(objc.Class("NSNotificationCenter")).Send(objc.Sel("defaultCenter"))
	objc.AutoreleasePool(func() {
		for selector, name := range map[string]string{
			"began:": "NSWindowWillStartLiveResizeNotification",
			"ended:": "NSWindowDidEndLiveResizeNotification",
		} {
			center.Send(objc.Sel("addObserver:selector:name:object:"), observer, objc.Sel(selector), objc.NSString(name), pureobjc.ID(0))
		}
	})
	return nil
}

func sharedApplication() pureobjc.ID {
	return pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
}

func platformWebview(view tauri.PlatformWebview) PlatformWebview {
	if p, ok := view.Inner.(interface {
		MacOSWebviewHandles() (uintptr, uintptr, uintptr)
	}); ok {
		inner, controller, window := p.MacOSWebviewHandles()
		return PlatformWebview{Inner: inner, Controller: controller, NSWindow: window}
	}
	return PlatformWebview{Inner: address(view.Inner), Controller: address(view.Controller), NSWindow: address(view.NSWindow)}
}

// ParentRaw adds the new window as a child of the given NSWindow.
// Keep the handle valid until Build returns. Use only trusted native handles.
func (b *WebviewWindowBuilder) ParentRaw(parent uintptr) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.ParentRaw(parent) })
}

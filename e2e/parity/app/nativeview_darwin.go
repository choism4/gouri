//go:build darwin && !ios

package main

import (
	"errors"
	"fmt"
	"sync"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/core"
)

// All of this runs on the main thread. The views are never released: when one
// leaves its window is to be seen, and not to depend on a last reference here.
var (
	viewOf = map[viewKey]pureobjc.ID{}
	keyOf  = map[pureobjc.ID]viewKey{}
)

// viewClasses are the two NSView subclasses. One takes a press, the other is no
// target for the mouse at all. The probe finds them by the start of the name.
var viewClasses = sync.OnceValues(func() (classes [2]pureobjc.Class, err error) {
	if err := objc.LoadFrameworks(); err != nil {
		return classes, err
	}
	left := pureobjc.MethodDef{Cmd: objc.Sel("viewWillMoveToWindow:"), Fn: func(self pureobjc.ID, _ pureobjc.SEL, window pureobjc.ID) {
		if window == 0 {
			viewGone(keyOf[self])
		}
	}}
	for i, m := range []pureobjc.MethodDef{
		{Cmd: objc.Sel("mouseDown:"), Fn: func(self pureobjc.ID, _ pureobjc.SEL, _ pureobjc.ID) { viewPressed(keyOf[self]) }},
		// The point it is asked about does not matter, so it is not read.
		{Cmd: objc.Sel("hitTest:"), Fn: func(pureobjc.ID, pureobjc.SEL) pureobjc.ID { return 0 }},
	} {
		name := []string{"ParityNativeView", "ParityNativeViewThrough"}[i]
		if classes[i], err = pureobjc.RegisterClass(name, objc.Class("NSView"), nil, nil, []pureobjc.MethodDef{left, m}); err != nil {
			return classes, fmt.Errorf("register %s: %w", name, err)
		}
	}
	return classes, nil
})

func placeNativeView(app nativeHost, key viewKey, v nativeView) (string, error) {
	content, webview := pureobjc.ID(app.WindowNativeHandle(key.label)), pureobjc.ID(app.WindowWebViewHandle(key.label))
	return placeView(content, webview, key, v, func(view pureobjc.ID, order core.NativeZOrder) error {
		return app.AttachNativeChildView(key.label, uintptr(view), order)
	})
}

// placeView puts the view into content, the superview of webview, or moves it.
func placeView(content, webview pureobjc.ID, key viewKey, v nativeView, attach func(pureobjc.ID, core.NativeZOrder) error) (string, error) {
	if content == 0 || webview == 0 {
		return "", errors.New("the window has no content view or no webview")
	}
	frame := viewFrame(content, webview, v)
	clicks := "taken"
	if v.Mode == "through" {
		clicks = "passed by hitTest"
	}
	if view := viewOf[key]; view != 0 {
		view.Send(objc.Sel("setFrame:"), frame)
		return clicks, nil
	}
	classes, err := viewClasses()
	if err != nil {
		return "", err
	}
	class := classes[0]
	if v.Mode == "through" {
		class = classes[1]
	}
	view := pureobjc.ID(class).Send(objc.Sel("alloc")).Send(objc.Sel("initWithFrame:"), frame)
	if view == 0 {
		return "", errors.New("the view was not created")
	}
	viewOf[key], keyOf[view] = view, key
	view.Send(objc.Sel("setIdentifier:"), objc.NSString(key.name))
	view.Send(objc.Sel("setAutoresizingMask:"), 8) // NSViewMinYMargin: stays at the top until the page says more
	// A Metal layer, as the picture of a player has. It shows its background as
	// long as nobody presents a frame.
	layer := pureobjc.ID(objc.Class("CAMetalLayer")).Send(objc.Sel("layer"))
	c := viewColors[v.Mode]
	color := objc.NSColorSRGB(float64(c[0])/255, float64(c[1])/255, float64(c[2])/255, 1)
	layer.Send(objc.Sel("setOpaque:"), true)
	layer.Send(objc.Sel("setBackgroundColor:"), color.Send(objc.Sel("CGColor")))
	view.Send(objc.Sel("setWantsLayer:"), true)
	view.Send(objc.Sel("setLayer:"), layer)
	order := core.NativeZOrderAbove
	if v.Mode == "below" {
		order = core.NativeZOrderBelow
	}
	return clicks, attach(view, order)
}

// viewFrame is where the view belongs in content, whose origin is at the bottom.
func viewFrame(content, webview pureobjc.ID, v nativeView) objc.NSRect {
	if v.Mode == "beside" {
		// wry has no way to make the only webview of a window smaller on macOS.
		size := objc.SendRect(content, objc.Sel("bounds")).Size
		webview.Send(objc.Sel("setFrame:"), objc.NSMakeRect(0, 0, size.Width-v.Leave, size.Height))
		return objc.NSMakeRect(size.Width-v.Leave, 0, v.Leave, size.Height)
	}
	web := objc.SendRect(webview, objc.Sel("frame"))
	// The webview may reach under the title bar; its viewport begins below it.
	inset := max(0, web.Size.Height-v.Inner)
	return objc.NSMakeRect(web.Origin.X+v.X, web.Origin.Y+web.Size.Height-inset-v.Y-v.H, v.W, v.H)
}

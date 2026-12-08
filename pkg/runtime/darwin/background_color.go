//go:build darwin

package darwin

import (
	"fmt"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

func srgbColor(rgba [4]uint8) pureobjc.ID {
	return pureobjc.ID(objc.Class("NSColor")).Send(objc.Sel("colorWithSRGBRed:green:blue:alpha:"),
		float64(rgba[0])/255, float64(rgba[1])/255, float64(rgba[2])/255, float64(rgba[3])/255)
}

// SetWindowBackgroundColor sets the NSWindow background colour (tao). Without
// a colour, a transparent window goes back to clear and any other window to
// the system window background.
func (a *App) SetWindowBackgroundColor(label string, rgba [4]uint8, set bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsColor := pureobjc.ID(objc.Class("NSColor"))
		var color pureobjc.ID
		switch {
		case set:
			color = srgbColor(rgba)
		case !objc.SendBool(nsWin, objc.Sel("isOpaque")):
			color = nsColor.Send(objc.Sel("clearColor"))
		default:
			color = nsColor.Send(objc.Sel("windowBackgroundColor"))
		}
		nsWin.Send(objc.Sel("setBackgroundColor:"), color)
	})
}

// SetWebviewBackgroundColor stops WKWebView drawing its default white
// background and sets its under-page colour (macOS 12+), as wry does.
func (a *App) SetWebviewBackgroundColor(label string, rgba [4]uint8) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.onMainSync(func(_, webView pureobjc.ID) {
		no := pureobjc.ID(objc.Class("NSNumber")).Send(objc.Sel("numberWithBool:"), false)
		webView.Send(objc.Sel("setValue:forKey:"), no, objc.NSString("drawsBackground"))
		if objc.SendBoolWithUintptr(webView, objc.Sel("respondsToSelector:"), uintptr(objc.Sel("setUnderPageBackgroundColor:"))) {
			webView.Send(objc.Sel("setUnderPageBackgroundColor:"), srgbColor(rgba))
		}
	})
}

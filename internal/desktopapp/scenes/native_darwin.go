//go:build !ios

package scenes

import (
	"errors"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/ipc"
)

// clickFirst clicks the first item of the first menu.
func clickFirst(*desktopapp.Window) error {
	bar := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication")).Send(objc.Sel("mainMenu"))
	if bar == 0 {
		return errors.New("there is no menu bar")
	}
	sub := bar.Send(objc.Sel("itemAtIndex:"), 0).Send(objc.Sel("submenu"))
	if sub == 0 {
		return errors.New("the first menu is empty")
	}
	sub.Send(objc.Sel("performActionForItemAtIndex:"), 0)
	return nil
}

// ownApplication says whether AppKit has the application object of the loop, which gets every event before its window.
func ownApplication(app *desktopapp.App) error {
	var class string
	app.DispatchMainSync(func() {
		shared := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
		class = pureobjc.Send[string](shared.Send(objc.Sel("className")), objc.Sel("UTF8String"))
	})
	if class != "TaoApp" {
		return errors.New("the application object is a " + class)
	}
	return nil
}

// cancelDialog ends the modal dialog that is open, if there is one. abortModal raises an exception for runModal, which
// must not cross a function of Go, so the run loop calls it.
func cancelDialog() {
	app := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
	if app.Send(objc.Sel("modalWindow")) != 0 {
		app.Send(objc.Sel("performSelectorOnMainThread:withObject:waitUntilDone:"), objc.Sel("abortModal"), pureobjc.ID(0), false)
	}
}

// resizeByHand says what AppKit says when the mouse takes the edge of a window and lets it go.
func resizeByHand(app *desktopapp.App, w *desktopapp.Window) error {
	window := pureobjc.ID(w.ToplevelHandle())
	app.DispatchMainSync(func() {
		center := pureobjc.ID(objc.Class("NSNotificationCenter")).Send(objc.Sel("defaultCenter"))
		for _, name := range []string{"NSWindowWillStartLiveResizeNotification", "NSWindowDidEndLiveResizeNotification"} {
			center.Send(objc.Sel("postNotificationName:object:"), objc.NSString(name), window)
		}
	})
	return nil
}

const smokeBinary, smokeWant = "", ""

func withBinaries(*ipc.BinaryRegistry) []desktopapp.Option { return nil }

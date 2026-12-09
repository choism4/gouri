//go:build darwin

package darwin

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

var (
	cgCursorOnce                           sync.Once
	cgWarpMouseCursorPosition              func(x, y float64) int32 // CGPoint passes as two doubles
	cgAssociateMouseAndMouseCursorPosition func(connected uint32) int32
)

func loadCGCursor() error {
	cgCursorOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&cgWarpMouseCursorPosition, lib, "CGWarpMouseCursorPosition")
		purego.RegisterLibFunc(&cgAssociateMouseAndMouseCursorPosition, lib, "CGAssociateMouseAndMouseCursorPosition")
	})
	if cgWarpMouseCursorPosition == nil || cgAssociateMouseAndMouseCursorPosition == nil {
		return fmt.Errorf("darwin: CoreGraphics cursor functions are unavailable")
	}
	return nil
}

// cursorHiddenWindows holds the NSWindows whose cursor is hidden; each holds
// one +[NSCursor hide] that is undone when shown again or closed.
var cursorHiddenWindows sync.Map // pureobjc.ID -> struct{}

// webkitCursorDir is where tao (after Safari and Chrome) loads the cursors
// AppKit does not expose.
const webkitCursorDir = "/System/Library/Frameworks/ApplicationServices.framework/Versions/A/Frameworks/HIServices.framework/Versions/A/Resources/cursors/"

// cursorSource is how tao's macOS util::Cursor loads a CursorIcon.
type cursorSource struct {
	kind string // "native", "undocumented" or "webkit"
	name string
}

// macCursorFor maps a Tauri CursorIcon to tao's macOS cursor.
func macCursorFor(icon string) (cursorSource, bool) {
	native := func(n string) (cursorSource, bool) { return cursorSource{"native", n}, true }
	undoc := func(n string) (cursorSource, bool) { return cursorSource{"undocumented", n}, true }
	switch icon {
	case "default", "arrow":
		return native("arrowCursor")
	case "hand":
		return native("pointingHandCursor")
	case "grab":
		return native("openHandCursor")
	case "grabbing":
		return native("closedHandCursor")
	case "text":
		return native("IBeamCursor")
	case "verticalText":
		return native("IBeamCursorForVerticalLayout")
	case "copy":
		return native("dragCopyCursor")
	case "alias":
		return native("dragLinkCursor")
	case "notAllowed", "noDrop":
		return native("operationNotAllowedCursor")
	case "contextMenu":
		return native("contextualMenuCursor")
	case "crosshair":
		return native("crosshairCursor")
	case "eResize":
		return native("resizeRightCursor")
	case "nResize":
		return native("resizeUpCursor")
	case "wResize":
		return native("resizeLeftCursor")
	case "sResize":
		return native("resizeDownCursor")
	case "ewResize", "colResize":
		return native("resizeLeftRightCursor")
	case "nsResize", "rowResize":
		return native("resizeUpDownCursor")
	case "help":
		return undoc("_helpCursor")
	case "zoomIn":
		return undoc("_zoomInCursor")
	case "zoomOut":
		return undoc("_zoomOutCursor")
	case "neResize":
		return undoc("_windowResizeNorthEastCursor")
	case "nwResize":
		return undoc("_windowResizeNorthWestCursor")
	case "seResize":
		return undoc("_windowResizeSouthEastCursor")
	case "swResize":
		return undoc("_windowResizeSouthWestCursor")
	case "neswResize":
		return undoc("_windowResizeNorthEastSouthWestCursor")
	case "nwseResize":
		return undoc("_windowResizeNorthWestSouthEastCursor")
	case "wait", "progress":
		return undoc("busyButClickableCursor")
	case "move", "allScroll":
		return cursorSource{"webkit", "move"}, true
	case "cell":
		return cursorSource{"webkit", "cell"}, true
	}
	return cursorSource{}, false
}

// loadCursorOnMain returns the NSCursor for src. Main thread.
func loadCursorOnMain(src cursorSource) pureobjc.ID {
	cls := pureobjc.ID(objc.Class("NSCursor"))
	switch src.kind {
	case "native":
		return cls.Send(objc.Sel(src.name))
	case "undocumented":
		if !objc.SendBoolWithUintptr(cls, objc.Sel("respondsToSelector:"), uintptr(objc.Sel(src.name))) {
			return cls.Send(objc.Sel("arrowCursor"))
		}
		return cls.Send(objc.Sel(src.name))
	}
	dir := webkitCursorDir + src.name + "/"
	image := pureobjc.ID(objc.Class("NSImage")).Send(objc.Sel("alloc")).Send(
		objc.Sel("initByReferencingFile:"), objc.NSString(dir+"cursor.pdf"))
	if image == 0 {
		return 0
	}
	info := pureobjc.ID(objc.Class("NSDictionary")).Send(objc.Sel("dictionaryWithContentsOfFile:"), objc.NSString(dir+"info.plist"))
	var hot objc.NSPoint
	if info != 0 {
		if x := info.Send(objc.Sel("objectForKey:"), objc.NSString("hotx")); x != 0 {
			hot.X = objc.SendFloat64(x, objc.Sel("doubleValue"))
		}
		if y := info.Send(objc.Sel("objectForKey:"), objc.NSString("hoty")); y != 0 {
			hot.Y = objc.SendFloat64(y, objc.Sel("doubleValue"))
		}
	}
	cursor := pureobjc.ID(objc.Class("NSCursor")).Send(objc.Sel("alloc")).Send(objc.Sel("initWithImage:hotSpot:"), image, hot)
	image.Send(objc.Sel("release"))
	return cursor
}

// SetCursorIcon sets the pointer to a Tauri CursorIcon, using tao's macOS
// cursors. The page's own CSS cursor still applies once the pointer moves
// over web content, as in Tauri.
func (a *App) SetCursorIcon(label, icon string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	src, ok := macCursorFor(icon)
	if !ok {
		return fmt.Errorf("darwin: unknown cursor icon %q", icon)
	}
	var loadErr error
	err := w.onMainSync(func(_, _ pureobjc.ID) {
		cursor := loadCursorOnMain(src)
		if cursor == 0 {
			loadErr = fmt.Errorf("darwin: cursor %q could not be loaded", icon)
			return
		}
		cursor.Send(objc.Sel("set"))
	})
	if err != nil {
		return err
	}
	return loadErr
}

// SetCursorVisible hides or shows the pointer with +[NSCursor hide]/unhide.
// As Tauri documents for macOS, it stays hidden while the app is active,
// even outside the window.
func (a *App) SetCursorVisible(label string, visible bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		cls := pureobjc.ID(objc.Class("NSCursor"))
		if visible {
			if _, hidden := cursorHiddenWindows.LoadAndDelete(nsWin); hidden {
				cls.Send(objc.Sel("unhide"))
			}
			return
		}
		if _, hidden := cursorHiddenWindows.LoadOrStore(nsWin, struct{}{}); !hidden {
			cls.Send(objc.Sel("hide"))
		}
	})
}

// releaseHiddenCursorOnMain undoes a window's +[NSCursor hide] when it
// closes. Main thread.
func releaseHiddenCursorOnMain(nsWin pureobjc.ID) {
	if _, hidden := cursorHiddenWindows.LoadAndDelete(nsWin); hidden {
		pureobjc.ID(objc.Class("NSCursor")).Send(objc.Sel("unhide"))
	}
}

// SetCursorGrab detaches (grab) or reattaches the pointer from mouse
// movement with CGAssociateMouseAndMouseCursorPosition, as tao does: the
// cursor stays where it is while grabbed.
func (a *App) SetCursorGrab(label string, grab bool) error {
	if _, ok := a.WindowByLabel(label); !ok {
		return fmt.Errorf("window %q not found", label)
	}
	if err := loadCGCursor(); err != nil {
		return err
	}
	connected := uint32(1)
	if grab {
		connected = 0
	}
	if code := cgAssociateMouseAndMouseCursorPosition(connected); code != 0 {
		return fmt.Errorf("darwin: CGAssociateMouseAndMouseCursorPosition: CGError %d", code)
	}
	return nil
}

// SetCursorPosition warps the pointer to (x, y) physical pixels from the
// window's content top-left, then reattaches it to the mouse, like tao.
func (a *App) SetCursorPosition(label string, x, y int) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	if err := loadCGCursor(); err != nil {
		return err
	}
	var px, py float64
	if err := w.onMainSync(func(nsWin, _ pureobjc.ID) {
		frame := objc.SendRect(nsWin, objc.Sel("frame"))
		content := objc.SendRectWithRect(nsWin, objc.Sel("contentRectForFrameRect:"), frame)
		scale := windowScaleOnMain(nsWin)
		px = content.Origin.X + float64(x)/scale
		py = topLeftYOnMain(content) + float64(y)/scale
	}); err != nil {
		return err
	}
	if code := cgWarpMouseCursorPosition(px, py); code != 0 {
		return fmt.Errorf("darwin: CGWarpMouseCursorPosition: CGError %d", code)
	}
	if code := cgAssociateMouseAndMouseCursorPosition(1); code != 0 {
		return fmt.Errorf("darwin: CGAssociateMouseAndMouseCursorPosition: CGError %d", code)
	}
	return nil
}

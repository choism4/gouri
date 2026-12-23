//go:build darwin && !ios

package macos

import (
	"errors"
	"fmt"
	"testing"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

// TestNativeClasses registers the three classes and asks the runtime about them. It makes
// no window.
func TestNativeClasses(t *testing.T) {
	c := classes()
	if c.err != nil {
		t.Fatal(c.err)
	}
	// Every name that AppKit or this package calls. AppKit does not complain about a missing
	// one: it asks first, or runs the method of the superclass.
	for _, class := range []struct {
		class   pureobjc.Class
		super   string
		methods []string
	}{
		{c.window, "NSWindow", []string{
			"canBecomeKeyWindow", "canBecomeMainWindow", "close", "dealloc", "sendEvent:", "setStyleMask:",
		}},
		{c.view, "NSView", []string{
			"acceptsFirstResponder", "attributedSubstringForProposedRange:actualRange:", "characterIndexForPoint:",
			"dealloc", "doCommandBySelector:", "drawRect:", "firstRectForCharacterRange:actualRange:", "frameDidChange:",
			"hasMarkedText", "insertText:replacementRange:", "markedRange", "resetCursorRects", "selectedRange",
			"setMarkedText:selectedRange:replacementRange:", "unmarkText", "validAttributesForMarkedText",
			"viewDidMoveToWindow",
		}},
		{c.delegate, "NSObject", []string{
			"clearIsCheckingZoomedIn", "concludeDragOperation:", "dealloc", "draggingEntered:", "draggingExited:",
			"effectiveAppearanceDidChange:", "effectiveAppearanceDidChangedOnMainThread:", "markIsCheckingZoomedIn",
			"performDragOperation:", "prepareForDragOperation:", "window:willUseFullScreenPresentationOptions:",
			"windowDidBecomeKey:", "windowDidChangeBackingProperties:", "windowDidEnterFullScreen:",
			"windowDidExitFullScreen:", "windowDidFailToEnterFullScreen:", "windowDidMove:", "windowDidResignKey:",
			"windowDidResize:", "windowShouldClose:", "windowWillClose:", "windowWillEnterFullScreen:",
			"windowWillExitFullScreen:",
		}},
	} {
		for _, method := range class.methods {
			sel := objc.Sel(method)
			own := get[uintptr](ID(class.class), "instanceMethodForSelector:", sel)
			if !get[bool](ID(class.class), "instancesRespondToSelector:", sel) ||
				own == get[uintptr](ID(objc.Class(class.super)), "instanceMethodForSelector:", sel) {
				t.Errorf("the subclass of %s has no %s of its own", class.super, method)
			}
		}
	}
	// The runtime knows which methods a text input client must have. An input context for
	// a view without one of them raises an exception.
	for _, m := range pureobjc.GetProtocol("NSTextInputClient").CopyMethodDescriptionList(true, true) {
		if !get[bool](ID(c.view), "instancesRespondToSelector:", objc.Sel(m.Name())) {
			t.Errorf("the view does not respond to %s", m.Name())
		}
	}
	if !get[bool](ID(c.delegate), "conformsToProtocol:", pureobjc.GetProtocol("NSWindowDelegate")) {
		t.Error("the delegate does not adopt NSWindowDelegate")
	}
}

// TestNativeMonitors reads the displays of this computer. It changes nothing. A child does it
// on its main thread, since a monitor asks for its screen there and tests have no loop on it.
func TestNativeMonitors(t *testing.T) {
	out, _ := runChild(t, "monitors")
	t.Logf("%s", out)
}

func monitorsChild() (err error) {
	failf := func(format string, args ...any) { err = errors.Join(err, fmt.Errorf(format, args...)) }
	monitors := availableMonitors()
	if len(monitors) == 0 {
		fmt.Println("no display")
		return nil
	}
	if !primaryMonitor().Equal(monitors[0]) {
		failf("the first display is not the main one: %v", monitors)
	}
	for _, m := range monitors {
		size, scale := m.Size(), m.ScaleFactor()
		if size.Width == 0 || size.Height == 0 || scale < 1 {
			failf("size %v, scale %v", size, scale)
		}
		if _, ok := sys.DisplayUUID(m.id); !ok {
			failf("no UUID")
		}
		at := sys.DisplayBounds(m.id).Origin
		if found, ok := monitorFromPoint(at.X, at.Y); !ok || !found.Equal(m) {
			failf("monitorFromPoint(%v) is %v, %v", at, found, ok)
		}
		modes := m.VideoModes()
		if len(modes) == 0 {
			failf("no video modes")
		}
		for i := range modes {
			mode := modes[i].Inner().(*VideoMode)
			if mode.size.Width == 0 || mode.bitDepth == 0 || mode.refreshRate == 0 {
				failf("video mode %v", mode)
			}
			modes[i].Close()
		}
		fmt.Printf("scale %v, %d video modes\n", scale, len(modes))
	}
	return err
}

func TestNativeValues(t *testing.T) {
	if v := sys.AppKitVersionNumber(); v < NSAppKitVersionNumber10_12 {
		t.Errorf("AppKit version %v", v)
	}
	if level := sys.DisplayShieldingWindowLevel(); level <= 0 {
		t.Errorf("shielding level %d", level)
	}
	sys.AutoreleasePool(func() {
		for _, name := range []string{"arrowCursor", "pointingHandCursor"} {
			if !sys.CursorRespondsTo(name) {
				t.Errorf("no %s", name)
			}
		}
		// The files of WebKit's cursors.
		cursor := loadWebKitCursor("move")
		if cursor == 0 {
			t.Error("no move cursor")
		}
		sys.Release(cursor)
	})
}

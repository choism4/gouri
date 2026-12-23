//go:build darwin && !ios

package macos

import (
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
	if protocol := pureobjc.GetProtocol("NSTextInputClient"); protocol != nil {
		for _, m := range protocol.CopyMethodDescriptionList(true, true) {
			if !get[bool](ID(c.view), "instancesRespondToSelector:", objc.Sel(m.Name())) {
				t.Errorf("the view does not respond to %s", m.Name())
			}
		}
	}
	if protocol := pureobjc.GetProtocol("NSWindowDelegate"); protocol != nil && !get[bool](ID(c.delegate), "conformsToProtocol:", protocol) {
		t.Error("the delegate does not adopt NSWindowDelegate")
	}
}

// inPlace does not hand calls over to the main thread, which has no loop in a test.
type inPlace struct{ cocoa }

func (inPlace) RunOnMain(fn func()) error { fn(); return nil }

// TestNativeMonitors reads the displays of this computer. It changes nothing.
func TestNativeMonitors(t *testing.T) {
	sys = inPlace{}
	defer func() { sys = native() }()
	monitors := availableMonitors()
	if len(monitors) == 0 {
		t.Skip("no display")
	}
	if !primaryMonitor().Equal(monitors[0]) {
		t.Errorf("the first display is not the main one: %v", monitors)
	}
	for _, m := range monitors {
		size, scale := m.Size(), m.ScaleFactor()
		if size.Width == 0 || size.Height == 0 || scale < 1 {
			t.Errorf("size %v, scale %v", size, scale)
		}
		if _, ok := sys.DisplayUUID(m.id); !ok {
			t.Error("no UUID")
		}
		at := sys.DisplayBounds(m.id).Origin
		if found, ok := monitorFromPoint(at.X, at.Y); !ok || !found.Equal(m) {
			t.Errorf("monitorFromPoint(%v) is %v, %v", at, found, ok)
		}
		modes := m.VideoModes()
		if len(modes) == 0 {
			t.Error("no video modes")
		}
		for i := range modes {
			mode := modes[i].Inner().(*VideoMode)
			if mode.size.Width == 0 || mode.bitDepth == 0 || mode.refreshRate == 0 {
				t.Errorf("video mode %v", mode)
			}
			modes[i].Close()
		}
		t.Logf("scale %v, %d video modes", scale, len(modes))
	}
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

// TestLoopClassesWithoutProtocol registers the classes of the event loop where the runtime does and does not know
// NSApplicationDelegate. macOS 15 does not. It makes no application and no window.
func TestLoopClassesWithoutProtocol(t *testing.T) {
	if err := objc.LoadFrameworks(); err != nil {
		t.Fatal(err)
	}
	for suffix, lookup := range map[string]func(string) *pureobjc.Protocol{
		"TestThere":    pureobjc.GetProtocol,
		"TestNotThere": func(string) *pureobjc.Protocol { return nil },
	} {
		var a runLoopAPI
		if err := a.registerClasses(suffix, lookup); err != nil {
			t.Errorf("%s: %v", suffix, err)
			continue
		}
		for _, method := range []string{
			"applicationDidFinishLaunching:", "applicationWillTerminate:", "application:openURLs:",
			"application:willContinueUserActivityWithType:", "application:continueUserActivity:restorationHandler:",
			"applicationShouldHandleReopen:hasVisibleWindows:", "applicationSupportsSecureRestorableState:",
		} {
			if !get[bool](ID(a.delegateClass), "instancesRespondToSelector:", objc.Sel(method)) {
				t.Errorf("%s: no %s", suffix, method)
			}
		}
		if protocol := pureobjc.GetProtocol("NSApplicationDelegate"); protocol != nil &&
			get[bool](ID(a.delegateClass), "conformsToProtocol:", protocol) != (lookup("NSApplicationDelegate") != nil) {
			t.Errorf("%s: adoption", suffix)
		}
	}
}

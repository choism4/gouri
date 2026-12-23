//go:build darwin && !ios

package macos

import (
	"testing"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

// TestNativeClasses registers the three classes and asks the runtime about them. It makes
// no window.
func TestNativeClasses(t *testing.T) {
	c := classes()
	if c.err != nil {
		t.Fatal(c.err)
	}
	for class, methods := range map[pureobjc.Class][]string{
		c.window:   {"setStyleMask:", "sendEvent:", "canBecomeKeyWindow", "initWithContentRect:styleMask:backing:defer:", "dealloc"},
		c.view:     {"drawRect:", "resetCursorRects", "frameDidChange:"},
		c.delegate: {"windowWillClose:", "window:willUseFullScreenPresentationOptions:", "performDragOperation:"},
	} {
		for _, method := range methods {
			if !get[bool](ID(class), "instancesRespondToSelector:", objc.Sel(method)) {
				t.Errorf("class %#x does not respond to %s", class, method)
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

// TestNativeMonitors reads the displays of this computer. It changes nothing.
func TestNativeMonitors(t *testing.T) {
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
